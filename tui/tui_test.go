package tui

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

var testANSIRe = regexp.MustCompile(`\x1b\[[0-9;?]*[a-zA-Z]`)

func stripTestANSI(s string) string {
	return testANSIRe.ReplaceAllString(s, "")
}

type mockDataSource struct {
	snap              Snapshot
	recallNotes       []RecallNote
	lastRecallSpace   string
	spaceNotes        map[string][]RecallNote
	spaceTrees        map[string]SpaceTree
	spaceFiles        map[string]string
	vaultReveals      int
	rememberedText    string
	rememberedSpace   string
	forgottenSpace    string
	forgottenSeq      int64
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
	sharePreview      SharePreview
	proofOpened       bool
	prProofCopied     string
	handoffSpace      string
	exportedSpace     string
	exportedDir       string
	startedEngines    bool
	connectedAgent    string
	testedSpace       string
	testedInput       string
	testResult        RuleTestResult
}

func (m *mockDataSource) FetchSnapshot(_ context.Context) (Snapshot, error) {
	return m.snap, nil
}

func (m *mockDataSource) Recall(_ context.Context, _, space string, _ int) ([]RecallNote, error) {
	m.lastRecallSpace = space
	return m.recallNotes, nil
}

func (m *mockDataSource) ListSpaceNotes(_ context.Context, space string, _ int) ([]RecallNote, error) {
	if m.spaceNotes == nil {
		return nil, nil
	}
	return m.spaceNotes[space], nil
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

func (m *mockDataSource) Remember(_ context.Context, space, text string) (string, error) {
	m.rememberedText = text
	m.rememberedSpace = space
	return "Saved to " + firstNonEmpty(space, "personal") + " (#1): " + text, nil
}

func (m *mockDataSource) ForgetNote(_ context.Context, space string, seq int64) (string, error) {
	m.forgottenSpace = space
	m.forgottenSeq = seq
	return fmt.Sprintf("Forgot %s #%d", space, seq), nil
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

func (m *mockDataSource) PreviewShare(_ context.Context, _ string) (SharePreview, error) {
	return m.sharePreview, nil
}

func (m *mockDataSource) OpenProofCard(_ context.Context) (string, error) {
	m.proofOpened = true
	return "Opened Proof Card", nil
}

func (m *mockDataSource) CopyPRProof(_ context.Context, space string) (string, error) {
	m.prProofCopied = space
	return "Copied PR Proof for " + space, nil
}

func (m *mockDataSource) CopyHandoff(_ context.Context, space string) (string, error) {
	m.handoffSpace = space
	return "Copied handoff packet for " + space, nil
}

func (m *mockDataSource) ExportMarkdown(_ context.Context, space, outDir string) (string, error) {
	m.exportedSpace = space
	m.exportedDir = outDir
	return "Exported " + space + " to " + outDir, nil
}

func (m *mockDataSource) StartEngines(_ context.Context) (string, error) {
	m.startedEngines = true
	return "Started Memory & Rules engines", nil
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

func sampleSnapshot() Snapshot {
	hooksOn := true
	now := time.Now()
	return Snapshot{
		FetchedAt:  now,
		Network:    "main",
		ActiveMode: ModeGuardrail,
		RulesEngine: RulesEngineInfo{
			Online:  true,
			URL:     "http://127.0.0.1:18420",
			Version: "1.3.0",
			Network: "main",
		},
		BrainEngine: BrainEngineInfo{
			Online:       true,
			URL:          "http://127.0.0.1:18422",
			Version:      "1.3.0",
			SessionCount: 4,
		},
		Impact: ImpactStats{
			TotalSessions: 4,
			VerifiedTotal: 6,
			VerifiedToday: 2,
			TotalReuses:   3,
			LatestTitle:   "Fixed OAuth token refresh mutex",
		},
		Hygiene: HygieneStats{
			Available:          true,
			SpacesCount:        2,
			PublicNotes:        1,
			WorkingMemoryNotes: 5,
			LockedVaultNotes:   2,
			DriftedNotes:       1,
		},
		UndoQueue: []UndoItem{
			{ID: "cap-1", Space: "nektar", Seq: 7, Preview: "Draft auth note", RemainingSec: 240},
		},
		Spaces: []SpaceItem{
			{Name: "client-a", FileCount: 2, NoteCount: 2, UpdatedAt: now.Unix() - 300},
			{Name: "nektar", FileCount: 3, NoteCount: 4, UpdatedAt: now.Unix() - 30},
		},
		Doors: []DoorHandleItem{
			{Name: "STRIPE_KEY", Space: "nektar", URI: "bsecret://nektar/STRIPE_KEY", Kind: "api_key"},
		},
		Packs: defaultBuiltinPacks(),
		Rules: []RuleItem{
			{
				Badge:         "[BLOCK]",
				Category:      ruleCatTerminal,
				Title:         "Force-push Git (`git push --force`)",
				Why:           "Protects your Git history",
				Scope:         "Base Safety (Public)",
				PlainSentence: "Your AI cannot force-push and overwrite shared Git history.",
				RawClause:     `forbid_tool(P, "shell", "git push --force").`,
			},
		},
		SpaceRuleBooks: []SpaceRuleBook{
			{
				Space: "nektar",
				Rules: []RuleItem{
					{
						Badge:         "[BLOCK]",
						Category:      ruleCatCustom,
						Title:         "Never weaken base-zone prohibitions",
						Why:           "Lattice monotonicity",
						Scope:         "Project · nektar",
						PlainSentence: "Higher zones cannot override base Public bans.",
						RawClause:     `forbid_override("nektar").`,
					},
				},
			},
		},
		Agents: []AgentItem{
			{ID: "claude", Label: "Claude Code", Docked: true, RulesArmed: true, HooksEnabled: &hooksOn, LastSeenAt: now.Add(-2 * time.Minute).UnixMilli()},
			{ID: "cursor", Label: "Cursor", Docked: true, RulesArmed: true, HooksEnabled: &hooksOn, LastSeenAt: 0},
		},
		ArmedRules: []string{"Claude Code", "Cursor"},
		Receipts: []ReceiptItem{
			{
				Kind:        "verdict",
				ID:          "v-1",
				Space:       "safety",
				Verdict:     "DENIED",
				Summary:     "Blocked shell: git push --force (Force-push Git)",
				FixHint:     "10s escape hatch: run intentionally in your own terminal if safe.",
				RawQuery:    `forbid_tool("02abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789", "shell", "git push --force")`,
				Token:       "nektarr1.sampletoken123",
				TimestampMS: now.Add(-5 * time.Minute).UnixMilli(),
			},
		},
		Doctor: DoctorSnapshot{
			Available: true,
			Verdict:   "amber",
			Checks: []DoctorCheckItem{
				{Name: "rules_engine", Status: "green", Detail: "listening on 127.0.0.1:18420"},
				{Name: "agents", Status: "amber", Detail: "Claude Code: hook 2m ago (restart needed: Cursor)"},
			},
		},
	}
}

func sendKey(m Model, key string) (Model, tea.Cmd) {
	var msg tea.KeyPressMsg
	switch key {
	case "enter":
		msg = tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		msg = tea.KeyPressMsg{Code: tea.KeyEscape}
	case "tab":
		msg = tea.KeyPressMsg{Code: tea.KeyTab}
	case "shift+tab":
		msg = tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	case "backspace":
		msg = tea.KeyPressMsg{Code: tea.KeyBackspace}
	case "up":
		msg = tea.KeyPressMsg{Code: tea.KeyUp}
	case "down":
		msg = tea.KeyPressMsg{Code: tea.KeyDown}
	case "pgdown":
		msg = tea.KeyPressMsg{Code: tea.KeyPgDown}
	case "pgup":
		msg = tea.KeyPressMsg{Code: tea.KeyPgUp}
	default:
		r := []rune(key)
		msg = tea.KeyPressMsg{Code: r[0], Text: key}
	}
	next, cmd := m.Update(msg)
	return next.(Model), cmd
}

func TestThreeFlatViewsZeroCryptoWarmStartAndCwdSpacePinning(t *testing.T) {
	ds := &mockDataSource{
		snap: sampleSnapshot(),
		spaceTrees: map[string]SpaceTree{
			"nektar": {
				Space: "nektar",
				Files: []SpaceFile{
					{Path: "auth/oauth.md", Level: 25, UpdatedAt: time.Now().Unix()},
				},
			},
		},
		spaceNotes: map[string][]RecallNote{
			"nektar": {
				{Space: "nektar", Seq: 42, Path: "auth/oauth.md", Level: 25, Freshness: "drifted", Text: "[⚠ CODE-DRIFTED: auth.go changed] Use mutex around refresh."},
			},
		},
		spaceFiles: map[string]string{
			"nektar/auth/oauth.md": strings.Repeat("Line of detailed OAuth mutex architecture notes.\n", 45),
		},
	}
	fakeRepo := filepath.Join(t.TempDir(), "nektar")
	if err := os.MkdirAll(filepath.Join(fakeRepo, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	m := NewModel(context.Background(), Config{
		Version: "1.3.0",
		CWD:     fakeRepo,
	}, ds)

	// AC2: 0ms warm start — NewModel must NOT start inside the 840ms intro animation.
	if m.inIntro {
		t.Fatal("expected 0ms warm start (inIntro=false) before cold-boot detection")
	}
	if m.View().MouseMode != tea.MouseModeNone {
		t.Fatal("expected MouseModeNone so native terminal copy/paste never breaks")
	}

	next, _ := m.Update(snapshotMsg{snap: ds.snap})
	m = next.(Model)
	if m.inIntro {
		t.Fatal("expected inIntro=false when local daemons are already online")
	}

	// AC2 / Q3: Auto-pinned to cwd repo Space ("nektar"), NOT Spaces[0] ("client-a")!
	if m.currentSpace() != "nektar" {
		t.Fatalf("expected active Space auto-pinned to cwd repo 'nektar', got %q", m.currentSpace())
	}

	// AC1 & AC3: View 1 (Now) answers Q1-Q7 on one screen and contains ZERO crypto/sell/MAIN chrome.
	nowOut := stripTestANSI(m.View().Content)
	for _, want := range []string{
		"1 Now", "2 Memory", "3 Rules",
		"nektar", "(this repo)",
		"NEEDS YOU", "DRIFTED", "READY", "armed & ready",
		"AGENTS", "Claude Code",
		"SECRETS & VAULT", "[!LOCK]", "STRIPE_KEY",
		"SHIELD & FOOTPRINT", "<140 ms hooks", "9 MCP tools",
		"Blocked shell: git push --force",
	} {
		if !strings.Contains(nowOut, want) {
			t.Errorf("expected 1 Now view to contain %q, got:\n%s", want, nowOut)
		}
	}
	assertZeroCryptoOrSellLeaks(t, "1 Now", nowOut)

	// Switch to 2 Memory (`2`), load Space tree, notes, and full scrollable file.
	m, _ = sendKey(m, "2")
	next, _ = m.Update(spaceNotesMsg{space: "nektar", notes: ds.spaceNotes["nektar"]})
	m = next.(Model)
	next, _ = m.Update(spaceTreeMsg{space: "nektar", tree: ds.spaceTrees["nektar"]})
	m = next.(Model)
	next, _ = m.Update(spaceFileMsg{key: fileKey("nektar", "auth/oauth.md"), text: ds.spaceFiles["nektar/auth/oauth.md"]})
	m = next.(Model)

	// Move cursor from Secret Doors (row 0) -> auth/ (row 1) -> auth/oauth.md (row 2).
	m, _ = sendKey(m, "down")
	m, _ = sendKey(m, "down")
	brainOut := stripTestANSI(m.View().Content)
	for _, want := range []string{"[DRIFTED]", "CODE DRIFTED", "Secret Doors", "lines 1–"} {
		if !strings.Contains(brainOut, want) {
			t.Errorf("expected 2 Memory view to contain %q, got:\n%s", want, brainOut)
		}
	}
	assertZeroCryptoOrSellLeaks(t, "2 Memory", brainOut)

	// AC4: Full scrollable reader advances with J / PgDown (no 300-rune hard truncation).
	m, _ = sendKey(m, "J")
	if m.readerScroll == 0 {
		t.Fatal("expected J key to scroll full Markdown reader")
	}
	scrolledOut := stripTestANSI(m.View().Content)
	if !strings.Contains(scrolledOut, "lines 9–") {
		t.Fatalf("expected reader scroll indicator at line 9, got:\n%s", scrolledOut)
	}

	// AC4: 1-key Backspace forgets bad/drifted note after confirmation (`y`).
	m, _ = sendKey(m, "backspace")
	if m.confirmForget == nil || m.confirmForget.Seq != 42 {
		t.Fatalf("expected confirmForget armed for seq=42, got %+v", m.confirmForget)
	}
	m, cmd := sendKey(m, "y")
	if cmd != nil {
		msg := cmd()
		next, _ = m.Update(msg)
		m = next.(Model)
	}
	if ds.forgottenSpace != "nektar" || ds.forgottenSeq != 42 {
		t.Fatalf("expected ForgetNote('nektar', 42), got (%q, %d)", ds.forgottenSpace, ds.forgottenSeq)
	}

	// AC5: View 3 (Rules) unifies 1-Click Safety Packs + System Rules + active-Space Project Rules with zero BSV packs.
	m, _ = sendKey(m, "3")
	rulesOut := stripTestANSI(m.View().Content)
	for _, want := range []string{
		"1-CLICK SAFETY PACKS", "Core Safety Baseline", "Browser & Messaging Shield",
		"ACTIVE RULES — ALL AGENTS", "PROJECT RULES — nektar",
	} {
		if !strings.Contains(rulesOut, want) {
			t.Errorf("expected 3 Rules view to contain %q, got:\n%s", want, rulesOut)
		}
	}
	assertZeroCryptoOrSellLeaks(t, "3 Rules", rulesOut)

	// Step down from the 3 packs onto the first individual rule to inspect its 10s escape hatch.
	m, _ = sendKey(m, "down")
	m, _ = sendKey(m, "down")
	m, _ = sendKey(m, "down")
	ruleDetailOut := stripTestANSI(m.View().Content)
	if !strings.Contains(ruleDetailOut, "10s escape hatch") {
		t.Errorf("expected selected rule detail to contain '10s escape hatch', got:\n%s", ruleDetailOut)
	}
}

func assertZeroCryptoOrSellLeaks(t *testing.T, viewName, rendered string) {
	t.Helper()
	banned := []string{
		"$ sell", "Wallet", "SPV Tip", "Overlay Hubs", "wallet_spend_guard",
		"community_md_pool", "sats/answer", "forbid_tool(\"02",
	}
	for _, bad := range banned {
		if strings.Contains(rendered, bad) {
			t.Errorf("%s leaked banned off-headline/raw string %q:\n%s", viewName, bad, rendered)
		}
	}
	// Ensure no standalone uppercase MAIN BSV network badge sits in the top header.
	firstLine, _, _ := strings.Cut(rendered, "\n")
	if strings.Contains(firstLine, " MAIN ") {
		t.Errorf("%s header still rendered BSV 'MAIN' network badge: %q", viewName, firstLine)
	}
}

func TestShiftTabStrictlyTogglesGuardrailAndStrictOnly(t *testing.T) {
	if got := NextRuleMode(ModeGuardrail); got != ModeStrict {
		t.Fatalf("NextRuleMode(Guardrail) = %q, want Strict", got)
	}
	if got := NextRuleMode(ModeStrict); got != ModeGuardrail {
		t.Fatalf("NextRuleMode(Strict) = %q, want Guardrail", got)
	}
	// Even if currently Frozen, Shift+Tab returns to Strict/Guardrail cycle and never enters ModeOffline.
	mode := ModeGuardrail
	for range 6 {
		mode = NextRuleMode(mode)
		if mode == ModeOffline || mode == ModeFreeze {
			t.Fatalf("Shift+Tab cycle entered %q — Freeze and Offline must be ':' commands only", mode)
		}
	}
}

func TestNarrowSplitTerminalAutoExpandsDetailWithoutToggle(t *testing.T) {
	ds := &mockDataSource{snap: sampleSnapshot()}
	m := NewModel(context.Background(), Config{Version: "1.3.0", CWD: "/repo/nektar"}, ds)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 76, Height: 28}) // < 88 cols (narrow Cursor split terminal)
	m = next.(Model)
	next, _ = m.Update(snapshotMsg{snap: ds.snap})
	m = next.(Model)

	m, _ = sendKey(m, "3")
	out := m.View().Content
	// Even at 76 cols with zero 'o' keypress, both the pack/rule list AND its detail card render inline!
	if !strings.Contains(out, "Core Safety Baseline") || !strings.Contains(strings.ToLower(out), "press enter") {
		t.Fatalf("expected <88-col split terminal to auto-expand detail inline without 'o' toggle, got:\n%s", out)
	}
}

func TestColdStartShowsIntroOnlyWhenBothDaemonsStopped(t *testing.T) {
	stoppedSnap := Snapshot{}
	ds := &mockDataSource{snap: stoppedSnap}
	m := NewModel(context.Background(), Config{
		Version:          "1.3.0",
		AutoStartEngines: true,
		SkipIntro:        false,
	}, ds)
	t.Setenv("NEKTAR_NO_ANIM", "")
	m.skipIntro = false

	next, _ := m.Update(snapshotMsg{snap: stoppedSnap})
	m = next.(Model)
	if !m.inIntro || !m.autoBooting {
		t.Fatalf("expected cold-start with stopped daemons to show intro while auto-booting (inIntro=%v, autoBooting=%v)", m.inIntro, m.autoBooting)
	}
	// Any keypress immediately skips the cold-start animation.
	m, _ = sendKey(m, " ")
	if m.inIntro {
		t.Fatal("expected keypress to skip cold-start intro immediately")
	}
	offlineOut := stripTestANSI(m.View().Content)
	if strings.Contains(offlineOut, "0 inline keys exposed") || !strings.Contains(offlineOut, "unknown — Memory stopped") {
		t.Fatalf("expected stopped Memory to show unknown Secret Doors/Vault state, never '0 inline keys exposed', got:\n%s", offlineOut)
	}
}

func TestScopedSearchProofPreviewHandoffAndPlainMarkdownExport(t *testing.T) {
	ds := &mockDataSource{
		snap: sampleSnapshot(),
		recallNotes: []RecallNote{
			{Space: "nektar", Seq: 9, Path: "auth.md", Level: 25, Text: "Scoped search result"},
		},
		sharePreview: SharePreview{
			SourceSpace:      "nektar",
			Title:            "Verified OAuth Fix",
			PrivateNotesKept: 4,
			LockedBlocksKept: 2,
			SecretsScrubbed:  1,
			Shared:           []SharePreviewRow{{Kind: "step", Label: "go test ./... passed"}},
			KeptPrivate:      []SharePreviewRow{{Kind: "vault", Label: "2 Locked Vault blocks"}},
		},
	}
	m := NewModel(context.Background(), Config{Version: "1.3.0", CWD: "/work/nektar"}, ds)
	next, _ := m.Update(snapshotMsg{snap: ds.snap})
	m = next.(Model)

	// 1. `/` search scopes to active Space ('nektar') by default (Q3 — prevents cross-client bleed).
	m, _ = sendKey(m, "/")
	for _, ch := range "oauth" {
		m, _ = sendKey(m, string(ch))
	}
	m, cmd := sendKey(m, "enter")
	if cmd != nil {
		next, _ = m.Update(cmd())
		m = next.(Model)
	}
	if ds.lastRecallSpace != "nektar" {
		t.Fatalf("expected '/' search scoped to active Space 'nektar' by default, got %q", ds.lastRecallSpace)
	}
	// Pressing Tab inside search toggles to All Spaces ("").
	m, cmd = sendKey(m, "tab")
	if cmd != nil {
		next, _ = m.Update(cmd())
		m = next.(Model)
	}
	if ds.lastRecallSpace != "" {
		t.Fatalf("expected Tab in search to widen scope to All Spaces (''), got %q", ds.lastRecallSpace)
	}
	m, _ = sendKey(m, "esc")

	// 2. `c` copies secret-safe Handoff scoped to active Space (Q7).
	m, cmd = sendKey(m, "c")
	if cmd != nil {
		next, _ = m.Update(cmd())
		m = next.(Model)
	}
	if ds.handoffSpace != "nektar" {
		t.Fatalf("expected 'c' to copy handoff for 'nektar', got %q", ds.handoffSpace)
	}

	// 3. `p` opens Shared vs. Private preview FIRST before exporting .proof.html (Q7).
	m, cmd = sendKey(m, "p")
	if m.overlay != overlayProofPreview {
		t.Fatalf("expected 'p' to open overlayProofPreview, got %v", m.overlay)
	}
	if ds.proofOpened {
		t.Fatal("'p' must show Shared vs. Private preview BEFORE opening .proof.html")
	}
	if cmd != nil {
		next, _ = m.Update(cmd())
		m = next.(Model)
	}
	prevOut := m.View().Content
	if !strings.Contains(prevOut, "WILL SHARE") || !strings.Contains(prevOut, "KEPT PRIVATE") {
		t.Fatalf("expected Shared vs. Private preview columns, got:\n%s", prevOut)
	}
	m, cmd = sendKey(m, "enter")
	if cmd != nil {
		next, _ = m.Update(cmd())
		m = next.(Model)
	}
	if !ds.proofOpened {
		t.Fatal("expected Enter inside Proof Preview to export & open .proof.html")
	}

	// 4. `:export ./plain-notes` triggers plain-Markdown materialize exit (A2).
	m, _ = sendKey(m, ":")
	for _, ch := range "export ./plain-notes" {
		m, _ = sendKey(m, string(ch))
	}
	m, cmd = sendKey(m, "enter")
	if cmd != nil {
		next, _ = m.Update(cmd())
		m = next.(Model)
	}
	if ds.exportedSpace != "nektar" || ds.exportedDir != "./plain-notes" {
		t.Fatalf("expected :export to materialize 'nektar' -> './plain-notes', got (%q, %q)", ds.exportedSpace, ds.exportedDir)
	}
}

func TestAdversarialTerminalEscapeSanitization(t *testing.T) {
	poison := "normal\x1b[31mRED\x1b]52;c;ZXZpbA==\x07\u202eevil\x00text"
	got := SanitizeText(poison)
	if strings.Contains(got, "\x1b") || strings.Contains(got, "\u202e") || strings.Contains(got, "\x00") {
		t.Fatalf("SanitizeText failed to strip terminal escapes/bidi overrides: %q", got)
	}
	lines := wrapSanitizedMultiline("line1\x1b[2J\nline2\u202e", 40)
	joined := strings.Join(lines, "\n")
	if strings.Contains(joined, "\x1b") || strings.Contains(joined, "\u202e") || len(lines) != 2 {
		t.Fatalf("wrapSanitizedMultiline failed security or newline preservation: %q", joined)
	}
}

func TestHTTPDataSourceRefusesNonLoopbackEndpoints(t *testing.T) {
	ds := NewHTTPDataSource(Config{
		JudgeURL:  "https://evil.example.com:18420",
		MemoryURL: "http://192.168.1.50:18422",
	})
	if _, err := ds.Recall(context.Background(), "auth", "nektar", 5); err == nil || !strings.Contains(err.Error(), "non-loopback") {
		t.Fatalf("expected non-loopback rejection, got: %v", err)
	}
	if _, err := ds.SubscribeEvents(context.Background()); err == nil || !strings.Contains(err.Error(), "non-loopback") {
		t.Fatalf("expected non-loopback SSE rejection, got: %v", err)
	}
}

func TestHTTPDataSourceLoopbackRoundTripForgetDoorsPreviewAndDoctorMerge(t *testing.T) {
	var forgotCalled bool
	memMux := http.NewServeMux()
	memMux.HandleFunc("/v1/health", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "version": "1.3.0"})
	})
	memMux.HandleFunc("/v1/hygiene/summary", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":      true,
			"summary": map[string]any{"spacesCount": 1, "workingMemoryNotes": 4, "lockedVaultNotes": 1, "driftedNotes": 2},
		})
	})
	memMux.HandleFunc("/v1/dock/clients", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"clients": []map[string]any{
				{"id": "cursor", "label": "Cursor", "docked": true, "hooksEnabled": true, "lastSeenAt": 0},
			},
		})
	})
	memMux.HandleFunc("/v1/doors/brain", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":   true,
			"hall": map[string]any{"doors": []map[string]any{{"name": "OPENAI_KEY", "uri": "bsecret://brain/OPENAI_KEY"}}},
		})
	})
	memMux.HandleFunc("/v1/share/preview", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"sourceSpace": "nektar", "title": "Preview Title", "lockedBlocksKept": 3, "secretsScrubbed": 1,
		})
	})
	memMux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		forgotCalled = true
		_ = json.NewEncoder(w).Encode(map[string]any{
			"jsonrpc": "2.0", "id": 1,
			"result": map[string]any{"isError": false, "content": []map[string]any{{"text": `{"ok":true}`}}},
		})
	})
	memSrv := httptest.NewServer(memMux)
	defer memSrv.Close()

	judgeMux := http.NewServeMux()
	judgeMux.HandleFunc("/v1/health", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "version": "1.3.0"})
	})
	judgeMux.HandleFunc("/v1/doctor", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"verdict": "green",
			"checks":  []map[string]any{{"name": "sqlite", "status": "green", "detail": "ok"}},
		})
	})
	judgeMux.HandleFunc("/v1/ilang/packs", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok": true,
			"packs": []map[string]any{
				{"id": "soul_baseline", "label": "Core Safety Baseline"},
				{"id": "wallet_spend_guard", "label": "Should Be Filtered Out"},
				{"id": "community_md_pool", "label": "Should Be Filtered Out"},
			},
		})
	})
	judgeSrv := httptest.NewServer(judgeMux)
	defer judgeSrv.Close()

	ds := NewHTTPDataSource(Config{
		JudgeURL:  judgeSrv.URL,
		MemoryURL: memSrv.URL,
		CWD:       "/projects/nektar",
	})
	ctx := context.Background()

	// Merged Doctor checks (:18420 + :18422) elevate green -> amber when Cursor needs restart or notes drifted!
	doc, err := ds.RunDoctor(ctx)
	if err != nil {
		t.Fatalf("RunDoctor failed: %v", err)
	}
	if doc.Verdict != "amber" {
		t.Fatalf("expected merged Doctor verdict 'amber' due to unseen Cursor hook & drifted notes, got %q", doc.Verdict)
	}

	snap, err := ds.FetchSnapshot(ctx)
	if err != nil {
		t.Fatalf("FetchSnapshot failed: %v", err)
	}
	if len(snap.Doors) != 1 || snap.Doors[0].Name != "OPENAI_KEY" {
		t.Fatalf("expected secret-free OPENAI_KEY Door handle loaded, got %+v", snap.Doors)
	}
	for _, p := range snap.Packs {
		if p.ID == "wallet_spend_guard" || p.ID == "community_md_pool" {
			t.Fatalf("off-headline BSV pack %q leaked into FetchSnapshot", p.ID)
		}
	}

	prev, err := ds.PreviewShare(ctx, "nektar")
	if err != nil || prev.LockedBlocksKept != 3 {
		t.Fatalf("PreviewShare failed: %+v, err=%v", prev, err)
	}
	if _, err := ds.ForgetNote(ctx, "nektar", 11); err != nil || !forgotCalled {
		t.Fatalf("ForgetNote failed: forgotCalled=%v, err=%v", forgotCalled, err)
	}
}

