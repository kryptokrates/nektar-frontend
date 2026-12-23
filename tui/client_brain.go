package tui

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

func (d *HTTPDataSource) fetchBrainCore(ctx context.Context, mu *sync.Mutex, snap *Snapshot) {
	var health struct {
		OK           bool   `json:"ok"`
		Version      string `json:"version"`
		Network      string `json:"network"`
		SessionCount int    `json:"sessionCount"`
	}
	if err := d.doLoopbackJSON(ctx, d.memoryPublicTarget(), http.MethodGet, "/v1/health", nil, &health); err != nil || !health.OK {
		return
	}

	var impWrap struct {
		Stats ImpactStats `json:"stats"`
	}
	_ = d.doLoopbackJSON(ctx, d.memoryTarget(), http.MethodGet, "/v1/stats/impact", nil, &impWrap)

	var grWrap struct {
		Items []UndoItem `json:"items"`
	}
	_ = d.doLoopbackJSON(ctx, d.memoryTarget(), http.MethodGet, "/v1/grace", nil, &grWrap)

	var hygWrap struct {
		Summary HygieneStats `json:"summary"`
	}
	hygOK := d.doLoopbackJSON(ctx, d.memoryTarget(), http.MethodGet, "/v1/hygiene/summary", nil, &hygWrap) == nil

	mu.Lock()
	defer mu.Unlock()
	snap.BrainEngine.Online = true
	snap.BrainEngine.Version = health.Version
	snap.BrainEngine.Network = health.Network
	snap.BrainEngine.SessionCount = health.SessionCount
	snap.Impact = impWrap.Stats
	snap.UndoQueue = grWrap.Items
	if hygOK {
		hygWrap.Summary.Available = true
		snap.Hygiene = hygWrap.Summary
	}
}

func (d *HTTPDataSource) fetchBrainSpacesAndSessions(ctx context.Context, mu *sync.Mutex, snap *Snapshot) {
	var spWrap struct {
		Spaces []SpaceItem `json:"spaces"`
	}
	_ = d.doLoopbackJSON(ctx, d.memoryTarget(), http.MethodGet, "/v1/spaces", nil, &spWrap)

	var sesWrap struct {
		Sessions []SessionItem `json:"sessions"`
	}
	_ = d.doLoopbackJSON(ctx, d.memoryTarget(), http.MethodGet, "/v1/sessions?limit=25", nil, &sesWrap)

	var commits []CommitItem
	for i := 0; i < min(len(spWrap.Spaces), 3); i++ {
		spName := spWrap.Spaces[i].Name
		if strings.TrimSpace(spName) == "" {
			continue
		}
		var cmWrap struct {
			Commits []CommitItem `json:"commits"`
		}
		path := "/v1/spaces/" + url.PathEscape(spName) + "/commits"
		if d.doLoopbackJSON(ctx, d.memoryTarget(), http.MethodGet, path, nil, &cmWrap) == nil {
			for _, cm := range cmWrap.Commits {
				if cm.Space == "" {
					cm.Space = spName
				}
				commits = append(commits, cm)
			}
		}
	}

	mu.Lock()
	defer mu.Unlock()
	snap.Spaces = spWrap.Spaces
	snap.Sessions = sesWrap.Sessions
	snap.Commits = commits
}

