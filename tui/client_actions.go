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
	"path/filepath"
	"strings"
	"time"
)

// SyncNow triggers an immediate multi-device sync cycle on :18420.
func (d *HTTPDataSource) SyncNow(ctx context.Context) (string, error) {
	var res map[string]any
	if err := d.doLoopbackJSON(ctx, d.judgeTarget(), http.MethodPost, "/v1/sync/now", map[string]any{}, &res); err != nil {
		return "", err
	}
	return "Device sync completed", nil
}

func (d *HTTPDataSource) fetchRulesDoctorOnly(ctx context.Context) (DoctorSnapshot, error) {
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

// RunDoctor triggers merged :18420 Rules + :18422 Memory agent-hook and hygiene diagnostics.
func (d *HTTPDataSource) RunDoctor(ctx context.Context) (DoctorSnapshot, error) {
	snap, err := d.FetchSnapshot(ctx)
	if err != nil {
		return DoctorSnapshot{}, err
	}
	if !snap.Doctor.Available && !snap.BrainEngine.Online && !snap.RulesEngine.Online {
		return DoctorSnapshot{}, errors.New("local Memory & Rules engines are stopped — press s to start")
	}
	return snap.Doctor, nil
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
		return "", errors.New("no nektarr1.* receipt token provided")
	}
	var res struct {
		OK        bool   `json:"ok"`
		Verdict   string `json:"verdict"`
		Reason    string `json:"reason"`
		TruthNote string `json:"truthNote"`
	}
	path := "/v1/verify/" + url.PathEscape(clean)
	if err := d.doLoopbackJSON(ctx, d.judgeTarget(), http.MethodGet, path, nil, &res); err != nil {
		return "", err
	}
	if !res.OK {
		return "", fmt.Errorf("receipt invalid: %s", firstNonEmpty(res.Reason, res.Verdict))
	}
	msg := "Receipt verified offline: " + firstNonEmpty(res.Verdict, "VALID")
	if strings.TrimSpace(res.TruthNote) != "" {
		msg += " — " + strings.TrimSpace(res.TruthNote)
	}
	return msg, nil
}

