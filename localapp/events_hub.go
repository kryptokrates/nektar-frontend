package localapp

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// streamEvent is a normalized, secret-free frame broadcast over the localapp's
// unified in-process hub to all connected WebView2 / browser SSE listeners.
type streamEvent struct {
	Source  string         `json:"source"`
	Topic   string         `json:"topic"`
	Kind    string         `json:"kind,omitempty"`
	Seq     int64          `json:"seq,omitempty"`
	Payload map[string]any `json:"payload,omitempty"`
	// Flat retains original normalized JSON fields for legacy per-stream SSE routes.
	Flat map[string]any `json:"-"`
}

type eventSubscriber struct {
	id      uint64
	sources map[string]bool // empty = all sources
	ch      chan streamEvent
	closed  atomic.Bool
	mu      sync.RWMutex
	once    sync.Once
	hub     *bridgeEventHub
}

func (s *eventSubscriber) close() {
	if s == nil {
		return
	}
	s.once.Do(func() {
		if s.hub != nil {
			s.hub.remove(s.id)
		}
		s.mu.Lock()
		if !s.closed.Swap(true) {
			close(s.ch)
		}
		s.mu.Unlock()
	})
}

func (s *eventSubscriber) deliver(ev streamEvent) {
	if len(s.sources) > 0 && !s.sources[ev.Source] {
		return
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed.Load() {
		return
	}
	select {
	case s.ch <- ev:
	default:
		// Slow subscriber: drop oldest so the latest state invalidation always lands.
		select {
		case <-s.ch:
		default:
		}
		select {
		case s.ch <- ev:
		default:
		}
	}
}

// bridgeEventHub multiplexes Judge SSE, Memory SSE, and local host state transitions
// through a single upstream connection per daemon with zero polling loops.
type bridgeEventHub struct {
	ctx        context.Context
	cancel     context.CancelFunc
	resolveEP  func() Endpoints
	streamCli  *http.Client
	wakeCh     chan struct{}
	startOnce  sync.Once
	nextSubID  atomic.Uint64
	subMu      sync.RWMutex
	subs       map[uint64]*eventSubscriber
	judgeLive  atomic.Bool
	memoryLive atomic.Bool
}

func newBridgeEventHub(parent context.Context, resolveEP func() Endpoints, streamCli *http.Client) *bridgeEventHub {
	ctx, cancel := context.WithCancel(parent)
	if streamCli == nil {
		streamCli = &http.Client{Timeout: 0}
	}
	return &bridgeEventHub{
		ctx:       ctx,
		cancel:    cancel,
		resolveEP: resolveEP,
		streamCli: streamCli,
		wakeCh:    make(chan struct{}, 1),
		subs:      make(map[uint64]*eventSubscriber),
	}
}

func (h *bridgeEventHub) startRelays() {
	if h == nil || h.resolveEP == nil {
		return
	}
	h.startOnce.Do(func() {
		go h.runUpstreamRelay("judge", &h.judgeLive)
		go h.runUpstreamRelay("memory", &h.memoryLive)
	})
}

func (h *bridgeEventHub) wakeUpstreams() {
	if h == nil {
		return
	}
	select {
	case h.wakeCh <- struct{}{}:
	default:
	}
}

func (h *bridgeEventHub) close() {
	if h == nil {
		return
	}
	h.cancel()
	h.subMu.Lock()
	for id, sub := range h.subs {
		delete(h.subs, id)
		sub.mu.Lock()
		if !sub.closed.Swap(true) {
			close(sub.ch)
		}
		sub.mu.Unlock()
	}
	h.subMu.Unlock()
}

func (h *bridgeEventHub) subscribe(bufSize int, sources ...string) *eventSubscriber {
	h.startRelays()
	if bufSize <= 0 {
		bufSize = 64
	}
	var filter map[string]bool
	if len(sources) > 0 {
		filter = make(map[string]bool, len(sources))
		for _, src := range sources {
			filter[strings.ToLower(strings.TrimSpace(src))] = true
		}
	}
	sub := &eventSubscriber{
		id:      h.nextSubID.Add(1),
		sources: filter,
		ch:      make(chan streamEvent, bufSize),
		hub:     h,
	}
	h.subMu.Lock()
	h.subs[sub.id] = sub
	h.subMu.Unlock()
	return sub
}

func (h *bridgeEventHub) remove(id uint64) {
	h.subMu.Lock()
	delete(h.subs, id)
	h.subMu.Unlock()
}

func (h *bridgeEventHub) publish(ev streamEvent) {
	if h == nil {
		return
	}
	h.subMu.RLock()
	targets := make([]*eventSubscriber, 0, len(h.subs))
	for _, s := range h.subs {
		targets = append(targets, s)
	}
	h.subMu.RUnlock()
	for _, s := range targets {
		s.deliver(ev)
	}
}

func (h *bridgeEventHub) runUpstreamRelay(source string, liveFlag *atomic.Bool) {
	backoff := 1 * time.Second
	const maxBackoff = 15 * time.Second
	for h.ctx.Err() == nil {
		ep := h.resolveEP()
		baseURL, tok := ep.MemoryURL, ep.MemoryToken
		if source == "judge" {
			baseURL, tok = ep.JudgeURL, ep.JudgeToken
		}
		connected := h.consumeUpstreamOnce(source, baseURL, tok, liveFlag)
		if liveFlag.Swap(false) {
			h.publish(streamEvent{
				Source: "host",
				Topic:  "stream_status",
				Kind:   source + "_offline",
				Flat:   map[string]any{"source": "host", "topic": "stream_status", "kind": source + "_offline", "stream": source, "online": false},
			})
		}
		if connected {
			backoff = 1 * time.Second
		}
		timer := time.NewTimer(backoff)
		select {
		case <-h.ctx.Done():
			timer.Stop()
			return
		case <-h.wakeCh:
			timer.Stop()
			backoff = 1 * time.Second
		case <-timer.C:
			backoff = min(backoff*2, maxBackoff)
		}
	}
}

func (h *bridgeEventHub) consumeUpstreamOnce(source, baseURL, token string, liveFlag *atomic.Bool) bool {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if !strings.HasPrefix(base, "http://127.0.0.1:") && !strings.HasPrefix(base, "http://localhost:") {
		return false
	}
	req, err := http.NewRequestWithContext(h.ctx, http.MethodGet, base+"/events", nil) //nolint:gosec // G704: strictly loopback daemon URL verified above
	if err != nil {
		return false
	}
	req.Header.Set("Accept", "text/event-stream")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := h.streamCli.Do(req) //nolint:gosec // G704: strictly loopback daemon URL verified above
	if err != nil {
		return false
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return false
	}

	if !liveFlag.Swap(true) {
		h.publish(streamEvent{
			Source: "host",
			Topic:  "stream_status",
			Kind:   source + "_online",
			Flat:   map[string]any{"source": "host", "topic": "stream_status", "kind": source + "_online", "stream": source, "online": true},
		})
	}

	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 16*1024), 512*1024)
	var curEvent string
	var dataLines []string
	flush := func() {
		if len(dataLines) == 0 {
			curEvent = ""
			return
		}
		raw := strings.Join(dataLines, "\n")
		dataLines = nil
		evTopic := curEvent
		curEvent = ""
		h.dispatchNormalizedFrame(source, evTopic, raw)
	}
	for sc.Scan() {
		ln := sc.Text()
		if ln == "" {
			flush()
			continue
		}
		if strings.HasPrefix(ln, ":") {
			continue
		}
		if after, ok := strings.CutPrefix(ln, "event:"); ok {
			curEvent = strings.TrimSpace(after)
			continue
		}
		if after, ok := strings.CutPrefix(ln, "data:"); ok {
			dataLines = append(dataLines, strings.TrimSpace(after))
		}
	}
	flush()
	return true
}