func (d *HTTPDataSource) fetchBrainHistoryAndAgents(ctx context.Context, mu *sync.Mutex, snap *Snapshot) {
	var clWrap struct {
		Clients []AgentItem `json:"clients"`
	}
	_ = d.doLoopbackJSON(ctx, d.memoryTarget(), http.MethodGet, "/v1/dock/clients", nil, &clWrap)

	var trWrap struct {
		Traces []struct {
			AnchorTxID string                  `json:"anchorTxid"`
			Transition wireCanonicalTransition `json:"transition"`
		} `json:"traces"`
	}
	_ = d.doLoopbackJSON(ctx, d.memoryTarget(), http.MethodGet, "/v1/traces?limit=40", nil, &trWrap)

	var accWrap struct {
		Entries []AccessLogItem `json:"entries"`
	}
	_ = d.doLoopbackJSON(ctx, d.memoryTarget(), http.MethodGet, "/v1/access-log?limit=40", nil, &accWrap)

	var vaWrap struct {
		Entries []VaultAuditItem `json:"entries"`
	}
	_ = d.doLoopbackJSON(ctx, d.memoryTarget(), http.MethodGet, "/v1/vault/audit?limit=50", nil, &vaWrap)

	traces := make([]TraceItem, 0, len(trWrap.Traces))
	for _, t := range trWrap.Traces {
		tr := t.Transition
		traces = append(traces, TraceItem{
			ID:            tr.ID,
			Space:         tr.Space,
			SessionID:     tr.SessionID,
			SessionSeq:    tr.SessionSeq,
			Client:        tr.Client,
			EventKind:     tr.EventKind,
			ToolName:      tr.ToolName,
			Summary:       tr.Summary,
			PrevTraceHash: tr.PrevTraceHash,
			InputDigest:   tr.InputDigest,
			OutputDigest:  tr.OutputDigest,
			AnchorTxID:    t.AnchorTxID,
			TimestampMS:   tr.TimestampMS,
		})
	}
	slices.SortFunc(traces, func(a, b TraceItem) int {
		if a.TimestampMS != b.TimestampMS {
			if a.TimestampMS > b.TimestampMS {
				return -1
			}
			return 1
		}
		return strings.Compare(b.ID, a.ID)
	})

	mu.Lock()
	defer mu.Unlock()
	snap.Agents = clWrap.Clients
	snap.Traces = traces
	snap.AccessLog = accWrap.Entries
	snap.VaultAudit = vaWrap.Entries
}

// ListTodos loads open todos across all Spaces (GET /v1/todos).
func (d *HTTPDataSource) ListTodos(ctx context.Context) ([]TodoItem, error) {
	var out struct {
		Todos []TodoItem `json:"todos"`
	}
	if err := d.doLoopbackJSON(ctx, d.memoryTarget(), http.MethodGet, "/v1/todos", nil, &out); err != nil {
		return nil, err
	}
	return out.Todos, nil
}

// AddTodo appends a todo to a Space's todos.md (POST /v1/todos).
func (d *HTTPDataSource) AddTodo(ctx context.Context, space, text string) (string, error) {
	sp := firstNonEmpty(space, "personal")
	body := map[string]any{"space": sp, "text": strings.TrimSpace(text)}
	if err := d.doLoopbackJSON(ctx, d.memoryTarget(), http.MethodPost, "/v1/todos", body, nil); err != nil {
		return "", err
	}
	return fmt.Sprintf("Added todo to %s: %s", sp, truncateEllipsis(text, 44)), nil
}

// CompleteTodo ticks a todo (POST /v1/todos/done).
func (d *HTTPDataSource) CompleteTodo(ctx context.Context, space, id string) (string, error) {
	var res struct {
		Todo TodoItem `json:"todo"`
	}
	body := map[string]any{"space": space, "id": id}
	if err := d.doLoopbackJSON(ctx, d.memoryTarget(), http.MethodPost, "/v1/todos/done", body, &res); err != nil {
		return "", err
	}
	return "Done: " + truncateEllipsis(res.Todo.Text, 50), nil
}

// SellSpace syncs ONLY Public-zone (level 0) notes from Brain to the Space's Law Book on :18420
// and publishes a pay-per-answer BRC-105 offer strictly capped at maxPublicTier=0.
func (d *HTTPDataSource) SellSpace(ctx context.Context, space string, priceSats uint64) (string, error) {
	sp := strings.TrimSpace(space)
	if sp == "" || priceSats == 0 {
		return "", errors.New("space and positive price in sats are required")
	}
	var synced struct {
		Shard       string `json:"shard"`
		PublicCount int    `json:"publicCount"`
		Synced      int    `json:"synced"`
	}
	syncPath := "/v1/spaces/" + url.PathEscape(sp) + "/sync-public"
	if err := d.doLoopbackJSON(ctx, d.memoryTarget(), http.MethodPost, syncPath, map[string]any{}, &synced); err != nil {
		return "", err
	}
	if synced.PublicCount == 0 {
		return "", errors.New("nothing to sell yet — only Public notes can be sold; mark notes Public first")
	}
	shard := firstNonEmpty(synced.Shard, sanitizeSellShard(sp))
	pubBody := map[string]any{
		"shard":            shard,
		"offerId":          shard,
		"title":            sp,
		"summary":          fmt.Sprintf("Verified answers from %d Public note(s) in %s", synced.PublicCount, sp),
		"maxPublicTier":    0,
		"verdictPriceSats": priceSats,
		"tunnel":           true,
	}
	if err := d.doLoopbackJSON(ctx, d.judgeTarget(), http.MethodPost, "/v1/offers/publish", pubBody, nil); err != nil {
		return "", err
	}
	return fmt.Sprintf("Selling %s (%d Public notes) for %d sats/answer", sp, synced.PublicCount, priceSats), nil
}