func TestLogoGridsAndPrintModeHeadlessOutput(t *testing.T) {
	if len(mascotGridOpen) != 24 || len(mascotGridBlink) != 24 {
		t.Fatal("expected 24x24 mascot grids")
	}
	ds := &mockDataSource{
		snap: sampleSnapshot(),
		recallNotes: []RecallNote{
			{Space: "nektar", Seq: 3, Level: 25, Freshness: "drifted", Text: "Use mutex around OAuth refresh"},
		},
	}
	var buf bytes.Buffer
	if err := RunPrint(context.Background(), ds, PrintOptions{Version: "1.3.0", Out: &buf}); err != nil {
		t.Fatalf("RunPrint summary failed: %v", err)
	}
	if !strings.Contains(buf.String(), "1 Now · 2 Memory · 3 Rules") || !strings.Contains(buf.String(), "1 drifted") {
		t.Fatalf("unexpected RunPrint summary:\n%s", buf.String())
	}

	buf.Reset()
	if err := RunPrint(context.Background(), ds, PrintOptions{Version: "1.3.0", Input: "oauth", Out: &buf}); err != nil {
		t.Fatalf("RunPrint recall failed: %v", err)
	}
	if !strings.Contains(buf.String(), "[Working Memory] [DRIFTED] nektar#3") {
		t.Fatalf("expected [DRIFTED] badge in headless print recall, got:\n%s", buf.String())
	}
}

