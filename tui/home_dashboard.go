package tui

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

const (
	dismissedFileName = "tui-dismissed.json"
	maxLiveStreamRows = 24
)

// nowRow represents one selectable row in 1 Now's Unified Live Stream
// (either a pinned Needs-You action or a chronological cross-agent stream event).
type nowRow struct {
	NeedsYou  bool
	Kind      string // approval | undo | drifted | agent_restart | agent_setup | health | blocked | secret | recall | saved | verdict | event
	Badge     string
	Tone      string // bad | warn | ok | info | vault
	Title     string
	Detail    string
	Space     string
	NoteSeq   int64
	AgentID   string
	Token     string
	RawQuery  string
	AlertKey  string
	AlertFP   string
	Timestamp int64 // UnixMilli for chronological sorting of stream items
}

func (m Model) computeNeedsYouRows() []nowRow {
	var out []nowRow
	for _, e := range m.snap.Escalations {
		sp := firstNonEmpty(SanitizeText(e.Space), m.currentSpace())
		out = append(out, nowRow{
			NeedsYou: true,
			Kind:     "approval",
			Badge:    "APPROVAL",
			Tone:     "warn",
			Title:    firstNonEmpty(SanitizeText(e.Summary), SanitizeText(e.Action), "Agent action waiting for approval"),
			Detail:   "Space " + sp + " · press a to Allow once · press x to Deny",
			Space:    sp,
		})
	}
	for _, u := range m.snap.UndoQueue {
		sp := firstNonEmpty(SanitizeText(u.Space), m.currentSpace())
		out = append(out, nowRow{
			NeedsYou: true,
			Kind:     "undo",
			Badge:    "UNDO " + formatCountdown(u.RemainingSec),
			Tone:     "warn",
			Title:    truncateEllipsis(SanitizeText(u.Preview), 72),
			Detail:   "Space " + sp + " · press u (or Esc Esc) to cancel before timestamping",
			Space:    sp,
			NoteSeq:  u.Seq,
		})
	}
	if m.snap.Hygiene.DriftedNotes > 0 {
		fp := fmt.Sprintf("drifted:%d", m.snap.Hygiene.DriftedNotes)
		if m.dismissed["drifted"] != fp {
			out = append(out, nowRow{
				NeedsYou: true,
				Kind:     "drifted",
				Badge:    "DRIFTED",
				Tone:     "warn",
				Title:    fmt.Sprintf("%s went stale after code changed", plural(m.snap.Hygiene.DriftedNotes, "note")),
				Detail:   "Press Enter to inspect or forget drifted notes in 2 Memory (press x to dismiss)",
				Space:    m.currentSpace(),
				AlertKey: "drifted",
				AlertFP:  fp,
			})
		}
	}
	var waitingIDs, waitingLabels []string
	for _, a := range m.snap.Agents {
		if a.NeedsRestart() {
			waitingIDs = append(waitingIDs, a.ID)
			waitingLabels = append(waitingLabels, firstNonEmpty(SanitizeText(a.Label), SanitizeText(a.ID)))
		}
	}
	if len(waitingIDs) > 0 {
		fp := strings.Join(waitingIDs, ",")
		if m.dismissed["agents_ready"] != fp {
			title := waitingLabels[0] + " armed & ready — awaiting first session"
			if len(waitingLabels) > 1 {
				title = fmt.Sprintf("%d agents armed & ready — awaiting first session", len(waitingLabels))
			}
			out = append(out, nowRow{
				NeedsYou: true,
				Kind:     "agent_ready",
				Badge:    "READY",
				Tone:     "info",
				Title:    title,
				Detail:   strings.Join(waitingLabels, ", ") + " · Enter Doctor · x hide",
				AlertKey: "agents_ready",
				AlertFP:  fp,
			})
		}
	}
	if (m.snap.BrainEngine.Online || m.snap.RulesEngine.Online) && len(m.snap.ArmedRules) == 0 {
		out = append(out, nowRow{
			NeedsYou: true,
			Kind:     "agent_setup",
			Badge:    "CONNECT",
			Tone:     "info",
			Title:    "Connect & protect your AI agents (Claude Code, Cursor, Codex, Gemini, Hermes)",
			Detail:   "Press Enter to wire detected agents into shared Working Memory + baseline Rules",
		})
	}
	if m.snap.Doctor.Available {
		for _, c := range m.snap.Doctor.Checks {
			if !strings.EqualFold(c.Status, "red") {
				continue
			}
			key := "health:" + c.Name
			if m.dismissed[key] == c.Detail {
				continue
			}
			out = append(out, nowRow{
				NeedsYou: true,
				Kind:     "health",
				Badge:    "HEALTH",
				Tone:     "bad",
				Title:    SanitizeText(c.Name) + " needs attention",
				Detail:   SanitizeText(c.Detail) + " (press d for Doctor)",
				AlertKey: key,
				AlertFP:  c.Detail,
			})
		}
	}
	return out
}