// StopSellingSpace revokes a published paid offer for a Space (DELETE /v1/offers/revoke).
func (d *HTTPDataSource) StopSellingSpace(ctx context.Context, offer SellingSpaceItem) (string, error) {
	body := map[string]any{
		"hubUrl":  offer.HubURL,
		"offerId": offer.OfferID,
		"shard":   offer.Space,
	}
	if err := d.doLoopbackJSON(ctx, d.judgeTarget(), http.MethodDelete, "/v1/offers/revoke", body, nil); err != nil {
		return "", err
	}
	return "Stopped selling " + firstNonEmpty(offer.Space, offer.OfferID), nil
}

// Recall executes a live Brain search over POST /v1/recall.
func (d *HTTPDataSource) Recall(ctx context.Context, query, space string, limit int) ([]RecallNote, error) {
	if limit <= 0 {
		limit = 15
	}
	body := map[string]any{
		"query":                strings.TrimSpace(query),
		"space":                strings.TrimSpace(space),
		"limit":                limit,
		"allowUnanchoredDraft": true,
		"ownerView":            true,
	}
	var out struct {
		Notes []RecallNote `json:"notes"`
	}
	if err := d.doLoopbackJSON(ctx, d.memoryTarget(), http.MethodPost, "/v1/recall", body, &out); err != nil {
		return nil, err
	}
	return out.Notes, nil
}

// ListSpaceTree loads a Space's GitHub-style file tree and recent edit history
// over GET /v1/spaces/{space}/tree.
func (d *HTTPDataSource) ListSpaceTree(ctx context.Context, space string) (SpaceTree, error) {
	sp := strings.TrimSpace(space)
	if sp == "" {
		return SpaceTree{}, errors.New("no space selected")
	}
	var out SpaceTree
	path := "/v1/spaces/" + url.PathEscape(sp) + "/tree"
	if err := d.doLoopbackJSON(ctx, d.memoryTarget(), http.MethodGet, path, nil, &out); err != nil {
		return SpaceTree{}, err
	}
	return out, nil
}

// ReadSpaceFile returns the decrypted text of one file. Locked Vault files are only read when
// reveal is true (explicit owner action): whole-file secrets via the audited vault reader,
// otherwise via GET /v1/spaces/{space}/file?locked=1.
func (d *HTTPDataSource) ReadSpaceFile(ctx context.Context, space string, file SpaceFile, reveal bool) (string, error) {
	sp := strings.TrimSpace(space)
	locked := file.Level >= 80
	if locked && !reveal {
		return "", errors.New("locked vault file is sealed")
	}
	var out struct {
		Text string `json:"text"`
		Item struct {
			Text string `json:"text"`
		} `json:"item"`
	}
	if locked && file.LockedSeq > 0 {
		body := map[string]any{"space": sp, "seq": file.LockedSeq}
		if err := d.doLoopbackJSON(ctx, d.memoryTarget(), http.MethodPost, "/v1/vault/items/read", body, &out); err != nil {
			return "", err
		}
		return firstNonEmpty(out.Item.Text, out.Text), nil
	}
	q := url.Values{}
	q.Set("path", file.Path)
	if locked {
		q.Set("locked", "1")
	}
	path := "/v1/spaces/" + url.PathEscape(sp) + "/file?" + q.Encode()
	if err := d.doLoopbackJSON(ctx, d.memoryTarget(), http.MethodGet, path, nil, &out); err != nil {
		return "", err
	}
	return out.Text, nil
}

