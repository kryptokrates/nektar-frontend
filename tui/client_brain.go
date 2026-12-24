package tui

import (
	"context"
	"errors"
	"fmt"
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
				if cm.Timestamp == 0 {
					cm.Timestamp = spWrap.Spaces[i].UpdatedAt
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

// fetchBrainDoors loads secret-free {{NAME}} Secret Door handles across active Spaces (never secret values).
func (d *HTTPDataSource) fetchBrainDoors(ctx context.Context, spaces []string) []DoorHandleItem {
	seen := make(map[string]bool)
	var out []DoorHandleItem
	for _, sp := range spaces {
		var wrap struct {
			OK   bool `json:"ok"`
			Hall struct {
				Doors []DoorHandleItem `json:"doors"`
			} `json:"hall"`
		}
		path := "/v1/doors/" + url.PathEscape(sp)
		if d.doLoopbackJSON(ctx, d.memoryTarget(), http.MethodGet, path, nil, &wrap) != nil {
			continue
		}
		for _, door := range wrap.Hall.Doors {
			name := strings.TrimSpace(door.Name)
			if name == "" {
				continue
			}
			key := sp + "\x00" + name
			if seen[key] {
				continue
			}
			seen[key] = true
			door.Space = sp
			out = append(out, door)
		}
	}
	slices.SortFunc(out, func(a, b DoorHandleItem) int {
		if a.Space != b.Space {
			return strings.Compare(a.Space, b.Space)
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out
}

// Recall executes a live Memory search over POST /v1/recall (passing cwd for <2ms live drift checks).
func (d *HTTPDataSource) Recall(ctx context.Context, query, space string, limit int) ([]RecallNote, error) {
	if limit <= 0 {
		limit = 15
	}
	body := map[string]any{
		"query":                strings.TrimSpace(query),
		"space":                strings.TrimSpace(space),
		"cwd":                  strings.TrimSpace(d.cfg.CWD),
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

// ListSpaceNotes loads notes for one Space with live freshness/drift annotations (GET /v1/spaces/{space}/notes).
func (d *HTTPDataSource) ListSpaceNotes(ctx context.Context, space string, limit int) ([]RecallNote, error) {
	sp := strings.TrimSpace(space)
	if sp == "" {
		return nil, errors.New("no space selected")
	}
	if limit <= 0 {
		limit = 50
	}
	var out struct {
		Notes []RecallNote `json:"notes"`
	}
	path := fmt.Sprintf("/v1/spaces/%s/notes?limit=%d", url.PathEscape(sp), limit)
	if err := d.doLoopbackJSON(ctx, d.memoryTarget(), http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	for i := range out.Notes {
		if out.Notes[i].Space == "" {
			out.Notes[i].Space = sp
		}
	}
	return out.Notes, nil
}

// ForgetNote evicts a bad or outdated note from active recall via :18422 /mcp hygiene(action="forget")
// while preserving append-only audit history.
func (d *HTTPDataSource) ForgetNote(ctx context.Context, space string, seq int64) (string, error) {
	sp := strings.TrimSpace(space)
	if sp == "" || seq <= 0 {
		return "", errors.New("select a saved note with a sequence number to forget")
	}
	rpcReq := map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "hygiene",
			"arguments": map[string]any{
				"action": "forget",
				"space":  sp,
				"seq":    seq,
			},
		},
	}
	var rpcResp struct {
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
		Result struct {
			IsError bool `json:"isError"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	if err := d.doLoopbackJSON(ctx, d.memoryTarget(), http.MethodPost, "/mcp", rpcReq, &rpcResp); err != nil {
		return "", err
	}
	if rpcResp.Error != nil && strings.TrimSpace(rpcResp.Error.Message) != "" {
		return "", errors.New(strings.TrimSpace(rpcResp.Error.Message))
	}
	if rpcResp.Result.IsError {
		msg := "could not forget note"
		if len(rpcResp.Result.Content) > 0 && strings.TrimSpace(rpcResp.Result.Content[0].Text) != "" {
			msg = strings.TrimSpace(rpcResp.Result.Content[0].Text)
		}
		return "", errors.New(msg)
	}
	return fmt.Sprintf("Forgot %s #%d from active recall", sp, seq), nil
}

// ListSpaceTree loads a Space's file tree and recent edit history over GET /v1/spaces/{space}/tree.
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
// reveal is true (explicit owner action) and are never cached outside revealText.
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

// Remember saves a private note into Memory over POST /v1/remember.
func (d *HTTPDataSource) Remember(ctx context.Context, space, text string) (string, error) {
	cleanText := strings.TrimSpace(text)
	if cleanText == "" {
		return "", errors.New("note text cannot be empty")
	}
	sp := firstNonEmpty(space, cwdRepoSlug(d.cfg.CWD), "personal")
	body := map[string]any{
		"space":  sp,
		"text":   cleanText,
		"cwd":    strings.TrimSpace(d.cfg.CWD),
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

func mergeCompanionDoctorChecks(snap *Snapshot) {
	if !snap.BrainEngine.Online {
		return
	}
	snap.Doctor.Available = true
	if snap.Doctor.Verdict == "" {
		snap.Doctor.Verdict = "green"
	}
	var seenParts, unseen []string
	now := time.Now()
	for _, a := range snap.Agents {
		if !a.Docked {
			continue
		}
		lbl := firstNonEmpty(a.Label, a.ID)
		if a.LastSeenAt > 0 {
			seenParts = append(seenParts, fmt.Sprintf("%s: hook %s ago", lbl, formatAgeShort(now.Sub(time.UnixMilli(a.LastSeenAt)))))
		} else if a.NeedsRestart() {
			unseen = append(unseen, lbl)
		}
	}
	if len(seenParts) > 0 || len(unseen) > 0 {
		st := "green"
		detail := strings.Join(seenParts, " · ")
		if len(unseen) > 0 {
			if detail != "" {
				detail += " (restart needed: " + strings.Join(unseen, ", ") + ")"
			} else {
				detail = "configured, waiting for first hook: " + strings.Join(unseen, ", ")
			}
			st = "amber"
			snap.Doctor.NextSteps = append(snap.Doctor.NextSteps, "Restart "+strings.Join(unseen, ", ")+" once so pre-tool hooks start firing.")
		}
		appendMergedDoctorCheck(&snap.Doctor, DoctorCheckItem{Name: "agents", Status: st, Detail: detail})
	}
	if snap.Hygiene.Available {
		h := snap.Hygiene
		st := "green"
		detail := fmt.Sprintf("%d space(s) · Public=%d · Working Memory=%d · Locked Vault=%d · drifted=%d",
			h.SpacesCount, h.PublicNotes, h.WorkingMemoryNotes, h.LockedVaultNotes, h.DriftedNotes)
		if h.DriftedNotes > 0 {
			st = "amber"
			snap.Doctor.NextSteps = append(snap.Doctor.NextSteps, fmt.Sprintf("Review or forget %d code-drifted note(s) in 2 Memory.", h.DriftedNotes))
		}
		if len(h.ConflictBranches) > 0 {
			st = "amber"
			detail += " · conflicts=" + strings.Join(h.ConflictBranches, ", ")
		}
		appendMergedDoctorCheck(&snap.Doctor, DoctorCheckItem{Name: "memory_hygiene", Status: st, Detail: detail})
	}
}

func appendMergedDoctorCheck(doc *DoctorSnapshot, item DoctorCheckItem) {
	for i := range doc.Checks {
		if strings.EqualFold(doc.Checks[i].Name, item.Name) {
			doc.Checks[i] = item
			return
		}
	}
	doc.Checks = append(doc.Checks, item)
	if item.Status == "amber" && (doc.Verdict == "" || doc.Verdict == "green") {
		doc.Verdict = "amber"
	}
	if item.Status == "red" {
		doc.Verdict = "red"
	}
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