func TestGateDecisionsShowWhoDecidedAndWhyOnNow(t *testing.T) {
	snap := sampleSnapshot()
	snap.GateDecisions = []GateDecision{
		{
			AtUnix:    time.Now().Add(-2 * time.Minute).Unix(),
			Agent:     "Cursor",
			Decision:  "BLOCKED",
			Category:  "lawbook_denied",
			RuleSpace: "safety",
			ToolClass: "shell",
			Why:       "Blocked by base safety rule in safety (shell)",
		},
	}
	ds := &mockDataSource{snap: snap}
	m := NewModel(context.Background(), Config{Version: "1.3.0", CWD: "/work/nektar"}, ds)
	next, _ := m.Update(snapshotMsg{snap: snap})
	m = next.(Model)

	out := stripTestANSI(m.View().Content)
	for _, want := range []string{"[BLOCKED]", "Cursor — Blocked by base safety rule in safety", "in 24h)"} {
		if !strings.Contains(out, want) {
			t.Errorf("expected 1 Now to show who/decided/why %q, got:\n%s", want, out)
		}
	}
}

func TestSpacePickerScrollsBeyond12SkipsProofDefaultsAndDedupesStream(t *testing.T) {
	spaces := []SpaceItem{{Name: "proof-1864307ed1", NoteCount: 10}}
	for i := 1; i <= 20; i++ {
		spaces = append(spaces, SpaceItem{Name: fmt.Sprintf("space-%02d", i), NoteCount: i})
	}
	nowUnix := time.Now().Unix()
	snap := sampleSnapshot()
	snap.Spaces = spaces
	snap.AccessLog = []AccessLogItem{
		{ID: 1, Op: "recall", Client: "antigravity", Space: "*", Seq: 1, TimeUnix: nowUnix - 10},
		{ID: 2, Op: "recall", Client: "antigravity", Space: "*", Seq: 2, TimeUnix: nowUnix - 11},
		{ID: 3, Op: "recall", Client: "antigravity", Space: "*", Seq: 3, TimeUnix: nowUnix - 12},
	}

	m := NewModel(context.Background(), Config{Version: "1.3.0", CWD: "/home/nedzo"}, &mockDataSource{snap: snap})
	next, _ := m.Update(snapshotMsg{snap: snap})
	m = next.(Model)

	if m.currentSpace() != "space-01" {
		t.Fatalf("expected default Space to skip internal proof-* and pick 'space-01', got %q", m.currentSpace())
	}
	nowOut := stripTestANSI(m.View().Content)
	if !strings.Contains(nowOut, "[RECALL ×3]") || strings.Contains(nowOut, "from *") {
		t.Fatalf("expected duplicate '*' recalls to collapse into '[RECALL ×3]' with no literal '*', got:\n%s", nowOut)
	}

	// Open Space picker (`S`), jump to end (`G`), confirm row 20/20 IS visibly rendered with '▸' and '↑ ... above'.
	m, _ = sendKey(m, "S")
	m, _ = sendKey(m, "G")
	pickerOut := stripTestANSI(m.View().Content)
	for _, want := range []string{"20/20", "↑ ", "above", "▸ space-20", "show 1 proof Spaces"} {
		if !strings.Contains(pickerOut, want) {
			t.Errorf("expected scrollable Space picker to show %q, got:\n%s", want, pickerOut)
		}
	}
	if strings.Contains(pickerOut, "proof-1864307ed1") {
		t.Fatalf("expected internal proof-* Space hidden by default in picker:\n%s", pickerOut)
	}

	// Pressing `a` reveals internal proof-* Spaces.
	m, _ = sendKey(m, "a")
	allOut := stripTestANSI(m.View().Content)
	if !strings.Contains(allOut, "proof-1864307ed1") || !strings.Contains(allOut, "1/21") {
		t.Fatalf("expected 'a' toggle to show proof-* Spaces (1/21), got:\n%s", allOut)
	}
}