// DiffSpace returns the per-file changes between two Space commits (GET /v1/spaces/{space}/diff).
func (d *HTTPDataSource) DiffSpace(ctx context.Context, space, fromCommit, toCommit string) ([]SpaceDiffEntry, error) {
	q := url.Values{}
	if f := strings.TrimSpace(fromCommit); f != "" {
		q.Set("from", f)
	}
	q.Set("to", strings.TrimSpace(toCommit))
	var out struct {
		Changes []SpaceDiffEntry `json:"changes"`
	}
	path := "/v1/spaces/" + url.PathEscape(strings.TrimSpace(space)) + "/diff?" + q.Encode()
	if err := d.doLoopbackJSON(ctx, d.memoryTarget(), http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return out.Changes, nil
}

// Remember saves a private note into Brain over POST /v1/remember.
func (d *HTTPDataSource) Remember(ctx context.Context, space, text string) (string, error) {
	cleanText := strings.TrimSpace(text)
	if cleanText == "" {
		return "", errors.New("note text cannot be empty")
	}
	sp := firstNonEmpty(space, "personal")
	body := map[string]any{
		"space":  sp,
		"text":   cleanText,
		"source": "nektar-tui",
	}
	var res struct {
		Seq int64 `json:"seq"`
	}
	if err := d.doLoopbackJSON(ctx, d.memoryTarget(), http.MethodPost, "/v1/remember", body, &res); err != nil {
		return "", err
	}
	return fmt.Sprintf("Saved to %s (#%d): %s", sp, res.Seq, truncateEllipsis(cleanText, 44)), nil
}

// Undo cancels a pending auto-saved memory within the 5-minute grace window.
func (d *HTTPDataSource) Undo(ctx context.Context, captureID string) (string, error) {
	var res struct {
		OK      bool   `json:"ok"`
		Space   string `json:"space"`
		Preview string `json:"preview"`
	}
	body := map[string]string{"captureId": strings.TrimSpace(captureID)}
	if err := d.doLoopbackJSON(ctx, d.memoryTarget(), http.MethodPost, "/v1/grace/undo", body, &res); err != nil {
		return "", err
	}
	return fmt.Sprintf("Undid auto-save in %s: %s", firstNonEmpty(res.Space, "brain"), truncateEllipsis(res.Preview, 44)), nil
}

// SyncNow triggers an immediate multi-device sync cycle on :18420.
func (d *HTTPDataSource) SyncNow(ctx context.Context) (string, error) {
	var res map[string]any
	if err := d.doLoopbackJSON(ctx, d.judgeTarget(), http.MethodPost, "/v1/sync/now", map[string]any{}, &res); err != nil {
		return "", err
	}
	return "Device sync completed", nil
}

// RunDoctor triggers live health checks on :18420.
func (d *HTTPDataSource) RunDoctor(ctx context.Context) (DoctorSnapshot, error) {
	var raw struct {
		Verdict   string            `json:"verdict"`
		Checks    []DoctorCheckItem `json:"checks"`
		NextSteps []string          `json:"nextSteps"`
	}
	if err := d.doLoopbackJSON(ctx, d.judgeTarget(), http.MethodPost, "/v1/doctor", map[string]any{}, &raw); err != nil {
		return DoctorSnapshot{}, err
	}
	return DoctorSnapshot{
		Available: true,
		Verdict:   firstNonEmpty(raw.Verdict, "green"),
		Checks:    raw.Checks,
		NextSteps: raw.NextSteps,
	}, nil
}

// DecideEscalation approves or denies a pending operator escalation on :18420.
func (d *HTTPDataSource) DecideEscalation(ctx context.Context, id string, approve bool) (string, error) {
	path := "/v1/escalations/" + url.PathEscape(strings.TrimSpace(id)) + "/decide"
	body := map[string]any{"approve": approve, "note": "decided via nektar-tui"}
	if err := d.doLoopbackJSON(ctx, d.judgeTarget(), http.MethodPost, path, body, nil); err != nil {
		return "", err
	}
	if approve {
		return "Allowed escalation " + truncateEllipsis(id, 16), nil
	}
	return "Denied escalation " + truncateEllipsis(id, 16) + " (signed DENIED receipt logged)", nil
}

// VerifyToken checks a literal nektarr1.* receipt token against local :18420 /v1/verify/{token}.
func (d *HTTPDataSource) VerifyToken(ctx context.Context, token string) (string, error) {
	clean := strings.TrimSpace(token)
	if clean == "" {
		return "", errors.New("no nektarr1.* receipt token on this entry")
	}
	var res struct {
		OK      bool   `json:"ok"`
		Verdict string `json:"verdict"`
		Reason  string `json:"reason"`
	}
	path := "/v1/verify/" + url.PathEscape(clean)
	if err := d.doLoopbackJSON(ctx, d.judgeTarget(), http.MethodGet, path, nil, &res); err != nil {
		return "", err
	}
	if !res.OK {
		return "", fmt.Errorf("receipt invalid: %s", firstNonEmpty(res.Reason, res.Verdict))
	}
	return "Receipt verified offline: " + firstNonEmpty(res.Verdict, "VALID"), nil
}

// ApplyPack arms a built-in zero-Datalog safety pack via POST /v1/ilang/packs/{id}/apply.
func (d *HTTPDataSource) ApplyPack(ctx context.Context, packID string) (string, error) {
	id := firstNonEmpty(packID, "soul_baseline")
	path := "/v1/ilang/packs/" + url.PathEscape(id) + "/apply"
	body := map[string]any{"shard": defaultRulesSpace, "seedStarterRules": true}
	if err := d.doLoopbackJSON(ctx, d.judgeTarget(), http.MethodPost, path, body, nil); err != nil {
		return "", err
	}
	return "Armed rule pack " + id, nil
}

// BackupNow triggers an immediate encrypted WAL-safe backup on :18420.
func (d *HTTPDataSource) BackupNow(ctx context.Context) (string, error) {
	var res map[string]any
	if err := d.doLoopbackJSON(ctx, d.judgeTarget(), http.MethodPost, "/v1/autonomy/backup", map[string]any{}, &res); err != nil {
		return "", err
	}
	return "Encrypted backup completed", nil
}

// SetKillSwitch toggles the local emergency kill switch on :18420.
func (d *HTTPDataSource) SetKillSwitch(ctx context.Context, enabled bool) (string, error) {
	body := map[string]bool{"enabled": enabled}
	if err := d.doLoopbackJSON(ctx, d.judgeTarget(), http.MethodPost, "/v1/automation/kill", body, nil); err != nil {
		return "", err
	}
	if enabled {
		return "Kill switch ENGAGED", nil
	}
	return "Kill switch cleared", nil
}

// SetMode switches the local operating mode (Guardrail | Strict | Freeze | Offline).
func (d *HTTPDataSource) SetMode(ctx context.Context, mode RuleMode, arg string) (string, error) {
	if d.cfg.SetMode == nil {
		return "Mode set to " + string(mode), nil
	}
	return d.cfg.SetMode(ctx, mode, arg)
}

// OpenProofCard invokes the configured Proof Card opener callback.
func (d *HTTPDataSource) OpenProofCard(ctx context.Context) (string, error) {
	if d.cfg.OpenProofCard == nil {
		return "", errors.New("proof card opener unavailable — run `nektar proof`")
	}
	return d.cfg.OpenProofCard(ctx)
}

// CopyHandoff builds and copies a secret-safe agent handoff packet to the clipboard.
func (d *HTTPDataSource) CopyHandoff(ctx context.Context) (string, error) {
	if d.cfg.CopyHandoff == nil {
		return "", errors.New("handoff generator unavailable — run `nektar handoff -copy`")
	}
	return d.cfg.CopyHandoff(ctx)
}

// StartEngines boots local background daemons via the host callback.
func (d *HTTPDataSource) StartEngines(ctx context.Context) (string, error) {
	if d.cfg.StartEngines == nil {
		return "", errors.New("run `nektar up` to start background engines")
	}
	return d.cfg.StartEngines(ctx)
}

// ConnectAgent wires or reconciles one detected AI agent via the host callback.
func (d *HTTPDataSource) ConnectAgent(ctx context.Context, agentID string) (string, error) {
	if d.cfg.ConnectAgent == nil {
		return "", errors.New("run `nektar setup` to connect your AI agents")
	}
	return d.cfg.ConnectAgent(ctx, agentID)
}

// SubscribeEvents streams live Server-Sent Events from nektar-memory /events over loopback.
func (d *HTTPDataSource) SubscribeEvents(ctx context.Context) (<-chan ActivityEvent, error) {
	cleanBase := strings.TrimRight(strings.TrimSpace(d.cfg.MemoryURL), "/")
	if cleanBase == "" || !isLoopbackEndpointURL(cleanBase) {
		return nil, fmt.Errorf("refusing non-loopback SSE URL %q", d.cfg.MemoryURL)
	}
	ch := make(chan ActivityEvent, 32)
	go d.runSSELoop(ctx, cleanBase+"/events", ch)
	return ch, nil
}

// StreamEventsNDJSON pipes live Brain SSE events as newline-delimited JSON to w (`nektar-tui --stream-json`).
func (d *HTTPDataSource) StreamEventsNDJSON(ctx context.Context, w io.Writer) error {
	ch, err := d.SubscribeEvents(ctx)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(w)
	for {
		select {
		case <-ctx.Done():
			return nil
		case ev, ok := <-ch:
			if !ok {
				return nil
			}
			if err := enc.Encode(map[string]any{
				"at":      ev.At.UTC().Format(time.RFC3339),
				"kind":    ev.Kind,
				"topic":   ev.Topic,
				"summary": ev.Summary,
			}); err != nil {
				return err
			}
		}
	}
}

// FormatStatusLine builds a compact 1-line summary suitable for Claude Code's /statusline
// (`nektar-tui --line` / `nektar status --line`) and the persistent bottom status bar.
func FormatStatusLine(snap Snapshot) string {
	dot := "○"
	if snap.RulesEngine.Online || snap.BrainEngine.Online {
		dot = "●"
	}
	mode := snap.ActiveMode
	if mode == "" {
		mode = ModeGuardrail
	}
	parts := []string{dot + " nektar"}
	if snap.RulesEngine.KillSwitch {
		parts = append(parts, "KILL")
	} else {
		parts = append(parts, string(mode))
	}
	if snap.BrainEngine.Online {
		totalNotes := snap.Hygiene.PublicNotes + snap.Hygiene.WorkingMemoryNotes + snap.Hygiene.LockedVaultNotes
		if snap.Hygiene.Available {
			notePart := fmt.Sprintf("Brain %d", totalNotes)
			if snap.Hygiene.DriftedNotes > 0 {
				notePart += fmt.Sprintf(" (%d drifted)", snap.Hygiene.DriftedNotes)
			}
			parts = append(parts, notePart)
		} else {
			parts = append(parts, fmt.Sprintf("Brain %d spaces", len(snap.Spaces)))
		}
	} else {
		parts = append(parts, "Brain idle")
	}
	if len(snap.ArmedRules) > 0 {
		parts = append(parts, "Rules ARMED")
	} else if snap.RulesEngine.Online {
		parts = append(parts, fmt.Sprintf("Rules %d", len(snap.Rules)))
	} else {
		parts = append(parts, "Rules idle")
	}
	if len(snap.UndoQueue) > 0 {
		parts = append(parts, "Undo "+formatCountdown(snap.UndoQueue[0].RemainingSec))
	}
	if len(snap.Escalations) > 0 {
		parts = append(parts, fmt.Sprintf("Escalations %d", len(snap.Escalations)))
	}
	return strings.Join(parts, " · ")
}

func (d *HTTPDataSource) runSSELoop(ctx context.Context, endpoint string, ch chan<- ActivityEvent) {
	defer close(ch)
	streamClient := &http.Client{}
	backoff := time.Second
	for {
		if ctx.Err() != nil {
			return
		}
		err := d.consumeSingleSSE(ctx, streamClient, endpoint, ch)
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			backoff = time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
			if backoff < 10*time.Second {
				backoff *= 2
			}
		}
	}
}

