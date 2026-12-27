package localapp

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

func (b *bridgeServer) withSessionQuery(fn http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !strings.EqualFold(strings.TrimSpace(r.Host), b.hostPort) {
			writeBridgeErr(w, http.StatusForbidden, errors.New("forbidden host"))
			return
		}
		got := strings.TrimSpace(r.Header.Get(sessionHeaderName))
		if got == "" {
			got = strings.TrimSpace(r.URL.Query().Get("s"))
		}
		if len(got) != len(b.sessionTok) || subtle.ConstantTimeCompare([]byte(got), []byte(b.sessionTok)) != 1 {
			writeBridgeErr(w, http.StatusUnauthorized, errors.New("invalid local app session"))
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		fn(w, r)
	}
}

func (b *bridgeServer) ensureHub() *bridgeEventHub {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.hub == nil {
		ctx := b.ctx
		if ctx == nil {
			ctx = b.srvContextFallback()
		}
		b.hub = newBridgeEventHub(ctx, b.resolveEndpoints, b.streamCli)
	}
	return b.hub
}

func (b *bridgeServer) publishHostEvent(topic, kind string, payload map[string]any) {
	if b == nil {
		return
	}
	flat := map[string]any{
		"source": "host",
		"topic":  topic,
		"kind":   kind,
	}
	if payload != nil {
		flat["payload"] = payload
	}
	b.ensureHub().publish(streamEvent{
		Source:  "host",
		Topic:   topic,
		Kind:    kind,
		Payload: payload,
		Flat:    flat,
	})
}

// publishGateDecision broadcasts a local pre-network fence decision immediately over SSE
// with zero polling delay.
func (b *bridgeServer) publishGateDecision(d GateDecision) {
	if b == nil {
		return
	}
	flat := map[string]any{
		"source":    "gate",
		"topic":     "gate",
		"kind":      strings.ToLower(d.Decision),
		"agent":     d.Agent,
		"decision":  d.Decision,
		"category":  d.Category,
		"ruleSpace": d.RuleSpace,
		"toolClass": d.ToolClass,
		"why":       d.Why,
		"receipt":   d.Receipt,
		"atUnix":    d.AtUnix,
	}
	b.ensureHub().publish(streamEvent{
		Source:  "gate",
		Topic:   "gate",
		Kind:    strings.ToLower(d.Decision),
		Payload: flat,
		Flat:    flat,
	})
}

// handleHostEvents multiplexes host, judge, memory, and gate events over a single
// EventSource connection so the desktop UI keeps 1 persistent loopback SSE socket.
func (b *bridgeServer) handleHostEvents(w http.ResponseWriter, r *http.Request) {
	b.markPageReady()
	b.serveSubscribedSSE(w, r, "all")
}

func (b *bridgeServer) handleHostMemoryEvents(w http.ResponseWriter, r *http.Request) {
	b.serveSubscribedSSE(w, r, "memory")
}

func (b *bridgeServer) handleHostJudgeEvents(w http.ResponseWriter, r *http.Request) {
	b.serveSubscribedSSE(w, r, "judge")
}

func (b *bridgeServer) handleHostGateEvents(w http.ResponseWriter, r *http.Request) {
	b.serveSubscribedSSE(w, r, "gate")
}

func (b *bridgeServer) serveSubscribedSSE(w http.ResponseWriter, r *http.Request, filter string) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeBridgeErr(w, http.StatusInternalServerError, errors.New("streaming unsupported"))
		return
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)

	hub := b.ensureHub()
	var sub *eventSubscriber
	if filter == "all" {
		sub = hub.subscribe(128)
		initFrame, _ := json.Marshal(map[string]any{
			"source":     "host",
			"topic":      "connected",
			"kind":       "unified",
			"judgeLive":  hub.judgeLive.Load(),
			"memoryLive": hub.memoryLive.Load(),
		})
		_, _ = fmt.Fprintf(w, "data: %s\n\n", string(initFrame))
		flusher.Flush()
	} else {
		sub = hub.subscribe(64, filter)
		_, _ = fmt.Fprintf(w, "data: {\"source\":\"%s\",\"topic\":\"connected\",\"kind\":\"%s\"}\n\n", filter, filter)
		flusher.Flush()
	}
	defer sub.close()

	keepalive := time.NewTicker(25 * time.Second)
	defer keepalive.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-keepalive.C:
			_, _ = fmt.Fprintf(w, ": keepalive\n\n")
			flusher.Flush()
		case ev, ok := <-sub.ch:
			if !ok {
				return
			}
			frame := ev.Flat
			if frame == nil {
				frame = map[string]any{
					"source":  ev.Source,
					"topic":   ev.Topic,
					"kind":    ev.Kind,
					"seq":     ev.Seq,
					"payload": ev.Payload,
				}
			}
			if raw, err := json.Marshal(frame); err == nil {
				_, _ = fmt.Fprintf(w, "data: %s\n\n", string(raw))
				flusher.Flush()
			}
		}
	}
}

func extractGateFrameFromJudgeSSE(eventTopic, rawData string) map[string]any {
	var env map[string]any
	if err := json.Unmarshal([]byte(rawData), &env); err != nil || env == nil {
		return nil
	}
	topic, _ := env["topic"].(string)
	if topic == "" {
		topic = eventTopic
	}
	if topic != "gate" {
		return nil
	}
	payload, _ := env["payload"].(map[string]any)
	if payload == nil {
		payload = env
	}
	kind, _ := env["kind"].(string)
	dec, _ := payload["decision"].(string)
	if dec == "" {
		dec = strings.ToUpper(kind)
	}
	if kind == "" {
		kind = strings.ToLower(dec)
	}
	return map[string]any{
		"topic":     "gate",
		"kind":      kind,
		"agent":     payload["agent"],
		"decision":  dec,
		"ruleSpace": payload["ruleSpace"],
		"toolClass": payload["toolClass"],
		"prefix":    payload["prefix"],
		"why":       payload["why"],
		"receipt":   payload["receipt"],
		"atUnix":    payload["atUnix"],
	}
}
