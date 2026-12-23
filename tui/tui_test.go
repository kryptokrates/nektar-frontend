package tui

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

type mockDataSource struct {
	snap              Snapshot
	recallNotes       []RecallNote
	spaceTrees        map[string]SpaceTree
	spaceFiles        map[string]string
	vaultReveals      int
	todos             []TodoItem
	rememberedText    string
	rememberedSpace   string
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
	connectedAgent    string
	testedSpace       string
	testedInput       string
	testResult        RuleTestResult
	soldSpace         string
	soldPrice         uint64
	stoppedOffer      string
}

func (m *mockDataSource) FetchSnapshot(_ context.Context) (Snapshot, error) {
	return m.snap, nil
}

func (m *mockDataSource) Recall(_ context.Context, _, _ string, _ int) ([]RecallNote, error) {
	return m.recallNotes, nil
}

func (m *mockDataSource) ListSpaceTree(_ context.Context, space string) (SpaceTree, error) {
	return m.spaceTrees[space], nil
}

func (m *mockDataSource) ReadSpaceFile(_ context.Context, space string, f SpaceFile, reveal bool) (string, error) {
	if f.Level >= 80 {
		if !reveal {
			return "", fmt.Errorf("sealed")
		}
		m.vaultReveals++
	}
	return m.spaceFiles[space+"/"+f.Path], nil
}

func (m *mockDataSource) DiffSpace(_ context.Context, _, _, to string) ([]SpaceDiffEntry, error) {
	return []SpaceDiffEntry{
		{Status: "modified", Path: "auth/oauth.md", DiffText: "--- a/auth/oauth.md\n+++ b/auth/oauth.md\n-old retry loop\n+Mutex around token refresh (" + to + ")\n"},
		{Status: "modified", Path: "auth/oauth.md#intro", DiffText: "+section duplicate"},
	}, nil
}

func (m *mockDataSource) ListTodos(_ context.Context) ([]TodoItem, error) {
	out := []TodoItem{}
	for _, t := range m.todos {
		if !t.Done {
			out = append(out, t)
		}
	}
	return out, nil
}

func (m *mockDataSource) AddTodo(_ context.Context, space, text string) (string, error) {
	m.todos = append(m.todos, TodoItem{ID: fmt.Sprintf("t%d", len(m.todos)+1), Space: space, Text: text, Source: "you", Origin: "todos"})
	return "Added todo to " + space, nil
}

func (m *mockDataSource) CompleteTodo(_ context.Context, space, id string) (string, error) {
	for i := range m.todos {
		if m.todos[i].ID == id && m.todos[i].Space == space {
			m.todos[i].Done = true
		}
	}
	return "Done", nil
}

