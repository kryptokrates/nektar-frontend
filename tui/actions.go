package tui

import (
	"context"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
)

func (m Model) submitPrompt() (tea.Model, tea.Cmd) {
	mode := m.inputMode
	raw := strings.TrimSpace(m.prompt)
	m.closeInput()
	if mode == inputSellPrice {
		return m.submitSellPrice(raw)
	}
	if raw == "" {
		return m, nil
	}
	m.recordPromptHistory(raw)

	switch mode {
	case inputCommand:
		return m.executeSlashInput(raw)
	case inputRemember:
		return m.triggerRemember(raw)
	case inputTestRule:
		return m.triggerTestRule(raw)
	case inputTodo:
		return m.triggerAddTodo(raw)
	default:
		return m.executeSearchInput(raw)
	}
}

func (m Model) executeSearchInput(raw string) (tea.Model, tea.Cmd) {
	if strings.HasPrefix(raw, ":") || strings.HasPrefix(raw, "/") {
		return m.executeSlashInput(raw)
	}
	if strings.HasPrefix(raw, "nektarr1.") {
		m.activeTab = TabReceipts
		m.receiptsSec = 0
		m.paneFocus = focusMain
		m.setToast("Verifying receipt offline…", false)
		return m, m.runActionCmd("Verify", func(ctx context.Context) (string, error) {
			if m.ds == nil {
				return "", fmt.Errorf("data source unavailable")
			}
			return m.ds.VerifyToken(ctx, raw)
		}, false)
	}
	if note, ok := cutRememberPrefix(raw); ok {
		return m.triggerRemember(note)
	}

	m.activeTab = TabBrain
	m.paneFocus = focusMain
	m.searchLoading = true
	m.searchErr = ""
	m.searchQuery = raw
	m.searchResults = nil
	return m, m.recallCmd(raw, "")
}

func cutRememberPrefix(raw string) (string, bool) {
	low := strings.ToLower(raw)
	for _, pref := range []string{"remember:", "remember "} {
		if strings.HasPrefix(low, pref) {
			return strings.TrimSpace(raw[len(pref):]), true
		}
	}
	return "", false
}

func (m Model) executeSlashInput(raw string) (tea.Model, tea.Cmd) {
	body := strings.TrimSpace(strings.TrimLeft(raw, ":/"))
	head, arg, _ := strings.Cut(body, " ")
	head = strings.ToLower(strings.TrimSpace(head))
	arg = strings.TrimSpace(arg)

	if matches := MatchSlashCommands(head); len(matches) > 0 {
		sel := matches[clampInt(m.paletteIdx, 0, len(matches)-1)]
		if sel.Name != head {
			head = sel.Name
		}
	}
	return m.dispatchSlashCommand(head, arg)
}

func (m Model) dispatchSlashCommand(name, arg string) (tea.Model, tea.Cmd) {
	switch name {
	case "home", "pulse", "brain", "rules", "receipts", "proofs", "agents":
		m.switchTab(ParseTabName(name))
		return m, nil
	case "wallet", "earnings", "payments":
		if m.walletTabVisible() {
			m.switchTab(TabWallet)
		} else {
			m.setToast("Wallet is off (free mode) — fund a wallet or sell a Space to enable", false)
		}
		return m, nil
	case "activity", "history", "traces", "commits", "access":
		m.switchTab(TabReceipts)
		m.receiptsSec = 1
		return m, nil
	case "settings", "health":
		m.switchTab(TabAgents)
		m.agentsSec = 1
		return m, nil
	case "sessions", "spaces", "files":
		m.switchTab(TabBrain)
		m.brainHistory = false
		return m, m.maybeFetchBrain()
	case "changes", "edits":
		m.switchTab(TabBrain)
		m.brainHistory = true
		return m, m.maybeFetchBrain()
	case "packs":
		m.switchTab(TabRules)
		m.rulesSec = 1
		return m, nil
	case "mangle":
		m.switchTab(TabRules)
		m.showRawMangle = !m.showRawMangle
		return m, nil
	case "hubs":
		m.switchTab(TabAgents)
		m.agentsSec = 3
		return m, nil
	case "tui":
		m.altScreen = !m.altScreen
		if m.altScreen {
			m.setToast("Switched to Fullscreen renderer", false)
		} else {
			m.setToast("Switched to Inline scrollback renderer", false)
		}
		return m, nil
	case "help":
		m.showHelp = true
		return m, nil
	case "quit":
		return m, tea.Quit
	default:
		return m.dispatchSlashAction(name, arg)
	}
}