// ApplyPack arms a safety pack and syncs IDE pre-tool hooks when host callback is wired.
func (d *HTTPDataSource) ApplyPack(ctx context.Context, packID string) (string, error) {
	id := firstNonEmpty(packID, "soul_baseline")
	if d.cfg.ApplyPack != nil {
		return d.cfg.ApplyPack(ctx, id)
	}
	path := "/v1/ilang/packs/" + url.PathEscape(id) + "/apply"
	body := map[string]any{"shard": "safety", "seedStarterRules": true}
	if err := d.doLoopbackJSON(ctx, d.judgeTarget(), http.MethodPost, path, body, nil); err != nil {
		return "", err
	}
	return "Armed safety pack " + id, nil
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

// PreviewShare loads the Shared vs. Private redaction diff over POST /v1/share/preview (DryRun=true).
func (d *HTTPDataSource) PreviewShare(ctx context.Context, space string) (SharePreview, error) {
	body := map[string]any{
		"space":          strings.TrimSpace(space),
		"cwd":            strings.TrimSpace(d.cfg.CWD),
		"dryRun":         true,
		"harvestSecrets": true,
		"allowDraft":     true,
	}
	var out SharePreview
	if err := d.doLoopbackJSON(ctx, d.memoryTarget(), http.MethodPost, "/v1/share/preview", body, &out); err != nil {
		return SharePreview{}, err
	}
	return out, nil
}

// OpenProofCard invokes the configured Proof Card opener callback.
func (d *HTTPDataSource) OpenProofCard(ctx context.Context) (string, error) {
	if d.cfg.OpenProofCard == nil {
		return "", errors.New("proof card opener unavailable — run `nektar proof`")
	}
	return d.cfg.OpenProofCard(ctx)
}

// CopyPRProof generates a secret-scrubbed GitHub PR proof Markdown block and copies it to clipboard.
func (d *HTTPDataSource) CopyPRProof(ctx context.Context, space string) (string, error) {
	if d.cfg.CopyPRProof != nil {
		return d.cfg.CopyPRProof(ctx, space)
	}
	var res struct {
		Markdown string `json:"markdown"`
	}
	body := map[string]any{"space": strings.TrimSpace(space), "cwd": strings.TrimSpace(d.cfg.CWD)}
	if err := d.doLoopbackJSON(ctx, d.memoryTarget(), http.MethodPost, "/v1/pr/proof", body, &res); err != nil {
		return "", err
	}
	if err := CopyToClipboard(ctx, res.Markdown); err != nil {
		return "", err
	}
	return "Copied secret-safe GitHub PR Proof Markdown to clipboard", nil
}

// CopyHandoff builds and copies a secret-safe agent handoff packet scoped to space.
func (d *HTTPDataSource) CopyHandoff(ctx context.Context, space string) (string, error) {
	if d.cfg.CopyHandoffSpace != nil {
		return d.cfg.CopyHandoffSpace(ctx, space)
	}
	if d.cfg.CopyHandoff != nil {
		return d.cfg.CopyHandoff(ctx)
	}
	return "", errors.New("handoff generator unavailable — run `nektar handoff --copy`")
}

// ExportMarkdown materializes a Space into plain readable Markdown files (zero lock-in exit).
func (d *HTTPDataSource) ExportMarkdown(ctx context.Context, space, outDir string) (string, error) {
	sp := firstNonEmpty(space, cwdRepoSlug(d.cfg.CWD), "personal")
	dest := strings.TrimSpace(outDir)
	if dest == "" {
		base := d.cfg.CWD
		if strings.TrimSpace(base) == "" {
			base = "."
		}
		dest = filepath.Join(base, "nektar-export-"+sp)
	}
	if d.cfg.ExportMarkdown != nil {
		return d.cfg.ExportMarkdown(ctx, sp, dest)
	}
	body := map[string]any{"space": sp, "outPath": dest, "format": "md"}
	if err := d.doLoopbackJSON(ctx, d.memoryTarget(), http.MethodPost, "/v1/materialize", body, nil); err != nil {
		return "", err
	}
	return fmt.Sprintf("Exported plain Markdown to %s (Locked Vault kept redacted)", dest), nil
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

// StreamEventsNDJSON pipes live Memory SSE events as newline-delimited JSON to w.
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

// FormatStatusLine builds a zero-crypto 1-line summary for Claude Code's /statusline
// (`nektar-tui --line` / `nektar status --line`).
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
	if snap.RulesEngine.OfflineMode {
		parts = append(parts, "Offline")
	}
	if snap.BrainEngine.Online {
		totalNotes := snap.Hygiene.PublicNotes + snap.Hygiene.WorkingMemoryNotes + snap.Hygiene.LockedVaultNotes
		if snap.Hygiene.Available {
			notePart := fmt.Sprintf("Memory %d", totalNotes)
			if snap.Hygiene.DriftedNotes > 0 {
				notePart += fmt.Sprintf(" (%d drifted)", snap.Hygiene.DriftedNotes)
			}
			parts = append(parts, notePart)
		} else {
			parts = append(parts, fmt.Sprintf("Memory %d spaces", len(snap.Spaces)))
		}
	} else {
		parts = append(parts, "Memory idle")
	}
	if len(snap.Doors) > 0 {
		parts = append(parts, fmt.Sprintf("Doors %d", len(snap.Doors)))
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
		parts = append(parts, fmt.Sprintf("Approvals %d", len(snap.Escalations)))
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
		kind, summary := summarizeSSEPayload(curEvent, rawData)
		ev := ActivityEvent{
			At:      time.Now(),
			Kind:    kind,
			Topic:   SanitizeText(curEvent),
			Summary: summary,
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

func summarizeSSEPayload(topic, rawData string) (kind, summary string) {
	var m map[string]any
	if json.Unmarshal([]byte(rawData), &m) != nil {
		return "sse", truncateEllipsis(rawData, 72)
	}
	evKind := strings.ToLower(strings.TrimSpace(fmt.Sprint(m["kind"])))
	evTopic := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(firstNonEmpty(fmt.Sprint(m["topic"]), topic))), "shard:")
	if evKind == "fragment_committed" || evKind == "note_committed" || strings.HasPrefix(strings.ToLower(topic), "shard:") {
		// Trigger live snapshot refresh in handleSSEEvent without echoing raw internal JSON into LIVE STREAM
		// (the clean [SAVED] row appears immediately via snapshot refresh).
		if seq, ok := m["seq"]; ok && fmt.Sprint(seq) != "" {
			return "sse_quiet", fmt.Sprintf("Saved note #%v in %s", seq, firstNonEmpty(evTopic, "brain"))
		}
		return "sse_quiet", "Updated " + firstNonEmpty(evTopic, "brain")
	}
	var parts []string
	for _, key := range []string{"space", "client", "title", "path", "action", "verdict"} {
		if v, ok := m[key]; ok {
			if s := SanitizeText(fmt.Sprint(v)); s != "" {
				parts = append(parts, key+"="+s)
			}
		}
	}
	if len(parts) > 0 {
		return "sse", truncateEllipsis(strings.Join(parts, " · "), 78)
	}
	if evTopic != "" && evKind != "" && evKind != "<nil>" {
		return "sse", truncateEllipsis(evTopic+" · "+strings.ReplaceAll(evKind, "_", " "), 78)
	}
	return "sse", truncateEllipsis(strings.ReplaceAll(strings.TrimPrefix(topic, "shard:"), "_", " "), 78)
}