func (m Model) computeLiveStreamRows() []nowRow {
	var stream []nowRow
	nowMS := time.Now().UnixMilli()

	for _, ev := range m.events {
		if ev.Kind == "sse_quiet" {
			continue
		}
		stream = append(stream, nowRow{
			Kind:      "event",
			Badge:     strings.ToUpper(firstNonEmpty(ev.Topic, "LIVE")),
			Tone:      "info",
			Title:     SanitizeText(ev.Summary),
			Detail:    "Live event at " + ev.At.Format("15:04:05"),
			Space:     m.currentSpace(),
			Timestamp: ev.At.UnixMilli(),
		})
	}

	for _, r := range m.snap.Receipts {
		v := strings.ToUpper(strings.TrimSpace(r.Verdict))
		switch v {
		case "DENIED", "BLOCKED":
			detail := firstNonEmpty(r.FixHint, "Blocked outside the AI before execution.")
			if m.showRawMangle && r.RawQuery != "" {
				detail = SanitizeText(r.RawQuery) + " · " + detail
			}
			stream = append(stream, nowRow{
				Kind:      "blocked",
				Badge:     "BLOCKED",
				Tone:      "bad",
				Title:     firstNonEmpty(r.Summary, "Blocked risky action"),
				Detail:    detail,
				Space:     r.Space,
				Token:     r.Token,
				RawQuery:  r.RawQuery,
				Timestamp: r.TimestampMS,
			})
		case "UNPROVABLE":
			stream = append(stream, nowRow{
				Kind:      "blocked",
				Badge:     "STOPPED",
				Tone:      "warn",
				Title:     firstNonEmpty(r.Summary, "Stopped — missing required fact"),
				Detail:    firstNonEmpty(r.FixHint, "Switch Strict -> Guardrail (Shift+Tab) or assert missing fact."),
				Space:     r.Space,
				Token:     r.Token,
				RawQuery:  r.RawQuery,
				Timestamp: r.TimestampMS,
			})
		case "PROVEN":
			stream = append(stream, nowRow{
				Kind:      "verdict",
				Badge:     "PROVEN",
				Tone:      "ok",
				Title:     firstNonEmpty(r.Summary, "Verified rule check"),
				Detail:    "Space " + firstNonEmpty(SanitizeText(r.Space), "safety") + " · press Enter to view rules",
				Space:     r.Space,
				Token:     r.Token,
				RawQuery:  r.RawQuery,
				Timestamp: r.TimestampMS,
			})
		}
	}

	for _, gd := range m.snap.GateDecisions {
		isBlock := !strings.EqualFold(gd.Decision, "ALLOWED")
		badge, tone, fix := "ALLOWED", "ok", "Passed pre-tool guardrail."
		if isBlock {
			badge, tone = "BLOCKED", "bad"
			fix = "10s escape hatch: run in your own terminal if safe, press t in 3 Rules to test, or run `nektar rules --triggers`."
		}
		agent := firstNonEmpty(SanitizeText(gd.Agent), "Agent")
		why := firstNonEmpty(SanitizeText(gd.Why), SanitizeText(gd.Category), "Pre-tool rule check")
		stream = append(stream, nowRow{
			Kind:      "blocked",
			Badge:     badge,
			Tone:      tone,
			Title:     agent + " — " + why,
			Detail:    fix,
			Space:     firstNonEmpty(SanitizeText(gd.RuleSpace), "safety"),
			Token:     gd.Receipt,
			Timestamp: gd.AtUnix * 1000,
		})
	}

	for _, va := range m.snap.VaultAudit {
		if va.Event != "door_sealed" {
			continue
		}
		sp := firstNonEmpty(SanitizeText(va.Space), "brain")
		tgt := firstNonEmpty(SanitizeText(va.Target), "inline API key")
		stream = append(stream, nowRow{
			Kind:      "secret",
			Badge:     "SECRET",
			Tone:      "vault",
			Title:     "Secret Door caught " + tgt + " in " + sp,
			Detail:    "Swapped into an encrypted placeholder before reaching Working Memory or exports.",
			Space:     sp,
			Timestamp: va.TimeUnix * 1000,
		})
	}

	for _, a := range m.snap.AccessLog {
		op := strings.ToLower(strings.TrimSpace(a.Op))
		client := firstNonEmpty(SanitizeText(a.Client), "agent")
		rawSp := SanitizeText(a.Space)
		if isInternalProofSpace(rawSp) && !isInternalProofSpace(m.currentSpace()) {
			continue
		}
		sp := firstNonEmpty(rawSp, m.currentSpace())
		spLabel := sp
		if spLabel == "*" {
			spLabel = "all Spaces"
		}
		switch op {
		case "recall", "read", "prefetch", "reuse":
			stream = append(stream, nowRow{
				Kind:      "recall",
				Badge:     "RECALL",
				Tone:      "info",
				Title:     fmt.Sprintf("%s recalled verified memory from %s", client, spLabel),
				Detail:    fmt.Sprintf("Cross-agent pickup (%s #%d) · press Enter to open in 2 Memory", spLabel, a.Seq),
				Space:     sp,
				NoteSeq:   a.Seq,
				Token:     a.Receipt,
				Timestamp: a.TimeUnix * 1000,
			})
		case "remember", "write", "save":
			stream = append(stream, nowRow{
				Kind:      "saved",
				Badge:     "SAVED",
				Tone:      "ok",
				Title:     fmt.Sprintf("%s saved note #%d into %s", client, a.Seq, spLabel),
				Detail:    "Encrypted locally · press Enter to read or Backspace to forget",
				Space:     sp,
				NoteSeq:   a.Seq,
				Token:     a.Receipt,
				Timestamp: a.TimeUnix * 1000,
			})
		}
	}

	for i, ses := range m.snap.Sessions {
		summary := firstNonEmpty(SanitizeText(ses.OutcomeSummary), SanitizeText(ses.PromptGoal))
		if summary == "" || isLikelyUUID(summary) {
			continue
		}
		client := firstNonEmpty(SanitizeText(ses.Client), "Agent")
		sp := firstNonEmpty(SanitizeText(ses.Space), m.currentSpace())
		stream = append(stream, nowRow{
			Kind:      "saved",
			Badge:     "WORK",
			Tone:      "ok",
			Title:     client + ": " + summary,
			Detail:    fmt.Sprintf("Space %s · %d file(s) touched · press p to preview Proof Card", sp, len(ses.FilesModified)),
			Space:     sp,
			Timestamp: nowMS - int64(i+1)*1000,
		})
	}

	for _, cm := range m.snap.Commits {
		msg := SanitizeText(cm.Message)
		if msg == "" {
			continue
		}
		ts := cm.Timestamp * 1000
		if ts <= 0 {
			ts = 1
		}
		stream = append(stream, nowRow{
			Kind:      "saved",
			Badge:     "SAVED",
			Tone:      "ok",
			Title:     firstNonEmpty(SanitizeText(cm.Space), "brain") + ": " + msg,
			Detail:    fmt.Sprintf("Revision #%d · press Enter to open in 2 Memory", cm.Seq),
			Space:     cm.Space,
			NoteSeq:   cm.Seq,
			Timestamp: ts,
		})
	}

	slices.SortStableFunc(stream, func(a, b nowRow) int {
		if a.Timestamp != b.Timestamp {
			if a.Timestamp > b.Timestamp {
				return -1
			}
			return 1
		}
		return 0
	})
	stream = collapseConsecutiveStreamRows(stream)
	if len(stream) > maxLiveStreamRows {
		stream = stream[:maxLiveStreamRows]
	}
	return stream
}