func (m Model) dispatchSlashAction(name, arg string) (tea.Model, tea.Cmd) {
	switch name {
	case "test":
		if arg == "" {
			m.activeTab = TabRules
			m.paneFocus = focusMain
			m.openInput(inputTestRule)
			return m, nil
		}
		return m.triggerTestRule(arg)
	case "remember":
		return m.triggerRemember(arg)
	case "undo":
		return m.triggerUndo()
	case "verify":
		return m.triggerVerifyToken(arg)
	case "proof":
		return m.triggerOpenProof()
	case "handoff":
		return m.triggerCopyHandoff()
	case "protect":
		return m.triggerApplyPack(arg)
	case "freeze":
		return m.triggerFreezeCommand(arg)
	case "sync":
		return m.triggerSyncNow()
	case "doctor":
		return m.triggerDoctor()
	case "backup":
		return m.triggerBackupNow()
	case "kill":
		m.confirmKill = true
		return m, nil
	case "approve":
		return m.triggerEscalationDecision(true)
	case "deny":
		return m.triggerEscalationDecision(false)
	case "up":
		return m.triggerStartEngines()
	case "refresh":
		m.refreshing = true
		m.setToast("Refreshing…", false)
		return m, m.fetchSnapshotCmd()
	default:
		m.setToast("Unknown command :"+name+" — press ? for shortcuts", true)
		return m, nil
	}
}

func (m *Model) recordPromptHistory(entry string) {
	if len(m.promptHistory) > 0 && m.promptHistory[0] == entry {
		return
	}
	m.promptHistory = append([]string{entry}, m.promptHistory...)
	if len(m.promptHistory) > maxPromptHistory {
		m.promptHistory = m.promptHistory[:maxPromptHistory]
	}
}

func (m *Model) stepPromptHistory(delta int) {
	if len(m.promptHistory) == 0 {
		return
	}
	next := m.historyIdx + delta
	if next < 0 {
		m.historyIdx = -1
		m.prompt = ""
		return
	}
	m.historyIdx = clampInt(next, 0, len(m.promptHistory)-1)
	m.prompt = m.promptHistory[m.historyIdx]
}

func (m Model) hasSidebar() bool {
	return m.activeTab != TabHome
}

func (m Model) stepVisibleTab(delta int) TabID {
	tabs := m.visibleTabs()
	if len(tabs) == 0 {
		return TabHome
	}
	cur := 0
	for i, t := range tabs {
		if t.ID == m.activeTab {
			cur = i
			break
		}
	}
	next := (cur + delta + len(tabs)) % len(tabs)
	return tabs[next].ID
}

func (m *Model) switchTab(id TabID) {
	m.activeTab = id
	m.paneFocus = focusMain
	m.expanded = false
	m.showFundAddr = false
	m.sealVault()
}

func (m Model) sidebarLen(tab TabID) int {
	switch tab {
	case TabBrain:
		return 1
	case TabRules:
		return 3 + len(m.snap.SpaceRuleBooks)
	case TabReceipts:
		return 2
	case TabWallet:
		return 4
	case TabAgents:
		return 4
	default:
		return 0
	}
}

func (m Model) activeSidebarIdx(tab TabID) int {
	switch tab {
	case TabRules:
		return m.rulesSec
	case TabReceipts:
		return m.receiptsSec
	case TabWallet:
		return m.walletSec
	case TabAgents:
		return m.agentsSec
	default:
		return 0
	}
}

