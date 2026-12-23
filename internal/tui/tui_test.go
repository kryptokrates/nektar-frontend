package tui

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

type mockDataSource struct {
	snap              Snapshot
	recallNotes       []RecallNote
	rememberedText    string
	undoCalled        string
	syncCalled        bool
	doctorCalled      bool
	backupCalled      bool
	killCalled        *bool
	verifiedToken     string
	appliedPack       string
	setModeCalled     RuleMode
	setModeArg        string
	escalationID      string
	escalationApprove *bool
	proofOpened       bool
	handoffCopied     bool
	startedEngines    bool
}

func (m *mockDataSource) FetchSnapshot(_ context.Context) (Snapshot, error) {
	return m.snap, nil
}

func (m *mockDataSource) Recall(_ context.Context, _, _ string, _ int) ([]RecallNote, error) {
	return m.recallNotes, nil
}

func (m *mockDataSource) Remember(_ context.Context, _, text string) (string, error) {
	m.rememberedText = text
	return "Saved to personal (#1): " + text, nil
}

func (m *mockDataSource) Undo(_ context.Context, captureID string) (string, error) {
	m.undoCalled = captureID
	return "Undid " + captureID, nil
}

func (m *mockDataSource) SyncNow(_ context.Context) (string, error) {
	m.syncCalled = true
	return "Device sync completed", nil
}

func (m *mockDataSource) RunDoctor(_ context.Context) (DoctorSnapshot, error) {
	m.doctorCalled = true
	return m.snap.Doctor, nil
}

func (m *mockDataSource) DecideEscalation(_ context.Context, id string, approve bool) (string, error) {
	m.escalationID = id
	m.escalationApprove = &approve
	return "Decided " + id, nil
}

func (m *mockDataSource) VerifyToken(_ context.Context, token string) (string, error) {
	m.verifiedToken = token
	return "Receipt verified offline: PROVEN", nil
}

func (m *mockDataSource) ApplyPack(_ context.Context, packID string) (string, error) {
	m.appliedPack = packID
	return "Armed " + packID, nil
}

func (m *mockDataSource) BackupNow(_ context.Context) (string, error) {
	m.backupCalled = true
	return "Encrypted backup completed", nil
}

func (m *mockDataSource) SetKillSwitch(_ context.Context, enabled bool) (string, error) {
	m.killCalled = &enabled
	return "Kill switch updated", nil
}

func (m *mockDataSource) SetMode(_ context.Context, mode RuleMode, arg string) (string, error) {
	m.setModeCalled = mode
	m.setModeArg = arg
	return "Mode: " + string(mode), nil
}

func (m *mockDataSource) OpenProofCard(_ context.Context) (string, error) {
	m.proofOpened = true
	return "Opened Proof Card", nil
}

func (m *mockDataSource) CopyHandoff(_ context.Context) (string, error) {
	m.handoffCopied = true
	return "Copied handoff packet", nil
}

func (m *mockDataSource) StartEngines(_ context.Context) (string, error) {
	m.startedEngines = true
	return "Started Brain & Rules engines", nil
}

func (m *mockDataSource) SubscribeEvents(_ context.Context) (<-chan ActivityEvent, error) {
	ch := make(chan ActivityEvent)
	close(ch)
	return ch, nil
}