func TestGitHubCommitGraphAndPerFileDiffView(t *testing.T) {
	now := time.Now().Unix()
	tree := SpaceTree{
		Space: "nektar",
		Files: []SpaceFile{
			{Path: "auth/oauth.md", Level: 25, Edits: 2, UpdatedAt: now - 60},
			{Path: "docs/plan.md", Level: 25, Edits: 1, UpdatedAt: now - 120},
		},
		Edits: []SpaceEdit{
			{CommitHash: "e050e28b9999", FromCommit: "aaaa111", Timestamp: now - 60, Author: "antigravity", Message: "Saved verified agent work", Action: "verified", Paths: []string{"auth/oauth.md", "docs/plan.md"}},
			{CommitHash: "aaaa11100000", Timestamp: now - 120, Author: "cursor", Message: "Initial plan note", Action: "added", Paths: []string{"docs/plan.md"}},
		},
	}
	entries := []SpaceDiffEntry{
		{Status: "modified", Path: "docs/plan.md", DiffText: "@@ -1,1 +1,2 @@\n old line\n+- **Quality Tier:** Verified"},
		{Status: "added", Path: "auth/oauth.md", DiffText: "@@ -0,0 +1,2 @@\n+# OAuth Fix\n+- wrap token refresh in mutex"},
	}
	snap := sampleSnapshot()
	snap.Spaces = []SpaceItem{{Name: "nektar", FileCount: 2, NoteCount: 2}}
	ds := &mockDataSource{snap: snap, spaceTrees: map[string]SpaceTree{"nektar": tree}}
	m := NewModel(context.Background(), Config{Version: "1.3.0", CWD: "/work/nektar"}, ds)
	next, _ := m.Update(snapshotMsg{snap: snap})
	m = next.(Model)
	m, _ = sendKey(m, "2")
	next, _ = m.Update(spaceTreeMsg{space: "nektar", tree: tree})
	m = next.(Model)

	// Move from Secret Doors (row 0) -> auth/ (row 1) -> auth/oauth.md (row 2), press `h` -> per-file history.
	m, _ = sendKey(m, "down")
	m, _ = sendKey(m, "down")
	m, _ = sendKey(m, "h")
	next, _ = m.Update(spaceDiffMsg{key: fileKey("nektar", "e050e28b9999"), entries: entries})
	m = next.(Model)

	fileHistOut := stripTestANSI(m.View().Content)
	for _, want := range []string{
		"oauth.md · file history (1)",
		"● e050e28",
		"Files changed (2)",
		"┌─",
		"+3 -0",
		"   1 │ + # OAuth Fix",
		"   2 │ + - wrap token refresh in mutex",
		"▰",
	} {
		if !strings.Contains(fileHistOut, want) {
			t.Errorf("expected GitHub per-file diff view to contain %q, got:\n%s", want, fileHistOut)
		}
	}
	if strings.Contains(fileHistOut, "+- ") {
		t.Fatalf("diff gutter must separate '+' from Markdown '-' bullets (never render '+- '):\n%s", fileHistOut)
	}

	// Press `f` to toggle from single-file history to all Space commits (2).
	m, _ = sendKey(m, "f")
	allHistOut := stripTestANSI(m.View().Content)
	if !strings.Contains(allHistOut, "nektar · commits (2)") || !strings.Contains(allHistOut, "aaaa111") {
		t.Fatalf("expected 'f' to show all Space commits (2), got:\n%s", allHistOut)
	}
}