func (m *Model) setSidebarIdx(tab TabID, idx int) {
	n := m.sidebarLen(tab)
	if n <= 0 {
		return
	}
	clamped := clampInt(idx, 0, n-1)
	switch tab {
	case TabRules:
		m.rulesSec = clamped
	case TabReceipts:
		m.receiptsSec = clamped
	case TabWallet:
		m.walletSec = clamped
	case TabAgents:
		m.agentsSec = clamped
	}
	m.cursors[tab] = 0
	m.expanded = false
}

func (m *Model) cycleSubView() {
	n := m.sidebarLen(m.activeTab)
	if n <= 0 {
		return
	}
	m.setSidebarIdx(m.activeTab, (m.activeSidebarIdx(m.activeTab)+1)%n)
}

func (m *Model) moveActiveCursor(delta int) {
	if m.hasSidebar() && m.paneFocus == focusSidebar {
		n := m.sidebarLen(m.activeTab)
		if n <= 0 {
			return
		}
		m.setSidebarIdx(m.activeTab, clampInt(m.activeSidebarIdx(m.activeTab)+delta, 0, n-1))
		return
	}
	n := m.activeListLen()
	if n <= 0 {
		m.cursors[m.activeTab] = 0
		return
	}
	m.cursors[m.activeTab] = clampInt(m.cursors[m.activeTab]+delta, 0, n-1)
}

func (m Model) selectedSpaceRuleBook() (*SpaceRuleBook, bool) {
	idx := m.rulesSec - 3
	if idx < 0 || idx >= len(m.snap.SpaceRuleBooks) {
		return nil, false
	}
	return &m.snap.SpaceRuleBooks[idx], true
}

func (m Model) activeRulesScopeLabel() (spaceArg, display string) {
	if book, ok := m.selectedSpaceRuleBook(); ok {
		return book.Space, "Project · " + book.Space
	}
	return "", "All Agents"
}

func (m Model) activeListLen() int {
	switch m.activeTab {
	case TabHome:
		return len(m.homeRows())
	case TabBrain:
		return len(m.snap.Spaces)
	case TabRules:
		switch m.rulesSec {
		case 0:
			return len(m.snap.Rules)
		case 1:
			return len(m.snap.Packs)
		case 2:
			return len(m.snap.Escalations)
		default:
			if book, ok := m.selectedSpaceRuleBook(); ok {
				return len(book.Rules)
			}
			return 0
		}
	case TabReceipts:
		if m.receiptsSec == 1 {
			return len(m.buildUnifiedActivityLog())
		}
		return len(m.snap.Receipts)
	case TabWallet:
		return m.walletListLen()
	case TabAgents:
		switch m.agentsSec {
		case 1:
			return len(m.snap.Doctor.Checks)
		case 2:
			return 0
		case 3:
			return len(m.snap.Hubs)
		default:
			return len(m.snap.Agents)
		}
	default:
		return 0
	}
}

func (m *Model) clampAllCursors() {
	m.rulesSec = clampInt(m.rulesSec, 0, max(m.sidebarLen(TabRules)-1, 0))
	m.receiptsSec = clampInt(m.receiptsSec, 0, max(m.sidebarLen(TabReceipts)-1, 0))
	m.walletSec = clampInt(m.walletSec, 0, max(m.sidebarLen(TabWallet)-1, 0))
	m.agentsSec = clampInt(m.agentsSec, 0, max(m.sidebarLen(TabAgents)-1, 0))
	if m.activeTab == TabWallet && !m.walletTabVisible() {
		m.activeTab = TabHome
	}

	savedTab := m.activeTab
	for _, tab := range dashboardTabs {
		m.activeTab = tab.ID
		n := m.activeListLen()
		if n <= 0 {
			m.cursors[tab.ID] = 0
		} else {
			m.cursors[tab.ID] = clampInt(m.cursors[tab.ID], 0, n-1)
		}
	}
	m.activeTab = savedTab
}