func sampleSnapshot() Snapshot {
	hooksOn := true
	now := time.Now()
	return Snapshot{
		FetchedAt:  now,
		Network:    "main",
		ActiveMode: ModeGuardrail,
		RulesEngine: RulesEngineInfo{
			Online:   true,
			URL:      "http://127.0.0.1:18420",
			PID:      4242,
			Version:  "1.3.0-rc.2",
			Network:  "main",
			LawBooks: []string{"governance", "finance"},
		},
		BrainEngine: BrainEngineInfo{
			Online:       true,
			URL:          "http://127.0.0.1:18422",
			Version:      "0.2.0",
			Network:      "main",
			SessionCount: 3,
		},
		Impact: ImpactStats{
			TotalSessions:       3,
			VerifiedTotal:       12,
			VerifiedToday:       2,
			DiscardedToday:      1,
			TotalReuses:         5,
			EstimatedSavedSteps: 40,
			LatestTitle:         "Fixed flaky OAuth token refresh",
		},
		Hygiene: HygieneStats{
			Available:          true,
			SpacesCount:        2,
			PublicNotes:        4,
			WorkingMemoryNotes: 9,
			LockedVaultNotes:   2,
			SettledAnchors:     6,
		},
		UndoQueue: []UndoItem{
			{ID: "cap-1", Space: "dev", Preview: "Auth refresh note", RemainingSec: 120},
		},
		Spaces: []SpaceItem{
			{Name: "dev", Branch: "main", State: "active", CommitCount: 4, FileCount: 3, FragmentCount: 11, SettledAnchors: 4, UpdatedAt: now.Unix(), LatestMessage: "Anchor auth fix"},
		},
		Sessions: []SessionItem{
			{
				SessionID:        "ses-1",
				Client:           "claude",
				Space:            "dev",
				PromptGoal:       "Fix flaky OAuth refresh",
				OutcomeSummary:   "Added mutex around token rotation",
				FilesModified:    []string{"auth/refresh.go"},
				VerificationRuns: []string{"go test ./auth/..."},
				ToolCount:        6,
			},
		},
		RulesSpace: "governance",
		Rules: []RuleItem{
			{
				Badge:         "[BLOCK]",
				Scope:         "Base Safety (Public)",
				PlainSentence: "Running shell commands matching \"git push --force\"",
				RawClause:     `forbid_tool(Actor, "shell", Target) :- :string:contains(Target, "git push --force").`,
			},
		},
		Triggers: []TriggerStat{
			{Category: "lawbook_denied", Allowed: 14, Blocked: 3},
		},
		Packs: []PackItem{
			{ID: "soul_baseline", Label: "Soul & Safety Baseline", Hint: "nektar protect"},
		},
		Escalations: []EscalationItem{
			{ID: "esc-1", Space: "finance", Action: "unlock_door", Summary: "Unlock stripe key"},
		},
		Receipts: []ReceiptItem{
			{
				Kind:          "verdict",
				ID:            "rcpt-1",
				Space:         "governance",
				Seq:           1,
				Verdict:       "DENIED",
				Summary:       `forbid_tool("agent", "shell", "git push --force")`,
				Token:         "nektarr1.SAMPLE_LITERAL_TEST_TOKEN",
				PostStateRoot: "abcdef0123456789abcdef0123456789",
				TimestampMS:   now.UnixMilli(),
			},
		},
		Traces: []TraceItem{
			{
				ID:            "tr-1",
				Space:         "dev",
				SessionSeq:    1,
				Client:        "claude",
				EventKind:     "post_tool",
				ToolName:      "Edit",
				Summary:       "Updated auth/refresh.go",
				PrevTraceHash: "0000000000000000",
				InputDigest:   "1111222233334444",
				OutputDigest:  "5555666677778888",
				TimestampMS:   now.UnixMilli(),
			},
		},
		Commits: []CommitItem{
			{Space: "dev", Branch: "main", Seq: 1, CommitHash: "a1b2c3d4e5", TreeHash: "f1e2d3c4", Message: "Verified auth fix", ModelID: "claude"},
		},
		AccessLog: []AccessLogItem{
			{ID: 1, TimeUnix: now.Unix(), Client: "claude", Op: "read", Space: "dev", Seq: 1, Tool: "recall"},
		},
		Agents: []AgentItem{
			{ID: "claude", Label: "Claude Code", Docked: true, Health: "ok", HooksEnabled: &hooksOn, LastSeenAt: now.Add(-2 * time.Minute).UnixMilli(), Calls: 8, RulesArmed: true},
		},
		ArmedRules: []string{"Claude Code"},
		Doctor: DoctorSnapshot{
			Available: true,
			Verdict:   "green",
			Checks: []DoctorCheckItem{
				{Name: "daemon", Status: "green", Detail: "Rules engine healthy on 127.0.0.1:18420"},
			},
		},
		Sync:    SyncSnapshot{Available: true, Paired: true, Running: true, Transport: "auto", Devices: 2, LastSync: "1m ago"},
		Backup:  BackupSnapshot{Available: true, Configured: true, Count: 3, LastAt: "2h ago"},
		Hubs:    []HubItem{{URL: "https://overlay.nektar.run", Name: "nektar-hub-1", Connected: true, Reachable: true, LatencyMs: 18}},
		Metrics: MetricsSnapshot{Available: true, UptimeSeconds: 3600, Goroutines: 28, HeapAllocBytes: 18 * 1024 * 1024, DiskFreeBytes: 40 * 1024 * 1024 * 1024, DiskFreeRatio: 0.42, SPVTipHeight: 900123},
	}
}