func collapseConsecutiveStreamRows(rows []nowRow) []nowRow {
	if len(rows) <= 1 {
		return rows
	}
	var out []nowRow
	count := 1
	for i := 0; i < len(rows); i++ {
		if i+1 < len(rows) && rows[i+1].Badge == rows[i].Badge && rows[i+1].Title == rows[i].Title {
			count++
			continue
		}
		item := rows[i]
		if count > 1 {
			item.Badge = fmt.Sprintf("%s ×%d", item.Badge, count)
			count = 1
		}
		out = append(out, item)
	}
	return out
}

func (m Model) nowRows() []nowRow {
	rows := m.computeNeedsYouRows()
	rows = append(rows, m.computeLiveStreamRows()...)
	return rows
}

func (m Model) selectedNowRow() (nowRow, bool) {
	rows := m.nowRows()
	if len(rows) == 0 {
		return nowRow{}, false
	}
	return rows[clampInt(m.cursors[TabNow], 0, len(rows)-1)], true
}

func (m Model) handleNowKey(keyStr string) (tea.Model, tea.Cmd, bool) {
	switch keyStr {
	case "up", "k", "down", "j":
		delta := 1
		if keyStr == "up" || keyStr == "k" {
			delta = -1
		}
		if n := len(m.nowRows()); n > 0 {
			m.cursors[TabNow] = clampInt(m.cursors[TabNow]+delta, 0, n-1)
		}
		return m, nil, true
	case "x", "backspace":
		row, ok := m.selectedNowRow()
		if !ok {
			return m, nil, false
		}
		if row.Kind == "approval" && keyStr == "x" {
			next, cmd := m.triggerEscalationDecision(false)
			return next, cmd, true
		}
		if row.Kind == "undo" {
			next, cmd := m.triggerUndo()
			return next, cmd, true
		}
		if row.NoteSeq > 0 && row.Space != "" {
			m.confirmForget = &forgetTarget{
				Space: row.Space,
				Seq:   row.NoteSeq,
				Label: fmt.Sprintf("%s #%d", row.Space, row.NoteSeq),
			}
			return m, nil, true
		}
		if row.AlertKey != "" {
			m.dismissNowAlert(row.AlertKey, row.AlertFP)
			return m, nil, true
		}
		return m, nil, false
	case "enter":
		row, ok := m.selectedNowRow()
		if !ok {
			return m, nil, true
		}
		next, cmd := m.openNowRow(row)
		return next, cmd, true
	}
	return m, nil, false
}