func (m Model) triggerTestRule(input string) (tea.Model, tea.Cmd) {
	if m.ds == nil {
		return m, nil
	}
	spaceArg, display := m.activeRulesScopeLabel()
	m.activeTab = TabRules
	m.paneFocus = focusMain
	m.ruleTestLoading = true
	m.setToast("Testing against "+display+"…", false)
	return m, m.testRuleCmd(spaceArg, input)
}

func (m Model) triggerRemember(text string) (tea.Model, tea.Cmd) {
	if m.ds == nil {
		return m, nil
	}
	if strings.TrimSpace(text) == "" {
		m.setToast("Press n or run :remember <note text>", true)
		return m, nil
	}
	space := m.rememberTargetSpace()
	m.setToast("Saving note to "+firstNonEmpty(space, "personal")+"…", false)
	return m, m.runActionCmd("Remember", func(ctx context.Context) (string, error) {
		return m.ds.Remember(ctx, space, text)
	}, true)
}

// rememberTargetSpace is the Space a quick note (`n`) lands in: the Space selected in Brain,
// otherwise "" (the daemon's default personal Space).
func (m Model) rememberTargetSpace() string {
	if m.activeTab == TabBrain {
		return m.selectedSpaceName()
	}
	return ""
}

func (m Model) triggerUndo() (tea.Model, tea.Cmd) {
	if m.ds == nil {
		return m, nil
	}
	if len(m.snap.UndoQueue) == 0 {
		m.setToast("Nothing inside the 5-minute undo window", false)
		return m, nil
	}
	captureID := m.snap.UndoQueue[0].ID
	m.setToast("Undoing latest auto-save…", false)
	return m, m.runActionCmd("Undo", func(ctx context.Context) (string, error) {
		return m.ds.Undo(ctx, captureID)
	}, true)
}

func (m Model) triggerSyncNow() (tea.Model, tea.Cmd) {
	if m.ds == nil {
		return m, nil
	}
	m.setToast("Syncing devices…", false)
	return m, m.runActionCmd("Sync", m.ds.SyncNow, true)
}

func (m Model) triggerDoctor() (tea.Model, tea.Cmd) {
	if m.ds == nil {
		return m, nil
	}
	m.activeTab = TabAgents
	m.agentsSec = 1
	m.paneFocus = focusMain
	m.setToast("Running diagnostics…", false)
	return m, m.runActionCmd("Doctor", func(ctx context.Context) (string, error) {
		doc, err := m.ds.RunDoctor(ctx)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("Doctor: %s (%d checks)", strings.ToUpper(doc.Verdict), len(doc.Checks)), nil
	}, true)
}

func (m Model) triggerOpenProof() (tea.Model, tea.Cmd) {
	if m.ds == nil {
		return m, nil
	}
	m.setToast("Exporting & opening HTML receipt…", false)
	return m, m.runActionCmd("Receipt", m.ds.OpenProofCard, false)
}

func (m Model) triggerCopyHandoff() (tea.Model, tea.Cmd) {
	if m.ds == nil {
		return m, nil
	}
	m.setToast("Building secret-safe handoff packet…", false)
	return m, m.runActionCmd("Handoff", m.ds.CopyHandoff, false)
}

func (m Model) triggerApplyPack(packID string) (tea.Model, tea.Cmd) {
	if m.ds == nil {
		return m, nil
	}
	id := firstNonEmpty(packID, "soul_baseline")
	m.setToast("Arming rule pack "+id+"…", false)
	return m, m.runActionCmd("Protect", func(ctx context.Context) (string, error) {
		return m.ds.ApplyPack(ctx, id)
	}, true)
}

func (m Model) triggerFreezeCommand(arg string) (tea.Model, tea.Cmd) {
	if m.ds == nil {
		return m, nil
	}
	if strings.EqualFold(arg, "off") || strings.EqualFold(arg, "clear") {
		m.snap.ActiveMode = ModeGuardrail
		return m, m.runActionCmd("Mode", func(ctx context.Context) (string, error) {
			return m.ds.SetMode(ctx, ModeGuardrail, "")
		}, true)
	}
	m.snap.ActiveMode = ModeFreeze
	return m, m.runActionCmd("Mode", func(ctx context.Context) (string, error) {
		return m.ds.SetMode(ctx, ModeFreeze, arg)
	}, true)
}