func (d *HTTPDataSource) consumeSingleSSE(ctx context.Context, hc *http.Client, endpoint string, ch chan<- ActivityEvent) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")
	if tok := strings.TrimSpace(d.cfg.MemoryToken); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := hc.Do(req) //nolint:gosec // verified loopback in SubscribeEvents above
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("SSE HTTP %d", resp.StatusCode)
	}

	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 16<<10), 128<<10)
	curEvent := "message"
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "event:") {
			curEvent = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			continue
		}
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		rawData := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if curEvent == "connected" || rawData == "" {
			continue
		}
		ev := ActivityEvent{
			At:      time.Now(),
			Kind:    "sse",
			Topic:   SanitizeText(curEvent),
			Summary: summarizeSSEPayload(curEvent, rawData),
		}
		select {
		case ch <- ev:
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
	}
	return sc.Err()
}

func summarizeSSEPayload(topic, rawData string) string {
	var m map[string]any
	if json.Unmarshal([]byte(rawData), &m) != nil {
		return truncateEllipsis(rawData, 72)
	}
	parts := []string{}
	for _, key := range []string{"space", "shard", "client", "title", "path", "action", "verdict"} {
		if v, ok := m[key]; ok {
			if s := SanitizeText(fmt.Sprint(v)); s != "" {
				parts = append(parts, key+"="+s)
			}
		}
	}
	if len(parts) > 0 {
		return truncateEllipsis(strings.Join(parts, " · "), 78)
	}
	return truncateEllipsis(topic+": "+rawData, 78)
}