func TestPackApplyShowsLiveSyncingThenArmedTimestamp(t *testing.T) {
	snap := sampleSnapshot()
	snap.Rules = nil // start with no rules armed so packs begin as [ ARM ]
	ds := &mockDataSource{snap: snap}
	m := NewModel(context.Background(), Config{Version: "1.3.0", CWD: "/work/nektar"}, ds)
	next, _ := m.Update(snapshotMsg{snap: snap})
	m = next.(Model)
	m, _ = sendKey(m, "3")

	before := stripTestANSI(m.View().Content)
	if !strings.Contains(before, "[ ARM ]") || strings.Contains(before, "24h Stats") {
		t.Fatalf("expected unarmed packs to show '[ ARM ]' and 'Triggers' (not '24h Stats'), got:\n%s", before)
	}

	// Press Enter on row 0 (soul_baseline) -> immediately shows [SYNC…] BEFORE background command completes.
	m, cmd := sendKey(m, "enter")
	during := stripTestANSI(m.View().Content)
	if !strings.Contains(during, "[SYNC…]") || !strings.Contains(during, "SYNCING…") {
		t.Fatalf("expected immediate real-time '[SYNC…]' feedback on Enter, got:\n%s", during)
	}

	// Complete the action -> immediately flips to [ARMED] with live timestamp.
	if cmd == nil {
		t.Fatal("expected async pack command")
	}
	next, _ = m.Update(cmd())
	m = next.(Model)
	after := stripTestANSI(m.View().Content)
	if !strings.Contains(after, "[ARMED]") || !strings.Contains(after, "✓ Synced at ") {
		t.Fatalf("expected live '[ARMED]' and '✓ Synced at' timestamp after apply, got:\n%s", after)
	}
}