func (m Model) triggerCycleRuleMode() (tea.Model, tea.Cmd) {
	next := NextRuleMode(m.activeMode())
	m.snap.ActiveMode = next
	if m.ds == nil {
		m.setToast("Mode: "+string(next), false)
		return m, nil
	}
	return m, m.runActionCmd("Mode", func(ctx context.Context) (string, error) {
		return m.ds.SetMode(ctx, next, "")
	}, true)
}

func (m Model) triggerVerifyToken(explicit string) (tea.Model, tea.Cmd) {
	if m.ds == nil {
		return m, nil
	}
	tok := strings.TrimSpace(explicit)
	if tok == "" && len(m.snap.Receipts) > 0 {
		idx := clampInt(m.cursors[TabReceipts], 0, len(m.snap.Receipts)-1)
		tok = strings.TrimSpace(m.snap.Receipts[idx].Token)
	}
	if tok == "" {
		m.setToast("Select a receipt with a nektarr1.* token or press / to paste one", false)
		return m, nil
	}
	m.setToast("Verifying receipt offline…", false)
	return m, m.runActionCmd("Verify", func(ctx context.Context) (string, error) {
		return m.ds.VerifyToken(ctx, tok)
	}, false)
}

func (m Model) triggerBackupNow() (tea.Model, tea.Cmd) {
	if m.ds == nil {
		return m, nil
	}
	m.setToast("Running encrypted backup…", false)
	return m, m.runActionCmd("Backup", m.ds.BackupNow, true)
}

func (m Model) triggerToggleKillSwitch() (tea.Model, tea.Cmd) {
	if m.ds == nil {
		return m, nil
	}
	next := !m.snap.RulesEngine.KillSwitch
	return m, m.runActionCmd("Kill Switch", func(ctx context.Context) (string, error) {
		return m.ds.SetKillSwitch(ctx, next)
	}, true)
}

func (m Model) triggerStartEngines() (tea.Model, tea.Cmd) {
	if m.ds == nil {
		return m, nil
	}
	m.setToast("Starting local Brain & Rules engines…", false)
	return m, m.runActionCmd("Up", m.ds.StartEngines, true)
}

func (m Model) triggerConnectAgent(agentID string) (tea.Model, tea.Cmd) {
	if m.ds == nil {
		return m, nil
	}
	label := firstNonEmpty(agentID, "AI agents")
	m.setToast("Connecting & protecting "+label+"…", false)
	return m, m.runActionCmd("Setup", func(ctx context.Context) (string, error) {
		return m.ds.ConnectAgent(ctx, agentID)
	}, true)
}

func (m Model) triggerEscalationDecision(approve bool) (tea.Model, tea.Cmd) {
	if m.ds == nil || len(m.snap.Escalations) == 0 {
		return m, nil
	}
	idx := 0
	if m.activeTab == TabRules && m.rulesSec == 2 {
		idx = clampInt(m.cursors[TabRules], 0, len(m.snap.Escalations)-1)
	}
	esc := m.snap.Escalations[idx]
	label := "Deny"
	if approve {
		label = "Allow"
	}
	return m, m.runActionCmd(label, func(ctx context.Context) (string, error) {
		return m.ds.DecideEscalation(ctx, esc.ID, approve)
	}, true)
}

func (m Model) triggerCopySelected() (tea.Model, tea.Cmd) {
	label, payload := m.selectedCopyPayload()
	if payload == "" {
		m.setToast("Nothing selected to copy", false)
		return m, nil
	}
	return m, m.runActionCmd("Copy", func(ctx context.Context) (string, error) {
		if err := CopyToClipboard(ctx, payload); err != nil {
			return "", err
		}
		return fmt.Sprintf("Copied %s (%d chars)", label, len(payload)), nil
	}, false)
}