func (m *mockDataSource) Remember(_ context.Context, space, text string) (string, error) {
	m.rememberedText = text
	m.rememberedSpace = space
	return "Saved to " + firstNonEmpty(space, "personal") + " (#1): " + text, nil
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

func (m *mockDataSource) ConnectAgent(_ context.Context, agentID string) (string, error) {
	m.connectedAgent = agentID
	return "Connected " + agentID, nil
}

func (m *mockDataSource) TestRule(_ context.Context, space, input string) (RuleTestResult, error) {
	m.testedSpace = space
	m.testedInput = input
	if m.testResult.Verdict != "" {
		res := m.testResult
		if res.Input == "" {
			res.Input = input
		}
		if res.Space == "" {
			res.Space = space
		}
		return res, nil
	}
	return RuleTestResult{
		Input:     input,
		Space:     space,
		Verdict:   "BLOCKED",
		Reason:    "Blocked outside AI before execution",
		ElapsedMs: 4,
	}, nil
}

func (m *mockDataSource) SubscribeEvents(_ context.Context) (<-chan ActivityEvent, error) {
	ch := make(chan ActivityEvent)
	close(ch)
	return ch, nil
}

func (m *mockDataSource) SellSpace(_ context.Context, space string, priceSats uint64) (string, error) {
	m.soldSpace = space
	m.soldPrice = priceSats
	return fmt.Sprintf("Selling %s for %d sats/answer", space, priceSats), nil
}

func (m *mockDataSource) StopSellingSpace(_ context.Context, offer SellingSpaceItem) (string, error) {
	m.stoppedOffer = firstNonEmpty(offer.OfferID, offer.Space)
	return "Stopped selling " + firstNonEmpty(offer.Space, offer.OfferID), nil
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
				Category:      ruleCatTerminal,
				Title:         "Force-push Git (`git push --force`)",
				Why:           "Protects your Git history",
				Scope:         "Base Safety (Public)",
				PlainSentence: "Your AI cannot force-push and overwrite shared Git history.",
				RawClause:     `forbid_tool(Actor, "shell", Target) :- :string:contains(Target, "git push --force").`,
			},
		},
		SpaceRuleBooks: []SpaceRuleBook{
			{
				Space: "finance",
				Rules: []RuleItem{
					{
						Badge:         "[ALLOW]",
						Category:      ruleCatSpend,
						Title:         "Spend within your budget limit",
						Why:           "Only when authorized & under your cap",
						Scope:         "Project · finance",
						PlainSentence: "Authorized agents may spend up to your configured limit when not revoked.",
						RawClause:     `can_spend(A, C, Amt) :- spend_request(A, C, Amt), tx_limit(C, Max), :le(Amt, Max).`,
					},
				},
				Facts: []FactItem{
					{
						Atom:      `tx_limit("eur", 5000)`,
						PlainText: "Spending limit: 5000 EUR",
						Domain:    "treasury",
						Zone:      "Working Memory",
					},
				},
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

func TestFiveSingleWordBorderlessViewsAndNativeCopyMode(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	wantLabels := []string{"Home", "Brain", "Rules", "Receipts", "Agents"}
	allLabels := []string{"Home", "Brain", "Rules", "Receipts", "Wallet", "Agents"}
	if len(dashboardTabs) != len(allLabels) {
		t.Fatalf("expected %d one-word views, got %d", len(allLabels), len(dashboardTabs))
	}
	for i, tab := range dashboardTabs {
		if strings.Contains(tab.Label, " ") || tab.Label != allLabels[i] {
			t.Errorf("tab[%d] = %q, want single-word %q", i, tab.Label, allLabels[i])
		}
	}
	// Legacy tab names still map gracefully via ParseTabName.
	if ParseTabName("pulse") != TabHome || ParseTabName("proofs") != TabReceipts || ParseTabName("history") != TabReceipts || ParseTabName("settings") != TabAgents {
		t.Fatal("ParseTabName broke legacy tab aliases")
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
	if strings.Contains(v.Content, "❯") {
		t.Fatal("normal cockpit view must not render a permanent ❯ prompt box")
	}

	// Walk all 5 free-mode visible views using direct 1..5 keys and verify borderless hairline design & clean terminology.
	vis := m.visibleTabs()
	if len(vis) != len(wantLabels) {
		t.Fatalf("expected %d free-mode visible tabs, got %d", len(wantLabels), len(vis))
	}
	for i := 1; i <= 5; i++ {
		updated, _ := m.Update(tea.KeyPressMsg{Code: rune('0' + i), Text: string(rune('0' + i))})
		m = updated.(Model)
		if m.activeTab != vis[i-1].ID {
			t.Fatalf("key %d selected tab %d, want %d", i, m.activeTab, vis[i-1].ID)
		}
		view := m.View().Content
		plain := SanitizeText(view)
		if !strings.Contains(plain, wantLabels[i-1]) {
			t.Errorf("view %q missing label in plain output", wantLabels[i-1])
		}
		if strings.Contains(view, "❯") {
			t.Errorf("view %q must not render a permanent ❯ prompt", wantLabels[i-1])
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

	// Unified Finder ← / ↓ / → navigation walks the 2 clean Receipts sections (Verdicts -> Activity Log) — zero Proof Cards clutter.
	updated, _ := m.Update(tea.KeyPressMsg{Code: '4', Text: "4"})
	m = updated.(Model)
	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
	m = updated.(Model)
	if m.paneFocus != focusSidebar {
		t.Fatal("expected Left arrow to focus Finder sidebar")
	}
	if m.receiptsSec != 0 {
		t.Fatalf("expected receiptsSec=0 (Verdicts), got %d", m.receiptsSec)
	}
	verdictsView := SanitizeText(m.View().Content)
	if strings.Contains(verdictsView, "Proof Cards") {
		t.Fatalf("Receipts tab must not show a separate Proof Cards sidebar section:\n%s", verdictsView)
	}
	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m = updated.(Model)
	if m.receiptsSec != 1 {
		t.Fatalf("expected receiptsSec=1 (Activity Log), got %d", m.receiptsSec)
	}
	activityView := SanitizeText(m.View().Content)
	for _, want := range []string{"Activity Log", "[TOOL]", "[BRAIN]", "[SAVE]"} {
		if !strings.Contains(activityView, want) {
			t.Errorf("Unified Activity Log missing %q:\n%s", want, activityView)
		}
	}
	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	m = updated.(Model)
	if m.paneFocus != focusMain {
		t.Fatal("expected Right arrow to return focus to Main list")
	}

	// Pressing Tab inside Brain (or any Finder tab) ALWAYS advances to the next top-level tab (never traps user).
	updated, _ = m.Update(tea.KeyPressMsg{Code: '2', Text: "2"})
	m = updated.(Model)
	if m.activeTab != TabBrain {
		t.Fatalf("expected TabBrain, got %v", m.activeTab)
	}
	updated, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	m = updated.(Model)
	if m.activeTab != TabRules {
		t.Fatalf("expected Tab inside Brain to advance to TabRules, got %v", m.activeTab)
	}
}

func TestOnDemandSearchRememberAutoVerifyAndCommandPalette(t *testing.T) {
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

	// 1. Pressing `/` opens the on-demand search bar; Enter searches Brain and closes bar.
	next, _ = m.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	m = next.(Model)
	if m.inputMode != inputSearch {
		t.Fatalf("expected inputSearch on /, got %v", m.inputMode)
	}
	m = typeString(m, "oauth mutex")
	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if m.inputMode != inputNone || cmd == nil {
		t.Fatalf("expected Recall command & closed input bar, mode=%v cmd=%v", m.inputMode, cmd)
	}
	next, _ = m.Update(cmd())
	m = next.(Model)
	if m.activeTab != TabBrain || len(m.searchResults) != 1 {
		t.Fatalf("expected Brain search results, tab=%d results=%d", m.activeTab, len(m.searchResults))
	}

	// 2. Pressing `n` opens quick-remember bar; Enter saves note with preserved spaces and closes bar.
	next, _ = m.Update(tea.KeyPressMsg{Code: 'n', Text: "n"})
	m = next.(Model)
	if m.inputMode != inputRemember {
		t.Fatalf("expected inputRemember on n, got %v", m.inputMode)
	}
	m = typeString(m, "rotate signing key quarterly")
	next, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if m.inputMode != inputNone || cmd == nil {
		t.Fatal("expected Remember command & closed input bar")
	}
	_ = cmd()
	if ds.rememberedText != "rotate signing key quarterly" {
		t.Fatalf("unexpected remembered text: %q", ds.rememberedText)
	}

	// 3. Pasting a literal nektarr1.* token into `/` auto-verifies offline.
	next, _ = m.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	m = next.(Model)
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

	// 4. Pressing `:` opens fuzzy command palette (`syn` -> `sync`), Tab completes, Enter executes.
	next, _ = m.Update(tea.KeyPressMsg{Code: ':', Text: ":"})
	m = next.(Model)
	m = typeString(m, "syn")
	if !m.paletteOpen() {
		t.Fatal("expected `:` palette open")
	}
	if matches := m.activeSlashMatches(); len(matches) == 0 || matches[0].Name != "sync" {
		t.Fatalf("expected :syn to rank sync first, got %+v", matches)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	m = next.(Model)
	if m.prompt != "sync" {
		t.Fatalf("expected Tab autocomplete to sync, got %q", m.prompt)
	}
	next, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if cmd == nil || m.inputMode != inputNone {
		t.Fatal("expected :sync command and closed palette")
	}
	_ = cmd()
	if !ds.syncCalled {
		t.Fatal("expected SyncNow called")
	}

	// 5. Direct `i` toggles AltScreen <-> Inline scrollback.
	next, _ = m.Update(tea.KeyPressMsg{Code: 'i', Text: "i"})
	m = next.(Model)
	if m.View().AltScreen {
		t.Fatal("expected `i` to switch to Inline mode (AltScreen=false)")
	}

	// 6. Esc cancels an open input overlay cleanly without quitting; `q` quits in cockpit mode.
	next, _ = m.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	m = next.(Model)
	m = typeString(m, "draft")
	next, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m = next.(Model)
	if m.inputMode != inputNone || m.prompt != "" || cmd != nil {
		t.Fatalf("expected Esc to close input overlay cleanly, mode=%v prompt=%q cmd=%v", m.inputMode, m.prompt, cmd)
	}
	_, quitCmd := m.Update(tea.KeyPressMsg{Code: 'q', Text: "q"})
	if quitCmd == nil {
		t.Fatal("expected `q` in cockpit mode to quit immediately")
	}
}

func TestCockpitSuperpowersShiftTabUndoEscalationSafeKillAndCopy(t *testing.T) {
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

	// 2. Direct `u` and double-Esc both trigger instant Undo.
	next, cmd := m.Update(tea.KeyPressMsg{Code: 'u', Text: "u"})
	m = next.(Model)
	if cmd == nil {
		t.Fatal("expected `u` to trigger Undo")
	}
	_ = cmd()
	if ds.undoCalled != "cap-1" {
		t.Fatalf("expected Undo called for cap-1, got %q", ds.undoCalled)
	}
	ds.undoCalled = ""
	next, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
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
		t.Fatalf("expected double-Esc Undo called for cap-1, got %q", ds.undoCalled)
	}

	// 3. Inline `a` approves pending escalation (while `1`..`7` remain free for tabs!).
	next, cmd = m.Update(tea.KeyPressMsg{Code: 'a', Text: "a"})
	m = next.(Model)
	if cmd == nil {
		t.Fatal("expected inline `a` to approve escalation")
	}
	_ = cmd()
	if ds.escalationID != "esc-1" || ds.escalationApprove == nil || !*ds.escalationApprove {
		t.Fatalf("expected esc-1 approved, got id=%q approve=%v", ds.escalationID, ds.escalationApprove)
	}

	// 4. `:kill` requires explicit confirmation (never toggles on single keypress).
	next, _ = m.Update(tea.KeyPressMsg{Code: ':', Text: ":"})
	m = next.(Model)
	m = typeString(m, "kill")
	next, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if !m.confirmKill || cmd != nil || ds.killCalled != nil {
		t.Fatal("expected :kill to open inline confirmation instead of toggling immediately")
	}
	next, cmd = m.Update(tea.KeyPressMsg{Code: 'y', Text: "y"})
	m = next.(Model)
	if cmd == nil {
		t.Fatal("expected confirming `y` to invoke SetKillSwitch")
	}
	_ = cmd()
	if ds.killCalled == nil || !*ds.killCalled {
		t.Fatal("expected kill switch engaged after confirmation")
	}

	// 5. Direct `s` starts local engines; direct `4` + `y` returns untruncated literal token.
	next, cmd = m.Update(tea.KeyPressMsg{Code: 's', Text: "s"})
	m = next.(Model)
	if cmd == nil {
		t.Fatal("expected `s` to invoke StartEngines")
	}
	_ = cmd()
	if !ds.startedEngines {
		t.Fatal("expected StartEngines called")
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: '4', Text: "4"})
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
	if strings.Contains(SanitizeText(view), "secret ref") {
		t.Fatalf("Locked Vault search hit must stay sealed in the result list: %q", SanitizeText(view))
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
	if !strings.Contains(view, "Press s") && !strings.Contains(SanitizeText(view), "Press s") {
		t.Fatalf("expected actionable offline guidance (Press s), got:\n%s", view)
	}
	if !strings.Contains(view, "nektar setup") {
		t.Fatalf("expected nektar setup guidance, got:\n%s", view)
	}
	banner := RenderPulseBanner("1.3.0-rc.2", "idle")
	if !strings.Contains(banner, "nektar v1.3.0-rc.2") || !strings.Contains(banner, "Brain · Rules · Receipts") {
		t.Fatalf("unexpected pulse banner:\n%s", banner)
	}

	// FriendlyEngineError hides raw Go dial tcp / Windows connectex noise.
	rawDialErr := fmt.Errorf(`Post "http://127.0.0.1:18422/v1/recall": dial tcp 127.0.0.1:18422: connectex: Es konnte keine Verbindung hergestellt werden, da der Zielcomputer die Verbindung verweigerte.`)
	friendly := FriendlyEngineError(rawDialErr, "Brain")
	if strings.Contains(friendly, "connectex") || !strings.Contains(friendly, "press s to start") {
		t.Fatalf("expected calm offline error, got %q", friendly)
	}

	// ReadOptionalPipeStdin reads piped input and never hangs on an idle open pipe.
	r1, w1, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	_, _ = w1.WriteString("oauth refresh\n")
	_ = w1.Close()
	if got := ReadOptionalPipeStdin(r1, false); got != "oauth refresh" {
		t.Fatalf("expected piped input, got %q", got)
	}
	_ = r1.Close()

	r2, w2, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	defer func() {
		_ = w2.Close()
		_ = r2.Close()
	}()
	start := time.Now()
	if got := ReadOptionalPipeStdin(r2, false); got != "" {
		t.Fatalf("expected empty string on idle pipe, got %q", got)
	}
	if time.Since(start) > time.Second {
		t.Fatalf("ReadOptionalPipeStdin blocked too long on idle pipe: %v", time.Since(start))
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

func TestLogoGridsMatchSiteLogoGeometry(t *testing.T) {
	if len(mascotGridOpen) != 24 || len(mascotGridBlink) != 24 {
		t.Fatalf("expected 24-row square mascot grids, got open=%d blink=%d", len(mascotGridOpen), len(mascotGridBlink))
	}
	for i, row := range mascotGridOpen {
		if len(row) != 24 {
			t.Fatalf("mascotGridOpen row %d width=%d, want 24", i, len(row))
		}
	}
	for i, row := range mascotGridBlink {
		if len(row) != 24 {
			t.Fatalf("mascotGridBlink row %d width=%d, want 24", i, len(row))
		}
	}
	if len(miniMascotGrid) != 12 {
		t.Fatalf("expected 12-row mini mascot grid, got %d", len(miniMascotGrid))
	}
	for i, row := range miniMascotGrid {
		if len(row) != 14 {
			t.Fatalf("miniMascotGrid row %d width=%d, want 14", i, len(row))
		}
	}
	// Top-right floating orb ('O') must sit in the upper-right quadrant (rows 0..5, cols 15..23).
	orbCount := 0
	for r := 0; r <= 5; r++ {
		for c := 15; c < 24; c++ {
			if mascotGridOpen[r][c] == 'O' {
				orbCount++
			}
		}
	}
	if orbCount < 15 {
		t.Fatalf("expected prominent top-right orb matching site/logo.svg, got only %d orb pixels", orbCount)
	}
}

func TestHumanRulesDedupePlainClarityAndOneClickPackApply(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	judgeSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/health":
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "pid": 42, "version": "1.3.0", "network": "main"})
		case "/v1/lawbook/safety/contents":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"summary": map[string]any{"policyRoot": "a341e8e0d77a", "rulesRoot": "d1c005bb8b83"},
				"explainedPolicyRules": []map[string]any{
					{"kind": "prohibition", "rawClause": `forbid(P, A, R) :- requested_action(P, A, R), context_attr("gate_tool_class", "shell"), context_attr("gate_target", Target), :string:contains(Target, "rm -rf").`, "plainSentence": `STRICTLY FORBID: principal P performing A on R — ONLY WHEN requested action(P, A, R) AND context attr("gate_tool_class", "shell") AND Target contains "rm -rf".`},
					{"kind": "prohibition", "rawClause": `forbid(P, A, R) :- requested_action(P, A, R), context_attr("ilang_verb", "DEL"), context_attr("gate_target", Target), :string:contains(Target, "rm -rf").`, "plainSentence": `STRICTLY FORBID: principal P performing A on R — ONLY WHEN requested action(P, A, R) AND Target contains "rm -rf".`},
					{"kind": "prohibition", "rawClause": `forbid(P, A, R) :- requested_action(P, A, R), context_attr("gate_tool_class", "file_read"), context_attr("gate_target", Target), :string:contains(Target, "/.ssh/").`, "plainSentence": `STRICTLY FORBID: principal P performing A on R — ONLY WHEN Target contains "/.ssh/".`},
					{"kind": "prohibition", "rawClause": `forbid(P, A, R) :- requested_action(P, A, R), context_attr("ilang_restrictive", "true").`, "plainSentence": `STRICTLY FORBID: restrictive mode.`},
					{"kind": "permission", "rawClause": `permit(P, "write", R) :- requested_action(P, "write", R), level_ok(P, R), !forbid(P, "write", R).`, "plainSentence": `ALLOW: principal P performing "write" on R — ONLY WHEN requested action(P, "write", R) AND level ok(P, R) AND NOT (principal P performing "write" on R).`},
				},
			})
		case "/v1/lawbook/governance/contents":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"rules": []map[string]any{
					{
						"explained": []map[string]any{
							{"kind": "prohibition", "rawClause": `forbid_memory_op("write", Actor, Space, Target) :- req_memory_op("write", Actor, Space, Target), untrusted_channel(Actor), protected_brain_path(Target).`, "plainSentence": `STRICTLY FORBID: memory op("write", Actor, Space, Target)`},
							{"kind": "permission", "rawClause": `allow_write(Actor, Space, Target) :- req_memory_op("write", Actor, Space, Target), !forbid_memory_op("write", Actor, Space, Target).`, "plainSentence": `ALLOW: write`},
						},
					},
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
	if len(snap.Rules) != 3 {
		t.Fatalf("expected 3 deduplicated human rules (rm -rf, ssh, untrusted brain write), got %d: %+v", len(snap.Rules), snap.Rules)
	}

	mock := &mockDataSource{snap: snap}
	m := NewModel(context.Background(), Config{Version: "0.1.0", SkipIntro: true, InitialTab: TabRules}, mock)
	next, _ := m.Update(snapshotMsg{snap: snap})
	m = next.(Model)
	view := SanitizeText(m.View().Content)

	for _, want := range []string{"TERMINAL & GIT", "SECRETS & FILES", "BRAIN & CHAT", "Delete files with `rm -rf`", "Read SSH keys", "Untrusted chats editing Brain rules"} {
		if !strings.Contains(view, want) {
			t.Errorf("Rules tab missing plain-English text %q:\n%s", want, view)
		}
	}
	for _, jargon := range []string{"STRICTLY FORBID", "ONLY WHEN", "principal P", "context attr", "requested action", "level ok"} {
		if strings.Contains(view, jargon) {
			t.Errorf("Rules tab leaked Datalog jargon %q:\n%s", jargon, view)
		}
	}

	// Pressing Enter on expanded Rules tab shows the "What it stops / Why it matters / Can AI bypass?" card.
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	detailView := SanitizeText(m.View().Content)
	if !strings.Contains(detailView, "What it stops") || !strings.Contains(detailView, "Can AI bypass?") {
		t.Errorf("expected plain-English detail card on Enter, got:\n%s", detailView)
	}

	// Switching to Packs & Stats (`v`) and pressing Enter activates the selected pack directly.
	next, _ = m.Update(tea.KeyPressMsg{Code: 'v', Text: "v"})
	m = next.(Model)
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("expected Enter on Packs & Stats to trigger ApplyPack")
	}
	_ = cmd()
	if mock.appliedPack == "" {
		t.Fatal("expected ApplyPack to be invoked for selected pack")
	}
}

func TestSplitMasterDetailSilentAutoBootAndAgentConnect(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	ds := &mockDataSource{snap: sampleSnapshot()}

	// 1. Wide terminal (120x32) renders live right-hand Master-Detail Inspector immediately without Enter.
	m := NewModel(context.Background(), Config{Version: "1.3.0", SkipIntro: true, InitialTab: TabRules}, ds)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 32})
	m = next.(Model)
	next, _ = m.Update(snapshotMsg{snap: ds.snap})
	m = next.(Model)
	wideRules := SanitizeText(m.View().Content)
	if !strings.Contains(wideRules, "What it stops") || !strings.Contains(wideRules, "Can AI bypass?") {
		t.Fatalf("expected live right-pane Rules inspector on 120-col terminal without pressing Enter:\n%s", wideRules)
	}

	// 2. Pressing 5 (Agents) -> Enter triggers ConnectAgent right inside the cockpit.
	next, _ = m.Update(tea.KeyPressMsg{Code: '5', Text: "5"})
	m = next.(Model)
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("expected Enter on Agents tab to invoke ConnectAgent")
	}
	_ = cmd()
	if ds.connectedAgent != "claude" {
		t.Fatalf("expected ConnectAgent(\"claude\"), got %q", ds.connectedAgent)
	}

	// 3. Silent Auto-Boot fires StartEngines once when Brain/Rules report offline, and never spin-loops.
	offlineDS := &mockDataSource{snap: Snapshot{}}
	am := NewModel(context.Background(), Config{Version: "1.3.0", SkipIntro: true, AutoStartEngines: true}, offlineDS)
	next, bootCmd := am.Update(snapshotMsg{snap: Snapshot{}})
	am = next.(Model)
	if !am.autoBooting || !am.autoBootAttempted || bootCmd == nil {
		t.Fatalf("expected silent auto-boot to trigger once on offline snapshot, autoBooting=%v cmd=%v", am.autoBooting, bootCmd)
	}
	doneMsg := bootCmd()
	if !offlineDS.startedEngines {
		t.Fatal("expected silent auto-boot to call StartEngines")
	}
	next, _ = am.Update(doneMsg)
	am = next.(Model)
	if am.autoBooting {
		t.Fatal("expected autoBooting cleared when StartEngines completes")
	}
	// Second offline snapshot must NOT re-trigger auto-boot.
	_, secondCmd := am.Update(snapshotMsg{snap: Snapshot{}})
	if secondCmd != nil {
		t.Fatal("expected silent auto-boot to trigger at most once per launch")
	}
}