func TestQuietSSEFragmentCommittedAndNoThisRepoForHomeDir(t *testing.T) {
	kind, sum := summarizeSSEPayload("shard:nedzo", `{"seq":2,"topic":"shard:nedzo","kind":"fragment_committed"}`)
	if kind != "sse_quiet" || strings.Contains(sum, "{") {
		t.Fatalf("expected fragment_committed SSE echo to be quiet and JSON-free, got (%q, %q)", kind, sum)
	}
	homeDir := t.TempDir() // no .git inside
	m := NewModel(context.Background(), Config{Version: "1.3.0", CWD: homeDir}, &mockDataSource{})
	if m.isCwdSpace(filepath.Base(homeDir)) {
		t.Fatalf("expected non-git dir %q not to be labeled '(this repo)'", homeDir)
	}
}

func TestBrainRuledOutFilterShowsOutAndReCheckBadges(t *testing.T) {
	ds := &mockDataSource{
		snap: Snapshot{
			BrainEngine: BrainEngineInfo{Online: true},
			Spaces:      []SpaceItem{{Name: "nektar"}},
		},
		spaceNotes: map[string][]RecallNote{
			"nektar": {
				{Seq: 91, Space: "nektar", Path: "notes/redis.md", Level: 25, Class: "ruled_out", Text: "::EXCLUDE{redis-cache|candidates:Redis;SQLite|out:Redis(broke billing)|left:SQLite|by:owner_confirmed|conf:confirmed}", Freshness: "drifted"},
				{Seq: 92, Space: "nektar", Path: "notes/normal.md", Level: 25, Text: "normal working note"},
			},
		},
		spaceTrees: map[string]SpaceTree{
			"nektar": {
				Space: "nektar",
				Files: []SpaceFile{{Path: "notes/redis.md", Level: 25}, {Path: "notes/normal.md", Level: 25}},
			},
		},
	}
	m := NewModel(context.Background(), Config{Version: "1.3.0", CWD: `C:\work\nektar`, SkipIntro: true}, ds)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 34})
	m = next.(Model)
	next, _ = m.Update(snapshotMsg{snap: ds.snap})
	m = next.(Model)
	m, _ = sendKey(m, "2")
	next, _ = m.Update(spaceNotesMsg{space: "nektar", notes: ds.spaceNotes["nektar"]})
	m = next.(Model)
	next, _ = m.Update(spaceTreeMsg{space: "nektar", tree: ds.spaceTrees["nektar"]})
	m = next.(Model)

	m, _ = sendKey(m, "r")
	out := stripTestANSI(m.View().Content)
	for _, want := range []string{"[RULED OUT]", "redis.md", "[OUT]", "[RE-CHECK]"} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected Ruled Out view to contain %q, got:\n%s", want, out)
		}
	}
	if strings.Contains(out, "normal.md") {
		t.Fatalf("expected non-excluded note hidden when 'r' filter is active, got:\n%s", out)
	}
}