func typeString(m Model, s string) Model {
	for _, r := range s {
		next, _ := m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		m = next.(Model)
	}
	return m
}

func TestSevenSingleWordBorderlessViewsAndNativeCopyMode(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	wantLabels := []string{"Pulse", "Brain", "Rules", "Receipts", "History", "Agents", "Settings"}
	if len(dashboardTabs) != len(wantLabels) {
		t.Fatalf("expected %d one-word views, got %d", len(wantLabels), len(dashboardTabs))
	}
	for i, tab := range dashboardTabs {
		if strings.Contains(tab.Label, " ") || tab.Label != wantLabels[i] {
			t.Errorf("tab[%d] = %q, want single-word %q", i, tab.Label, wantLabels[i])
		}
	}

	ds := &mockDataSource{snap: sampleSnapshot()}
	m := NewModel(context.Background(), Config{Version: "1.3.0-rc.2", Network: "main", SkipIntro: true}, ds)
	next, _ := m.Update(snapshotMsg{snap: ds.snap})
	m = next.(Model)

	v := m.View()
	if !v.AltScreen {
		t.Fatal("expected AltScreen enabled by default")
	}
	if v.MouseMode != tea.MouseModeNone {
		t.Fatalf("expected MouseModeNone to preserve native terminal text selection/copy, got %v", v.MouseMode)
	}

	// Walk all 7 views using Alt+1..7 and verify borderless hairline design & clean terminology.
	for i := 1; i <= 7; i++ {
		updated, _ := m.Update(tea.KeyPressMsg{Code: rune('0' + i), Mod: tea.ModAlt})
		m = updated.(Model)
		if int(m.activeTab) != i-1 {
			t.Fatalf("Alt+%d selected tab %d, want %d", i, m.activeTab, i-1)
		}
		view := m.View().Content
		plain := SanitizeText(view)
		if !strings.Contains(plain, wantLabels[i-1]) {
			t.Errorf("view %q missing label in plain output", wantLabels[i-1])
		}
		for _, boxChar := range []string{"╭", "╮", "╰", "╯"} {
			if strings.Contains(view, boxChar) {
				t.Errorf("view %q must be borderless (found rounded box glyph %q)", wantLabels[i-1], boxChar)
			}
		}
		for _, retired := range []string{"Shared Brain", "Immune System", "Only Me", "Shareable"} {
			if strings.Contains(plain, retired) {
				t.Errorf("view %q rendered retired term %q", wantLabels[i-1], retired)
			}
		}
	}

	// Ctrl+O expands detail inspector; Ctrl+V cycles History subviews.
	updated, _ := m.Update(tea.KeyPressMsg{Code: '5', Mod: tea.ModAlt})
	m = updated.(Model)
	for sub := 0; sub < 3; sub++ {
		if m.historySubView != sub {
			t.Fatalf("expected historySubView=%d, got %d", sub, m.historySubView)
		}
		updated, _ = m.Update(tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})
		m = updated.(Model)
		_ = m.View().Content
		updated, _ = m.Update(tea.KeyPressMsg{Code: 'v', Mod: tea.ModCtrl})
		m = updated.(Model)
	}
}