func TestSystemVsProjectSpaceRulesLiveTesterAndHomeCleanliness(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	judgeSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/health":
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "pid": 7, "version": "1.3.0", "network": "main"})
		case "/v1/status":
			_ = json.NewEncoder(w).Encode(map[string]any{"network": "main", "shards": []string{"safety", "governance", "finance", "proof-1864307ed1", "default", "empty-shard"}})
		case "/v1/lawbook/safety/contents":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"explainedPolicyRules": []map[string]any{
					{"kind": "prohibition", "rawClause": `forbid(P, A, R) :- context_attr("gate_target", T), :string:contains(T, "rm -rf").`, "plainSentence": `Blocks rm -rf`},
				},
			})
		case "/v1/lawbook/proof-1864307ed1/contents":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"facts": []map[string]any{
					{"seq": 1, "tier": 0, "domain": "general", "atoms": []string{`brain_note("proof-card.md","abc123",1)`, `brain_note_summary("proof-card.md","summary")`}},
				},
			})
		case "/v1/lawbook/default/contents":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"facts": []map[string]any{
					{"seq": 1, "tier": 25, "domain": "general", "atoms": []string{`max_budget("travel", 200)`}},
				},
			})
		case "/v1/lawbook/finance/contents":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"summary": map[string]any{"policyRoot": "p1", "rulesRoot": "r1"},
				// Node-global PolicyRules MUST NOT be duplicated inside Project Space view.
				"explainedPolicyRules": []map[string]any{
					{"kind": "prohibition", "rawClause": `forbid(P, A, R) :- context_attr("gate_target", T), :string:contains(T, "rm -rf").`, "plainSentence": `Blocks rm -rf`},
				},
				"rules": []map[string]any{
					{
						"seq": 1, "tier": 25, "domain": "treasury",
						"explained": []map[string]any{
							{"kind": "permission", "rawClause": `can_spend(A, C, Amt) :- spend_request(A, C, Amt), tx_limit(C, Max), :le(Amt, Max).`, "plainSentence": `ALLOW: can_spend(A, C, Amt)`},
						},
					},
				},
				"facts": []map[string]any{
					{
						"seq": 1, "tier": 25, "domain": "treasury",
						"atoms":      []string{`tx_limit("eur", 5000)`, `agent_role("agent-1", "trader")`},
						"annotation": "Treasury spending limits",
					},
				},
			})
		case "/v1/tools/adjudicate":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"verdict":      "PROVEN",
				"receiptToken": "nektarr1.LIVE_QUERY_PROOF",
				"truthNote":    "Derived cleanly from finance Law Book",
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
	if len(snap.Rules) != 1 {
		t.Fatalf("expected 1 global system rule, got %d", len(snap.Rules))
	}
	if len(snap.SpaceRuleBooks) != 1 || snap.SpaceRuleBooks[0].Space != "finance" {
		t.Fatalf("expected ONLY rule-bearing Project Space (finance) under Rules — never fact-only or proof-* shards, got %+v", snap.SpaceRuleBooks)
	}
	if _, leakedProof := snap.SpaceFacts["proof-1864307ed1"]; leakedProof {
		t.Fatalf("internal brain_note* mirror atoms must not populate SpaceFacts: %+v", snap.SpaceFacts)
	}
	if len(snap.SpaceFacts["finance"]) != 2 || snap.SpaceFacts["finance"][0].PlainText != "Spending limit: 5000 EUR" {
		t.Fatalf("expected structured facts for finance in SpaceFacts, got %+v", snap.SpaceFacts["finance"])
	}
	if len(snap.SpaceFacts["default"]) != 1 || snap.SpaceFacts["default"][0].PlainText != "Max budget for travel: 200" {
		t.Fatalf("expected humanized max_budget fact for default in SpaceFacts, got %+v", snap.SpaceFacts["default"])
	}

	// Test direct Mangle query via HTTPDataSource.TestRule against /v1/tools/adjudicate.
	res, err := ds.TestRule(context.Background(), "finance", `can_spend("agent-1", "eur", 4500)`)
	if err != nil || res.Verdict != "PROVEN" || res.Receipt != "nektarr1.LIVE_QUERY_PROOF" {
		t.Fatalf("expected live PROVEN adjudication on finance, got res=%+v err=%v", res, err)
	}

	// Verify 3-column Rules Finder UI shows SYSTEM vs PROJECT SPACES (rules only — facts belong in Brain -> Spaces).
	mock := &mockDataSource{snap: sampleSnapshot()}
	mock.snap.SpaceFacts = map[string][]FactItem{
		"dev": {{Atom: `tx_limit("eur", 5000)`, PlainText: "Spending limit: 5000 EUR", Domain: "treasury", Zone: "Working Memory"}},
	}
	mock.snap.Impact.LatestTitle = "adff7ae7-1c6d-4d0f-a68a-6ed431a59e2e"
	mock.snap.Doctor = DoctorSnapshot{
		Available: true,
		Verdict:   "red",
		Checks:    []DoctorCheckItem{{Name: "memory_hooks", Status: "red", Detail: "Cursor hook missing"}},
	}

	m := NewModel(context.Background(), Config{Version: "1.3.0", SkipIntro: true, InitialTab: TabHome}, mock)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 124, Height: 34})
	m = next.(Model)
	next, _ = m.Update(snapshotMsg{snap: mock.snap})
	m = next.(Model)

	homeView := SanitizeText(m.View().Content)
	if strings.Contains(homeView, "adff7ae7-1c6d") {
		t.Fatalf("Home view must never render raw UUID in Latest:\n%s", homeView)
	}
	if !strings.Contains(homeView, "Fix flaky OAuth refresh") {
		t.Fatalf("Home view should fall back to latest session PromptGoal:\n%s", homeView)
	}
	if !strings.Contains(homeView, "memory_hooks") || strings.Contains(homeView, "Settings!") {
		t.Fatalf("Home view should display plain-English Doctor attention banner instead of cryptic Settings!:\n%s", homeView)
	}

	// Jump to Rules (3), focus sidebar (←), move down 3 times to select `finance` project space.
	next, _ = m.Update(tea.KeyPressMsg{Code: '3', Text: "3"})
	m = next.(Model)
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
	m = next.(Model)
	for range 3 {
		next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
		m = next.(Model)
	}
	rulesFinView := SanitizeText(m.View().Content)
	for _, want := range []string{"SYSTEM · ALL AGENTS", "PROJECT SPACES", "BUSINESS RULES"} {
		if !strings.Contains(rulesFinView, want) {
			t.Errorf("Project Space Rules view missing %q:\n%s", want, rulesFinView)
		}
	}
	if strings.Contains(rulesFinView, "STORED FACTS") {
		t.Fatalf("Rules tab must not list STORED FACTS under Rules (they belong in Brain -> Spaces):\n%s", rulesFinView)
	}

	// 2 Brain = GitHub-style repo browser: Spaces │ Files │ File reader, history on `h`, search at the bottom.
	now := time.Now().Unix()
	mock.spaceTrees = map[string]SpaceTree{
		"dev": {
			Space: "dev", Branch: "main", TotalCommits: 3,
			Files: []SpaceFile{
				{Path: "auth/oauth.md", Level: 25, Edits: 2, UpdatedAt: now - 7200, LastAuthor: "claude", LastMessage: "Edited auth/oauth.md"},
				{Path: "docs/public-guide.md", Level: 0, Edits: 1, UpdatedAt: now - 86400, LastAuthor: "you"},
				{Path: "secrets/bank.md", Level: 80, LockedSeq: 9, Edits: 1, UpdatedAt: now - 3600, LastAuthor: "hermes"},
			},
			Edits: []SpaceEdit{
				{CommitHash: "c3", FromCommit: "c2", Timestamp: now - 3600, Author: "hermes", Message: "Sealed secrets/bank.md", Action: "sealed", Paths: []string{"secrets/bank.md"}},
				{CommitHash: "c2", FromCommit: "c1", Timestamp: now - 7200, Author: "claude", Message: "Edited auth/oauth.md", Action: "edited", Paths: []string{"auth/oauth.md"}},
				{CommitHash: "c1", Timestamp: now - 86400, Author: "you", Message: "Added docs/public-guide.md", Action: "added", Paths: []string{"docs/public-guide.md", "auth/oauth.md"}},
			},
		},
	}
	mock.spaceFiles = map[string]string{
		"dev/auth/oauth.md":        "Mutex around token refresh",
		"dev/docs/public-guide.md": "# Public Architecture Guide",
		"dev/secrets/bank.md":      "IBAN: CH93-TOP-SECRET-NEVER-SHOW",
	}
	var drain func(tea.Cmd)
	drain = func(cmd tea.Cmd) {
		for i := 0; cmd != nil && i < 8; i++ {
			msg := cmd()
			if batch, ok := msg.(tea.BatchMsg); ok {
				for _, c := range batch {
					drain(c)
				}
				return
			}
			var nm tea.Model
			nm, cmd = m.Update(msg)
			m = nm.(Model)
		}
	}
	next, cmd := m.Update(tea.KeyPressMsg{Code: '2', Text: "2"})
	m = next.(Model)
	drain(cmd)
	brainView := SanitizeText(m.View().Content)
	for _, want := range []string{"SPACES", "dev", "3 files", "auth/", "docs/", "secrets/", "oauth.md", "bank.md (sealed)", "Facts", "Search Brain"} {
		if !strings.Contains(brainView, want) {
			t.Errorf("Brain repo view missing %q:\n%s", want, brainView)
		}
	}
	for _, gone := range []string{"Sessions", "Access Zones", "CH93-TOP-SECRET-NEVER-SHOW"} {
		if strings.Contains(brainView, gone) {
			t.Fatalf("Brain repo view must not show %q:\n%s", gone, brainView)
		}
	}

	// Move to oauth.md: right column shows its content + who edited it.
	rows := m.treeRows()
	for i, r := range rows {
		if r.Path == "auth/oauth.md" {
			for range i - m.treeCursor {
				next, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
				m = next.(Model)
				drain(cmd)
			}
		}
	}
	fileView := SanitizeText(m.View().Content)
	for _, want := range []string{"Mutex around token refresh", "edited 2h ago", "claude", "History (2)"} {
		if !strings.Contains(fileView, want) {
			t.Errorf("file reader missing %q:\n%s", want, fileView)
		}
	}

	// Locked Vault file is sealed until an explicit Enter, and re-seals on move.
	for i, r := range m.treeRows() {
		if r.Path == "secrets/bank.md" {
			for range i - m.treeCursor {
				next, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
				m = next.(Model)
				drain(cmd)
			}
		}
	}
	if v := SanitizeText(m.View().Content); !strings.Contains(v, "Sealed") || strings.Contains(v, "CH93-TOP-SECRET") || mock.vaultReveals != 0 {
		t.Fatalf("expected sealed Locked Vault file without any reveal call (reveals=%d):\n%s", mock.vaultReveals, v)
	}
	next, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	drain(cmd)
	if v := SanitizeText(m.View().Content); !strings.Contains(v, "CH93-TOP-SECRET-NEVER-SHOW") || mock.vaultReveals != 1 {
		t.Fatalf("expected explicit Enter to reveal Locked Vault file:\n%s", v)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m = next.(Model)
	if m.revealText != "" || strings.Contains(SanitizeText(m.View().Content), "CH93-TOP-SECRET") {
		t.Fatal("expected Esc to re-seal the Locked Vault file and wipe it from RAM")
	}

	// `h` switches to "who changed what" history with a readable diff (section duplicates hidden).
	next, cmd = m.Update(tea.KeyPressMsg{Code: 'h', Text: "h"})
	m = next.(Model)
	drain(cmd)
	next, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m = next.(Model)
	drain(cmd)
	histView := SanitizeText(m.View().Content)
	for _, want := range []string{"History (3)", "hermes", "claude", "Edited auth/oauth.md", "+Mutex around token refresh (c2)", "-old retry loop"} {
		if !strings.Contains(histView, want) {
			t.Errorf("history view missing %q:\n%s", want, histView)
		}
	}
	if strings.Contains(histView, "section duplicate") {
		t.Fatalf("history diff must hide derived #section entries:\n%s", histView)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m = next.(Model)
	if m.brainHistory {
		t.Fatal("expected Esc to leave history and return to files")
	}

	// `n` inside Brain saves into the selected Space (and says so in the prompt).
	next, _ = m.Update(tea.KeyPressMsg{Code: 'n', Text: "n"})
	m = next.(Model)
	if !strings.Contains(SanitizeText(m.View().Content), "+ [dev]") {
		t.Fatalf("expected remember prompt to name target Space:\n%s", SanitizeText(m.View().Content))
	}
	m = typeString(m, "rotate keys")
	next, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	msg := cmd()
	if mock.rememberedSpace != "dev" || mock.rememberedText != "rotate keys" {
		t.Fatalf("expected note saved into dev, got space=%q text=%q", mock.rememberedSpace, mock.rememberedText)
	}
	next, _ = m.Update(msg)
	m = next.(Model)
	if _, cached := m.spaceTrees["dev"]; cached {
		t.Fatal("expected saving a note to invalidate the cached Space tree so it reloads")
	}

	// Verify HTTPDataSource tree/file endpoints handle spaces with '/' via ServeMux path parameter.
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/spaces/{space}/tree", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"space": r.PathValue("space"),
			"files": []map[string]any{{"path": "README.md", "level": 0, "lastAuthor": "claude"}},
		})
	})
	mux.HandleFunc("GET /v1/spaces/{space}/file", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"path": r.URL.Query().Get("path"), "text": "hello " + r.PathValue("space")})
	})
	memTS := httptest.NewServer(mux)
	defer memTS.Close()
	httpDS := NewHTTPDataSource(Config{MemoryURL: memTS.URL})
	gotTree, err := httpDS.ListSpaceTree(context.Background(), "project/nektar")
	if err != nil || gotTree.Space != "project/nektar" || len(gotTree.Files) != 1 || gotTree.Files[0].LastAuthor != "claude" {
		t.Fatalf("HTTPDataSource.ListSpaceTree failed for slash space: tree=%+v err=%v", gotTree, err)
	}
	gotText, err := httpDS.ReadSpaceFile(context.Background(), "project/nektar", SpaceFile{Path: "README.md"}, false)
	if err != nil || gotText != "hello project/nektar" {
		t.Fatalf("HTTPDataSource.ReadSpaceFile failed: text=%q err=%v", gotText, err)
	}
	if _, err := httpDS.ReadSpaceFile(context.Background(), "project/nektar", SpaceFile{Path: "s.md", Level: 80}, false); err == nil {
		t.Fatal("HTTPDataSource.ReadSpaceFile must refuse Locked Vault files without explicit reveal")
	}

	// Switch back to Rules -> finance for Live Rule Tester check.
	next, _ = m.Update(tea.KeyPressMsg{Code: '3', Text: "3"})
	m = next.(Model)

	// Press `t` to open Live Rule Tester, run command, verify verdict renders in Inspector, Esc dismisses.
	next, _ = m.Update(tea.KeyPressMsg{Code: 't', Text: "t"})
	m = next.(Model)
	if m.inputMode != inputTestRule {
		t.Fatalf("expected inputTestRule on t, got %v", m.inputMode)
	}
	m = typeString(m, "git push --force")
	next, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if cmd == nil {
		t.Fatal("expected TestRule command on Enter")
	}
	next, _ = m.Update(cmd())
	m = next.(Model)
	testedView := SanitizeText(m.View().Content)
	if !strings.Contains(testedView, "BLOCKED") || !strings.Contains(testedView, "git push --force") {
		t.Fatalf("expected Live Rule Tester verdict in Inspector:\n%s", testedView)
	}
	if mock.testedSpace != "finance" || mock.testedInput != "git push --force" {
		t.Fatalf("unexpected TestRule args: space=%q input=%q", mock.testedSpace, mock.testedInput)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m = next.(Model)
	if m.lastRuleTest != nil {
		t.Fatal("expected Esc to dismiss Live Rule Tester result card")
	}
}