func (h *bridgeEventHub) dispatchNormalizedFrame(source, eventTopic, rawData string) {
	var obj map[string]any
	if err := json.Unmarshal([]byte(rawData), &obj); err != nil || obj == nil {
		obj = map[string]any{"topic": eventTopic, "data": rawData}
	}
	topic, _ := obj["topic"].(string)
	if topic == "" {
		topic = eventTopic
		if topic != "" {
			obj["topic"] = topic
		}
	}
	if topic == "" || topic == "connected" || topic == "keepalive" {
		return
	}
	kind, _ := obj["kind"].(string)
	var seq int64
	if sf, ok := obj["seq"].(float64); ok {
		seq = int64(sf)
	}
	payload, _ := obj["payload"].(map[string]any)
	obj["source"] = source
	h.publish(streamEvent{
		Source:  source,
		Topic:   topic,
		Kind:    kind,
		Seq:     seq,
		Payload: payload,
		Flat:    obj,
	})
	if source == "judge" && topic == "gate" {
		if gFrame := extractGateFrameFromJudgeSSE(eventTopic, rawData); gFrame != nil {
			gFrame["source"] = "gate"
			gKind, _ := gFrame["kind"].(string)
			h.publish(streamEvent{
				Source:  "gate",
				Topic:   "gate",
				Kind:    gKind,
				Payload: gFrame,
				Flat:    gFrame,
			})
		}
	}
}