func mergeAccessReceipts(snap *Snapshot) {
	for _, a := range snap.AccessLog {
		if strings.TrimSpace(a.Receipt) == "" {
			continue
		}
		snap.Receipts = append(snap.Receipts, ReceiptItem{
			Kind:        "receipt",
			ID:          fmt.Sprintf("access-%d", a.ID),
			Space:       firstNonEmpty(a.Space, "brain"),
			Seq:         uint64(max(a.Seq, 0)),
			Verdict:     "RECORDED",
			Summary:     fmt.Sprintf("%s %s via %s", a.Op, firstNonEmpty(a.Tool, "brain"), firstNonEmpty(a.Client, "local")),
			Token:       a.Receipt,
			TimestampMS: a.TimeUnix * 1000,
		})
	}
	slices.SortFunc(snap.Receipts, func(a, b ReceiptItem) int {
		if a.TimestampMS != b.TimestampMS {
			if a.TimestampMS > b.TimestampMS {
				return -1
			}
			return 1
		}
		return strings.Compare(b.ID, a.ID)
	})
}

func mergeArmedBadges(snap *Snapshot) {
	if len(snap.ArmedRules) == 0 {
		return
	}
	for i := range snap.Agents {
		lbl := strings.ToLower(strings.TrimSpace(snap.Agents[i].Label))
		id := strings.ToLower(strings.TrimSpace(snap.Agents[i].ID))
		for _, armed := range snap.ArmedRules {
			a := strings.ToLower(strings.TrimSpace(armed))
			if a == lbl || a == id || strings.Contains(lbl, a) || strings.Contains(a, id) {
				snap.Agents[i].RulesArmed = true
				break
			}
		}
	}
	if len(snap.Agents) == 0 {
		for _, armed := range snap.ArmedRules {
			snap.Agents = append(snap.Agents, AgentItem{
				ID:         strings.ToLower(armed),
				Label:      armed,
				RulesArmed: true,
			})
		}
	}
	slices.SortFunc(snap.Agents, func(a, b AgentItem) int {
		if a.Docked != b.Docked {
			if a.Docked {
				return -1
			}
			return 1
		}
		if a.LastSeenAt != b.LastSeenAt {
			if a.LastSeenAt > b.LastSeenAt {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Label, b.Label)
	})
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func normalizeSpaceKey(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	s = strings.ReplaceAll(s, "\\", "-")
	s = strings.ReplaceAll(s, "/", "-")
	return s
}

// mergeFactSpaces ensures spaces that hold structured Law Book facts (and are not internal
// proof-* snapshots) appear in Brain -> Spaces even when they have no Markdown notes yet.
func mergeFactSpaces(snap *Snapshot) {
	if len(snap.SpaceFacts) == 0 {
		return
	}
	existing := make(map[string]bool, len(snap.Spaces))
	for _, sp := range snap.Spaces {
		existing[normalizeSpaceKey(sp.Name)] = true
	}
	var added []SpaceItem
	for name, facts := range snap.SpaceFacts {
		if len(facts) == 0 {
			continue
		}
		low := strings.ToLower(strings.TrimSpace(name))
		if strings.HasPrefix(low, "proof-") || existing[normalizeSpaceKey(name)] {
			continue
		}
		existing[normalizeSpaceKey(name)] = true
		added = append(added, SpaceItem{
			Name:  name,
			State: "facts",
		})
	}
	slices.SortFunc(added, func(a, b SpaceItem) int {
		return strings.Compare(a.Name, b.Name)
	})
	snap.Spaces = append(snap.Spaces, added...)
}
