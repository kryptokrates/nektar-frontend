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
	if raw == "" {
		return m, nil
	}
	m.recordPromptHistory(raw)

	switch mode {
	case inputCommand:
		return m.executeSlashInput(raw)
	case inputRemember:
		return m.triggerRemember(raw)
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
	m.brainSubView = 2
	m.searchLoading = true
	m.searchErr = ""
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

	// If user pressed Enter with fuzzy filter active (e.g. `syn`), resolve selected match.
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
	case "pulse", "brain", "rules", "receipts", "history", "agents", "settings":
		m.switchTab(ParseTabName(name))
		return m, nil
	case "sessions":
		m.switchTab(TabBrain)
		m.brainSubView = 0
		return m, nil
	case "spaces":
		m.switchTab(TabBrain)
		m.brainSubView = 1
		return m, nil
	case "packs":
		m.switchTab(TabRules)
		m.rulesSubView = 1
		return m, nil
	case "mangle":
		m.switchTab(TabRules)
		m.showRawMangle = !m.showRawMangle
		return m, nil
	case "commits":
		m.switchTab(TabHistory)
		m.historySubView = 1
		return m, nil
	case "access":
		m.switchTab(TabHistory)
		m.historySubView = 2
		return m, nil
	case "hubs":
		m.switchTab(TabSettings)
		m.settingsSubView = 1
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

func (m *Model) switchTab(id TabID) {
	m.activeTab = id
	m.expanded = false
}

func (m *Model) cycleSubView() {
	m.expanded = false
	switch m.activeTab {
	case TabBrain:
		mod := 2
		if len(m.searchResults) > 0 {
			mod = 3
		}
		m.brainSubView = (m.brainSubView + 1) % mod
	case TabRules:
		mod := 2
		if len(m.snap.Escalations) > 0 {
			mod = 3
		}
		m.rulesSubView = (m.rulesSubView + 1) % mod
	case TabReceipts:
		m.receiptsSubView = (m.receiptsSubView + 1) % 2
	case TabHistory:
		m.historySubView = (m.historySubView + 1) % 3
	case TabSettings:
		m.settingsSubView = (m.settingsSubView + 1) % 2
	}
	m.cursors[m.activeTab] = 0
}

func (m Model) activeListLen() int {
	switch m.activeTab {
	case TabPulse:
		return len(m.events)
	case TabBrain:
		return m.brainListLen()
	case TabRules:
		return m.rulesListLen()
	case TabReceipts:
		if m.receiptsSubView == 1 {
			return len(m.verifiedSessions())
		}
		return len(m.snap.Receipts)
	case TabHistory:
		return m.historyListLen()
	case TabAgents:
		return len(m.snap.Agents)
	case TabSettings:
		if m.settingsSubView == 1 {
			return len(m.snap.Hubs)
		}
		return len(m.snap.Doctor.Checks)
	default:
		return 0
	}
}

func (m Model) brainListLen() int {
	switch m.brainSubView {
	case 1:
		return len(m.snap.Spaces)
	case 2:
		return len(m.searchResults)
	default:
		return len(m.snap.Sessions)
	}
}

func (m Model) rulesListLen() int {
	switch m.rulesSubView {
	case 1:
		return len(m.snap.Packs)
	case 2:
		return len(m.snap.Escalations)
	default:
		return len(m.snap.Rules)
	}
}

func (m Model) historyListLen() int {
	switch m.historySubView {
	case 1:
		return len(m.snap.Commits)
	case 2:
		return len(m.snap.AccessLog)
	default:
		return len(m.snap.Traces)
	}
}

func (m Model) verifiedSessions() []SessionItem {
	var out []SessionItem
	for _, s := range m.snap.Sessions {
		if len(s.VerificationRuns) > 0 {
			out = append(out, s)
		}
	}
	return out
}

func (m *Model) moveCursor(delta int) {
	n := m.activeListLen()
	if n <= 0 {
		m.cursors[m.activeTab] = 0
		return
	}
	m.cursors[m.activeTab] = clampInt(m.cursors[m.activeTab]+delta, 0, n-1)
}

func (m *Model) clampAllCursors() {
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

func (m Model) triggerRemember(text string) (tea.Model, tea.Cmd) {
	if m.ds == nil {
		return m, nil
	}
	if strings.TrimSpace(text) == "" {
		m.setToast("Press n or run :remember <note text>", true)
		return m, nil
	}
	m.setToast("Saving note to Brain…", false)
	return m, m.runActionCmd("Remember", func(ctx context.Context) (string, error) {
		return m.ds.Remember(ctx, "", text)
	}, true)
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
	m.activeTab = TabSettings
	m.settingsSubView = 0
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
	m.setToast("Opening latest Proof Card…", false)
	return m, m.runActionCmd("Proof", m.ds.OpenProofCard, false)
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
	if m.activeTab == TabRules && m.rulesSubView == 2 {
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