func TestPromptFirstSearchRememberAutoVerifyAndSlashPalette(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	ds := &mockDataSource{
		snap: sampleSnapshot(),
		recallNotes: []RecallNote{
			{Space: "dev", Seq: 1, Level: 25, Text: "Token refresh mutex fix"},
		},
	}
	m := NewModel(context.Background(), Config{Version: "1.3.0-rc.2", SkipIntro: true}, ds)
	next, _ := m.Update(snapshotMsg{snap: ds.snap})
	m = next.(Model)

	// 1. Typing plain text directly into always-live prompt searches Brain.
	m = typeString(m, "oauth mutex")
	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if cmd == nil {
		t.Fatal("expected Recall command on plain-text Enter")
	}
	next, _ = m.Update(cmd())
	m = next.(Model)
	if m.activeTab != TabBrain || len(m.searchResults) != 1 {
		t.Fatalf("expected Brain search results, tab=%d results=%d", m.activeTab, len(m.searchResults))
	}

	// 2. Typing `remember: ...` saves note directly to Brain.
	m = typeString(m, "remember: rotate signing key quarterly")
	next, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if cmd == nil {
		t.Fatal("expected Remember command")
	}
	_ = cmd()
	if ds.rememberedText != "rotate signing key quarterly" {
		t.Fatalf("unexpected remembered text: %q", ds.rememberedText)
	}

	// 3. Pasting a literal nektarr1.* token auto-verifies offline.
	m = typeString(m, "nektarr1.SAMPLE_LITERAL_TEST_TOKEN")
	next, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if cmd == nil {
		t.Fatal("expected auto-verify command")
	}
	_ = cmd()
	if ds.verifiedToken != "nektarr1.SAMPLE_LITERAL_TEST_TOKEN" || m.activeTab != TabReceipts {
		t.Fatalf("expected Receipts auto-verify, tok=%q tab=%d", ds.verifiedToken, m.activeTab)
	}

	// 4. Fuzzy `/` palette matches `/syn` -> `/sync`, Tab completes, Enter executes.
	m = typeString(m, "/syn")
	if !m.paletteOpen() {
		t.Fatal("expected `/` palette open")
	}
	if matches := m.activeSlashMatches(); len(matches) == 0 || matches[0].Name != "sync" {
		t.Fatalf("expected /syn to rank sync first, got %+v", matches)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	m = next.(Model)
	if m.prompt != "/sync" {
		t.Fatalf("expected Tab autocomplete to /sync, got %q", m.prompt)
	}
	next, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if cmd == nil {
		t.Fatal("expected /sync command")
	}
	_ = cmd()
	if !ds.syncCalled {
		t.Fatal("expected SyncNow called")
	}

	// 5. `/tui` toggles AltScreen <-> Inline scrollback.
	m = typeString(m, "/tui")
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if m.View().AltScreen {
		t.Fatal("expected /tui to switch to Inline mode (AltScreen=false)")
	}

	// 6. Ctrl+C clears non-empty prompt instead of quitting abruptly.
	m = typeString(m, "draft")
	next, cmd = m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	m = next.(Model)
	if m.prompt != "" || cmd != nil {
		t.Fatalf("expected Ctrl+C on non-empty prompt to clear prompt without quitting, prompt=%q cmd=%v", m.prompt, cmd)
	}
}

func TestClaudeCodeSuperpowersShiftTabDoubleEscInlineApprovalAndSafeKill(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	ds := &mockDataSource{snap: sampleSnapshot()}
	m := NewModel(context.Background(), Config{Version: "1.3.0-rc.2", SkipIntro: true}, ds)
	next, _ := m.Update(snapshotMsg{snap: ds.snap})
	m = next.(Model)

	// 1. Shift+Tab cycles Guardrail -> Strict -> Freeze -> Offline -> Guardrail.
	wantModes := []RuleMode{ModeStrict, ModeFreeze, ModeOffline, ModeGuardrail}
	for _, want := range wantModes {
		next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
		m = next.(Model)
		if m.activeMode() != want || cmd == nil {
			t.Fatalf("expected Shift+Tab mode %s, got %s (cmd=%v)", want, m.activeMode(), cmd)
		}
		_ = cmd()
		if ds.setModeCalled != want {
			t.Fatalf("expected SetMode(%s), got %s", want, ds.setModeCalled)
		}
	}

	// 2. Esc Esc triggers instant Undo inside double-Esc window.
	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m = next.(Model)
	if cmd != nil || !m.escArmed {
		t.Fatal("expected first Esc to arm double-Esc undo without firing immediately")
	}
	next, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m = next.(Model)
	if cmd == nil {
		t.Fatal("expected second Esc to trigger Undo")
	}
	_ = cmd()
	if ds.undoCalled != "cap-1" {
		t.Fatalf("expected Undo called for cap-1, got %q", ds.undoCalled)
	}

	// 3. Inline `1` approves pending escalation when prompt is empty.
	next, cmd = m.Update(tea.KeyPressMsg{Code: '1', Text: "1"})
	m = next.(Model)
	if cmd == nil {
		t.Fatal("expected inline 1 to approve escalation")
	}
	_ = cmd()
	if ds.escalationID != "esc-1" || ds.escalationApprove == nil || !*ds.escalationApprove {
		t.Fatalf("expected esc-1 approved, got id=%q approve=%v", ds.escalationID, ds.escalationApprove)
	}

	// 4. `/kill` requires explicit confirmation (never toggles on single keypress).
	m = typeString(m, "/kill")
	next, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if !m.confirmKill || cmd != nil || ds.killCalled != nil {
		t.Fatal("expected /kill to open inline confirmation instead of toggling immediately")
	}
	next, cmd = m.Update(tea.KeyPressMsg{Code: '1', Text: "1"})
	m = next.(Model)
	if cmd == nil {
		t.Fatal("expected confirming 1 to invoke SetKillSwitch")
	}
	_ = cmd()
	if ds.killCalled == nil || !*ds.killCalled {
		t.Fatal("expected kill switch engaged after confirmation")
	}

	// 5. Ctrl+Y selected payload on Receipts returns untruncated literal token.
	next, _ = m.Update(tea.KeyPressMsg{Code: '4', Mod: tea.ModAlt})
	m = next.(Model)
	lbl, payload := m.selectedCopyPayload()
	if lbl != "receipt" || payload != "nektarr1.SAMPLE_LITERAL_TEST_TOKEN" {
		t.Fatalf("unexpected selectedCopyPayload: label=%q payload=%q", lbl, payload)
	}

	// 6. FormatStatusLine outputs compact single line for Claude Code /statusline.
	line := FormatStatusLine(ds.snap)
	for _, want := range []string{"nektar", "Guardrail", "Brain 15", "Rules ARMED", "Undo 2m 00s"} {
		if !strings.Contains(line, want) {
			t.Errorf("FormatStatusLine missing %q: %s", want, line)
		}
	}
}

func TestIntroAnimationProgressionAndInstantSkip(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	m := NewModel(context.Background(), Config{Version: "1.3.0-rc.2", SkipIntro: false}, nil)
	if !m.inIntro {
		t.Fatal("expected intro active when SkipIntro=false")
	}
	for f := 0; f < 8; f++ {
		next, _ := m.Update(introTickMsg(time.Now()))
		m = next.(Model)
	}
	if !strings.Contains(m.View().Content, "One Brain for all your AI agents") {
		t.Fatalf("intro view missing tagline")
	}
	next, _ := m.Update(tea.KeyPressMsg{Code: ' ', Text: " "})
	m = next.(Model)
	if m.inIntro {
		t.Fatal("expected keypress to skip intro immediately")
	}
}

func TestAdversarialTerminalEscapeSanitization(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	poisonCSI := "\x1b[31mFAKE_RED\x1b[0m"
	poisonOSC := "\x1b]8;;https://evil.example\x07click\x1b]8;;\x07"
	poisonBidi := "safe\u202eevil"

	got := SanitizeText(poisonCSI + " " + poisonOSC + " " + poisonBidi)
	if strings.ContainsRune(got, 0x1b) || strings.ContainsRune(got, 0x202e) || strings.Contains(got, "https://evil.example") {
		t.Fatalf("SanitizeText leaked poisoned sequence: %q", got)
	}
	if !strings.Contains(got, "FAKE_RED") || !strings.Contains(got, "click") {
		t.Fatalf("SanitizeText dropped benign text: %q", got)
	}

	ds := &mockDataSource{snap: sampleSnapshot()}
	m := NewModel(context.Background(), Config{Version: "1.3.0-rc.2", SkipIntro: true}, ds)
	next, _ := m.Update(recallResultMsg{
		query: "auth",
		notes: []RecallNote{
			{Space: "dev", Seq: 1, Level: 80, Class: "locked_vault", Text: poisonCSI + " secret ref " + poisonOSC},
			{Space: "dev", Seq: 2, Level: 25, Class: "working_memory", Text: "working note"},
			{Space: "dev", Seq: 3, Level: 0, Public: true, Text: "public note"},
		},
	})
	m = next.(Model)
	view := m.View().Content
	if strings.Contains(view, "\x1b[31m") || strings.Contains(view, "https://evil.example") || strings.ContainsRune(view, 0x202e) {
		t.Fatalf("rendered Brain view leaked poisoned escape sequence: %q", view)
	}
	for _, zone := range []string{"[Locked Vault]", "[Working Memory]", "[Public]"} {
		if !strings.Contains(view, zone) {
			t.Errorf("rendered Brain view missing plain-English zone %s", zone)
		}
	}
}

func TestHTTPDataSourceRefusesNonLoopbackEndpoints(t *testing.T) {
	ds := NewHTTPDataSource(Config{
		JudgeURL:  "https://evil.example.com",
		MemoryURL: "http://10.20.30.40:18422",
	})
	ctx := context.Background()
	if _, err := ds.Recall(ctx, "test", "", 5); err == nil || !strings.Contains(err.Error(), "non-loopback") {
		t.Fatalf("expected non-loopback rejection on Recall, got %v", err)
	}
	if _, err := ds.Remember(ctx, "dev", "note"); err == nil || !strings.Contains(err.Error(), "non-loopback") {
		t.Fatalf("expected non-loopback rejection on Remember, got %v", err)
	}
	if _, err := ds.SubscribeEvents(ctx); err == nil || !strings.Contains(err.Error(), "non-loopback") {
		t.Fatalf("expected non-loopback rejection on SubscribeEvents, got %v", err)
	}
}

func TestHTTPDataSourceLoopbackRoundTripRememberAndNDJSONStream(t *testing.T) {
	judgeSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/health":
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "pid": 99, "version": "1.3.0-rc.2", "network": "main"})
		case "/v1/status":
			_ = json.NewEncoder(w).Encode(map[string]any{"network": "main", "shards": []string{"governance"}, "policyHash": "abc123"})
		case "/v1/ledger/governance/transitions":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"transitions": []map[string]any{
					{"id": "tr-1", "shard": "governance", "seq": 1, "queryAtom": `allow("a")`, "verdict": "PROVEN", "postStateRoot": "deadbeef", "timestampMs": time.Now().UnixMilli()},
				},
			})
		case "/v1/verify/nektarr1.TOK":
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "verdict": "PROVEN"})
		case "/v1/ilang/packs/soul_baseline/apply":
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		}
	}))
	defer judgeSrv.Close()

	memSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/health":
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "version": "0.2.0", "network": "main", "sessionCount": 1})
		case "/v1/remember":
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "seq": 7})
		case "/events":
			w.Header().Set("Content-Type", "text/event-stream")
			fl, _ := w.(http.Flusher)
			_, _ = fmt.Fprintf(w, "event: remember\ndata: {\"space\":\"dev\",\"title\":\"saved\"}\n\n")
			if fl != nil {
				fl.Flush()
			}
			<-r.Context().Done()
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{})
		}
	}))
	defer memSrv.Close()

	ds := NewHTTPDataSource(Config{Network: "main", JudgeURL: judgeSrv.URL, MemoryURL: memSrv.URL})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	if msg, err := ds.Remember(ctx, "dev", "pinned auth fix"); err != nil || !strings.Contains(msg, "#7") {
		t.Fatalf("Remember failed: msg=%q err=%v", msg, err)
	}
	if msg, err := ds.ApplyPack(ctx, "soul_baseline"); err != nil || !strings.Contains(msg, "soul_baseline") {
		t.Fatalf("ApplyPack failed: msg=%q err=%v", msg, err)
	}
	if msg, err := ds.VerifyToken(ctx, "nektarr1.TOK"); err != nil || !strings.Contains(msg, "PROVEN") {
		t.Fatalf("VerifyToken failed: msg=%q err=%v", msg, err)
	}

	// Verify StreamEventsNDJSON pipes clean NDJSON lines until context cancels.
	sCtx, sCancel := context.WithTimeout(ctx, 250*time.Millisecond)
	defer sCancel()
	var buf bytes.Buffer
	_ = ds.StreamEventsNDJSON(sCtx, &buf)
	if !strings.Contains(buf.String(), `"topic":"remember"`) {
		t.Fatalf("expected NDJSON stream event, got: %q", buf.String())
	}
}