func TestHomeDashboardAlertsTodosAndPersistedDismissals(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	dataDir := t.TempDir()
	snap := sampleSnapshot()
	snap.Doctor = DoctorSnapshot{Available: true, Verdict: "red", Checks: []DoctorCheckItem{{Name: "shard_integrity", Status: "red", Detail: "broken at seq 11"}}}
	snap.VaultAudit = []VaultAuditItem{{ID: 7, TimeUnix: time.Now().Unix(), Event: "door_sealed", Space: "dev"}}
	ds := &mockDataSource{snap: snap, todos: []TodoItem{
		{ID: "a1", Space: "dev", Text: "migrate @PROD_DB", Source: "agent", Origin: "handoff"},
		{ID: "y1", Space: "dev", Text: "renew domain", Source: "you", Origin: "todos"},
	}}
	cfg := Config{Version: "1.3.0", SkipIntro: true, DataDir: dataDir}
	m := NewModel(context.Background(), cfg, ds)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 130, Height: 36})
	m = next.(Model)
	next, cmd := m.Update(snapshotMsg{snap: snap})
	m = next.(Model)
	for i := 0; cmd != nil && i < 4; i++ {
		msg := cmd()
		if batch, ok := msg.(tea.BatchMsg); ok {
			for _, c := range batch {
				if c != nil {
					if tm, ok := c().(todosMsg); ok {
						next, _ = m.Update(tm)
						m = next.(Model)
					}
				}
			}
			break
		}
		next, cmd = m.Update(msg)
		m = next.(Model)
	}

	view := SanitizeText(m.View().Content)
	for _, want := range []string{"ALERTS (4)", "Approval needed", "Rules blocked 1 action", "Health broken — shard_integrity", "Secret caught", "TODOS (2)", "migrate @PROD_DB", "renew domain", "TODAY", "PROTECTION", "! 4 alerts"} {
		if !strings.Contains(view, want) {
			t.Errorf("Home dashboard missing %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "Quick Keys") {
		t.Fatalf("Quick Keys must move to ? help:\n%s", view)
	}

	// x on the health alert (row 3) dismisses it and persists to disk.
	for range 2 {
		next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
		m = next.(Model)
	}
	if row, _ := m.selectedHomeRow(); row.Alert == nil || row.Alert.Kind != "health" {
		t.Fatalf("expected health alert selected, got %+v", row)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
	m = next.(Model)
	if strings.Contains(SanitizeText(m.View().Content), "Health broken") {
		t.Fatal("expected dismissed health alert to disappear")
	}
	reloaded := NewModel(context.Background(), cfg, ds)
	next, _ = reloaded.Update(snapshotMsg{snap: snap})
	reloaded = next.(Model)
	for _, a := range reloaded.visibleAlerts() {
		if a.Kind == "health" {
			t.Fatal("dismissed alert must stay dismissed after restart")
		}
	}

	// x on an agent todo completes it via the API (never editing the handoff).
	rows := m.homeRows()
	for i, r := range rows {
		if r.Todo != nil && r.Todo.ID == "a1" {
			m.cursors[TabHome] = i
		}
	}
	next, cmd = m.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
	m = next.(Model)
	_ = cmd()
	if !ds.todos[0].Done {
		t.Fatal("expected x on a todo to complete it")
	}

	// + adds a todo; @space prefix overrides the target Space.
	next, _ = m.Update(tea.KeyPressMsg{Code: '+', Text: "+"})
	m = next.(Model)
	if m.inputMode != inputTodo || !strings.Contains(SanitizeText(m.View().Content), "☐ [dev]") {
		t.Fatalf("expected todo prompt targeting dev:\n%s", SanitizeText(m.View().Content))
	}
	m = typeString(m, "@personal call bank")
	next, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	_ = cmd()
	last := ds.todos[len(ds.todos)-1]
	if last.Space != "personal" || last.Text != "call bank" {
		t.Fatalf("expected @personal todo, got %+v", last)
	}
}