func (m Model) openNowRow(row nowRow) (tea.Model, tea.Cmd) {
	switch row.Kind {
	case "agent_setup":
		return m.triggerConnectAgent(row.AgentID)
	case "agent_ready", "health":
		return m.triggerDoctor()
	case "undo":
		return m.triggerUndo()
	case "blocked", "verdict", "approval":
		if row.Space != "" && row.Space != "safety" && row.Space != "governance" {
			m.selectSpace(row.Space)
		}
		m.switchTab(TabRules)
		return m, nil
	default:
		if row.Space != "" {
			m.selectSpace(row.Space)
		}
		m.switchTab(TabBrain)
		m.brainHistory = false
		return m, m.maybeFetchBrain()
	}
}

func (m Model) dismissedPath() string {
	if strings.TrimSpace(m.cfg.DataDir) == "" {
		return ""
	}
	return filepath.Join(m.cfg.DataDir, dismissedFileName)
}

func loadDismissed(path string) map[string]string {
	out := make(map[string]string)
	if path == "" {
		return out
	}
	if raw, err := os.ReadFile(path); err == nil { //nolint:gosec // local cockpit state file
		_ = json.Unmarshal(raw, &out)
	}
	return out
}

func (m *Model) dismissNowAlert(key, fp string) {
	if m.dismissed == nil {
		m.dismissed = make(map[string]string)
	}
	m.dismissed[key] = fp
	if p := m.dismissedPath(); p != "" {
		if raw, err := json.Marshal(m.dismissed); err == nil {
			_ = os.WriteFile(p, raw, 0o600)
		}
	}
	m.setToast("Dismissed until it changes again", false)
	if n := len(m.nowRows()); n > 0 {
		m.cursors[TabNow] = clampInt(m.cursors[TabNow], 0, n-1)
	}
}