func TestOfflineDashboardRendersGracefully(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	m := NewModel(context.Background(), Config{Version: "1.3.0-rc.2", SkipIntro: true}, nil)
	view := m.View().Content
	if !strings.Contains(view, "/up") || !strings.Contains(view, "nektar setup") {
		t.Fatalf("expected actionable offline guidance, got:\n%s", view)
	}
	banner := RenderPulseBanner("1.3.0-rc.2", "idle")
	if !strings.Contains(banner, "nektar v1.3.0-rc.2") || !strings.Contains(banner, "Brain · Rules · Receipts") {
		t.Fatalf("unexpected pulse banner:\n%s", banner)
	}
}

func TestHTTPDataSourceDecoupledRulesExplainAndPacksFallback(t *testing.T) {
	judgeSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/health":
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "pid": 12, "version": "1.3.0", "network": "main"})
		case "/v1/lawbook/governance/contents":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"summary":     map[string]any{"policyRoot": "deadbeef1234", "rulesRoot": "cafebabe5678"},
				"policyRules": []string{`forbid_tool(A, "shell", T) :- :string:contains(T, "rm -rf").`},
			})
		case "/v1/rules/explain":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok": true,
				"explanations": []map[string]any{
					{"kind": "prohibition", "plainSentence": "Blocks rm -rf shell commands", "rawClause": `forbid_tool(A, "shell", T) :- :string:contains(T, "rm -rf").`},
				},
			})
		case "/v1/ilang/packs":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok": true,
				"packs": []map[string]any{
					{"id": "soul_baseline", "label": "Core Safety Baseline", "summary": "Blocks rm -rf & force-push"},
				},
			})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		}
	}))
	defer judgeSrv.Close()

	ds := NewHTTPDataSource(Config{Network: "main", JudgeURL: judgeSrv.URL})
	snap, err := ds.FetchSnapshot(context.Background())
	if err != nil {
		t.Fatalf("FetchSnapshot failed: %v", err)
	}
	if len(snap.Rules) != 1 || snap.Rules[0].Badge != "[BLOCK]" || !strings.Contains(snap.Rules[0].PlainSentence, "rm -rf") {
		t.Fatalf("expected explained rule via /v1/rules/explain, got %+v", snap.Rules)
	}
	if len(snap.Packs) != 1 || snap.Packs[0].ID != "soul_baseline" {
		t.Fatalf("expected live packs via /v1/ilang/packs, got %+v", snap.Packs)
	}
}
