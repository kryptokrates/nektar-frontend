package tui

import (
	"context"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

func (m Model) handleKeyPress(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	keyStr := msg.String()
	if m.inIntro {
		if keyStr == "ctrl+c" {
			return m, tea.Quit
		}
		m.inIntro = false
		return m, nil
	}
	if m.overlay != overlayNone {
		return m.handleOverlayKey(keyStr)
	}
	if m.confirmKill {
		return m.handleKillConfirmKey(keyStr)
	}
	if m.confirmForget != nil {
		return m.handleForgetConfirmKey(keyStr)
	}
	if m.inputMode != inputNone {
		return m.handleInputOverlayKey(msg)
	}
	if keyStr != "esc" {
		m.escArmed = false
	}
	return m.handleCockpitKey(keyStr)
}

func (m Model) handleOverlayKey(keyStr string) (tea.Model, tea.Cmd) {
	if keyStr == "ctrl+c" {
		return m, tea.Quit
	}
	switch m.overlay {
	case overlaySpacePicker:
		spaces := m.pickerSpaces()
		n := len(spaces)
		switch keyStr {
		case "esc", "q", "S":
			m.overlay = overlayNone
			return m, nil
		case "a":
			m.pickerShowAll = !m.pickerShowAll
			m.pickerCursor = 0
			return m, nil
		case "up", "k":
			if n > 0 {
				m.pickerCursor = clampInt(m.pickerCursor-1, 0, n-1)
			}
			return m, nil
		case "down", "j":
			if n > 0 {
				m.pickerCursor = clampInt(m.pickerCursor+1, 0, n-1)
			}
			return m, nil
		case "pgup", "ctrl+u":
			if n > 0 {
				m.pickerCursor = clampInt(m.pickerCursor-10, 0, n-1)
			}
			return m, nil
		case "pgdown", "ctrl+d":
			if n > 0 {
				m.pickerCursor = clampInt(m.pickerCursor+10, 0, n-1)
			}
			return m, nil
		case "home", "g":
			m.pickerCursor = 0
			return m, nil
		case "end", "G":
			if n > 0 {
				m.pickerCursor = n - 1
			}
			return m, nil
		case "enter":
			if n > 0 {
				sel := spaces[clampInt(m.pickerCursor, 0, n-1)].Name
				m.selectSpace(sel)
			}
			m.overlay = overlayNone
			return m, m.maybeFetchBrain()
		}
		return m, nil

	case overlayProofPreview:
		switch keyStr {
		case "esc", "q", "p":
			m.overlay = overlayNone
			return m, nil
		case "enter":
			m.overlay = overlayNone
			return m.triggerExportProofHTML()
		case "y", "ctrl+y":
			m.overlay = overlayNone
			return m.triggerCopyPRProof()
		}
		return m, nil

	case overlayDoctor:
		switch keyStr {
		case "esc", "q", "d", "enter":
			m.overlay = overlayNone
			return m, nil
		case "s":
			return m.triggerSyncNow()
		case "b":
			return m.triggerBackupNow()
		case "r":
			return m.triggerDoctor()
		}
		return m, nil

	default:
		if keyStr == "esc" || keyStr == "enter" || keyStr == "q" || keyStr == "?" {
			m.overlay = overlayNone
		}
		return m, nil
	}
}

func (m Model) handleKillConfirmKey(keyStr string) (tea.Model, tea.Cmd) {
	switch keyStr {
	case "1", "y", "enter":
		m.confirmKill = false
		return m.triggerToggleKillSwitch()
	case "2", "n", "esc":
		m.confirmKill = false
		m.setToast("Kill switch unchanged", false)
		return m, nil
	case "ctrl+c":
		return m, tea.Quit
	default:
		return m, nil
	}
}

func (m Model) handleForgetConfirmKey(keyStr string) (tea.Model, tea.Cmd) {
	switch keyStr {
	case "1", "y", "enter":
		tgt := *m.confirmForget
		m.confirmForget = nil
		if m.ds == nil {
			return m, nil
		}
		m.setToast("Forgetting "+tgt.Label+"…", false)
		return m, m.runActionCmd("Forget", func(ctx context.Context) (string, error) {
			return m.ds.ForgetNote(ctx, tgt.Space, tgt.Seq)
		}, true)
	case "2", "n", "esc":
		m.confirmForget = nil
		m.setToast("Kept note unchanged", false)
		return m, nil
	case "ctrl+c":
		return m, tea.Quit
	default:
		return m, nil
	}
}

func (m Model) handleInputOverlayKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	keyStr := msg.String()
	switch keyStr {
	case "esc", "ctrl+c":
		m.closeInput()
		return m, nil
	case "enter":
		return m.submitPrompt()
	case "tab":
		switch m.inputMode {
		case inputCommand:
			m.autocompleteCommand()
		case inputSearch:
			m.searchAllSpaces = !m.searchAllSpaces
		}
		return m, nil
	case "up", "ctrl+p":
		if m.inputMode == inputCommand {
			m.stepCommandPalette(-1)
		} else {
			m.stepPromptHistory(1)
		}
		return m, nil
	case "down", "ctrl+n":
		if m.inputMode == inputCommand {
			m.stepCommandPalette(1)
		} else {
			m.stepPromptHistory(-1)
		}
		return m, nil
	case "backspace", "ctrl+h":
		runes := []rune(m.prompt)
		if len(runes) > 0 {
			m.prompt = string(runes[:len(runes)-1])
			m.paletteIdx = 0
		}
		return m, nil
	case "ctrl+u":
		m.prompt = ""
		m.paletteIdx = 0
		return m, nil
	default:
		if text := msg.Key().Text; text != "" && len(m.prompt) < 240 {
			m.prompt += SanitizeInput(text)
			m.paletteIdx = 0
		}
		return m, nil
	}
}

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
	case inputTestRule:
		return m.triggerTestRule(raw)
	default:
		return m.executeSearchInput(raw)
	}
}

func (m Model) executeSearchInput(raw string) (tea.Model, tea.Cmd) {
	if strings.HasPrefix(raw, ":") || strings.HasPrefix(raw, "/") {
		return m.executeSlashInput(raw)
	}
	if strings.HasPrefix(raw, "nektarr1.") {
		return m.triggerVerifyToken(raw)
	}
	if note, ok := cutRememberPrefix(raw); ok {
		return m.triggerRemember(note)
	}

	m.activeTab = TabBrain
	m.searchLoading = true
	m.searchErr = ""
	m.searchQuery = raw
	m.searchResults = nil
	scopeSpace := m.currentSpace()
	if m.searchAllSpaces {
		scopeSpace = ""
	}
	return m, m.recallCmd(raw, scopeSpace)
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
	case "now", "home", "pulse", "activity":
		m.switchTab(TabNow)
		return m, nil
	case "brain", "memory", "notes", "files":
		m.switchTab(TabBrain)
		m.brainHistory = false
		return m, m.maybeFetchBrain()
	case "changes", "edits":
		m.switchTab(TabBrain)
		m.brainHistory = true
		return m, m.maybeFetchBrain()
	case "rules", "shield", "packs":
		m.switchTab(TabRules)
		return m, nil
	case "space", "spaces", "switch":
		if arg != "" {
			m.selectSpace(arg)
			m.switchTab(TabBrain)
			return m, m.maybeFetchBrain()
		}
		return m.openSpacePicker()
	case "mangle":
		m.showRawMangle = !m.showRawMangle
		return m, nil
	case "inline", "tui":
		m.altScreen = !m.altScreen
		if m.altScreen {
			m.setToast("Switched to Fullscreen renderer", false)
		} else {
			m.setToast("Switched to Inline scrollback renderer", false)
		}
		return m, nil
	case "help":
		m.overlay = overlayHelp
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
			m.openInput(inputTestRule)
			return m, nil
		}
		return m.triggerTestRule(arg)
	case "remember":
		return m.triggerRemember(arg)
	case "forget":
		return m.promptForgetSelected()
	case "undo":
		return m.triggerUndo()
	case "verify":
		return m.triggerVerifyToken(arg)
	case "proof":
		return m.triggerOpenProofPreview()
	case "handoff":
		return m.triggerCopyHandoff()
	case "export":
		return m.triggerExportMarkdown(arg)
	case "protect":
		return m.triggerApplyPack(arg)
	case "freeze":
		return m.triggerFreezeCommand(arg)
	case "unfreeze":
		return m.triggerFreezeCommand("off")
	case "offline":
		return m.triggerOfflineMode(true)
	case "online":
		return m.triggerOfflineMode(false)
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
		m.resetBrainCaches()
		m.setToast("Refreshing…", false)
		return m, tea.Batch(m.fetchSnapshotCmd(), m.maybeFetchForTab())
	default:
		m.setToast("Unknown command :"+name+" — press ? for shortcuts", true)
		return m, nil
	}
}

func (m Model) handleCockpitKey(keyStr string) (tea.Model, tea.Cmd) {
	if m.activeTab == TabBrain {
		if next, cmd, handled := m.handleBrainKey(keyStr); handled {
			return next, cmd
		}
	}
	if m.activeTab == TabNow {
		if next, cmd, handled := m.handleNowKey(keyStr); handled {
			return next, cmd
		}
	}
	switch keyStr {
	case "q", "ctrl+c", "ctrl+d":
		return m, tea.Quit
	case "?":
		m.overlay = overlayHelp
		return m, nil
	case "/":
		m.openInput(inputSearch)
		return m, nil
	case ":":
		m.openInput(inputCommand)
		return m, nil
	case "n":
		m.openInput(inputRemember)
		return m, nil
	case "S":
		return m.openSpacePicker()
	case "t":
		m.activeTab = TabRules
		m.openInput(inputTestRule)
		return m, nil
	case "1", "2", "3", "alt+1", "alt+2", "alt+3":
		idx := int(keyStr[len(keyStr)-1] - '1')
		if idx >= 0 && idx < len(dashboardTabs) {
			m.switchTab(dashboardTabs[idx].ID)
		}
		return m, m.maybeFetchForTab()
	case "tab", "]", "ctrl+right":
		m.switchTab(m.stepTab(1))
		return m, m.maybeFetchForTab()
	case "[", "ctrl+left":
		m.switchTab(m.stepTab(-1))
		return m, m.maybeFetchForTab()
	case "up", "k":
		m.moveActiveCursor(-1)
		return m, nil
	case "down", "j":
		m.moveActiveCursor(1)
		return m, nil
	case "enter":
		return m.handleEnterKey()
	default:
		return m.handleCockpitActionKey(keyStr)
	}
}

func (m Model) handleEnterKey() (tea.Model, tea.Cmd) {
	if m.activeTab == TabRules {
		rows := m.rulesRows()
		if len(rows) > 0 {
			sel := rows[clampInt(m.cursors[TabRules], 0, len(rows)-1)]
			if sel.Pack != nil {
				return m.triggerApplyPack(sel.Pack.ID)
			}
		}
	}
	return m, nil
}

func (m Model) handleCockpitActionKey(keyStr string) (tea.Model, tea.Cmd) {
	switch keyStr {
	case "shift+tab":
		return m.triggerCycleRuleMode()
	case "u":
		return m.triggerUndo()
	case "s":
		return m.triggerStartEngines()
	case "c":
		return m.triggerCopyHandoff()
	case "p":
		return m.triggerOpenProofPreview()
	case "d":
		return m.triggerDoctor()
	case "y", "ctrl+y":
		return m.triggerCopySelected()
	case "r", "ctrl+r":
		m.refreshing = true
		m.resetBrainCaches()
		m.setToast("Refreshing…", false)
		return m, tea.Batch(m.fetchSnapshotCmd(), m.maybeFetchForTab())
	case "i":
		m.altScreen = !m.altScreen
		if m.altScreen {
			m.setToast("Switched to Fullscreen renderer", false)
		} else {
			m.setToast("Switched to Inline scrollback renderer", false)
		}
		return m, nil
	case "m":
		m.showRawMangle = !m.showRawMangle
		return m, nil
	case "a":
		if len(m.snap.Escalations) > 0 {
			return m.triggerEscalationDecision(true)
		}
		return m, nil
	case "x", "backspace":
		if len(m.snap.Escalations) > 0 && keyStr == "x" {
			return m.triggerEscalationDecision(false)
		}
		return m.promptForgetSelected()
	case "esc":
		return m.handleEscapeKey()
	case "ctrl+l":
		return m, tea.ClearScreen
	default:
		return m, nil
	}
}

func (m *Model) selectSpace(name string) {
	clean := strings.TrimSpace(name)
	if clean == "" {
		return
	}
	for _, sp := range m.snap.Spaces {
		if normalizeSpaceKey(sp.Name) == normalizeSpaceKey(clean) {
			clean = sp.Name
			break
		}
	}
	m.activeSpace = clean
	m.spacePinned = true
	m.treeCursor = 0
	m.historyCursor = 0
	m.historyPath, m.historyPathIsDir = "", false
	m.readerScroll = 0
	m.sealVault()
}

func (m Model) pickerSpaces() []SpaceItem {
	if m.pickerShowAll {
		return m.snap.Spaces
	}
	var out []SpaceItem
	for _, sp := range m.snap.Spaces {
		if !isInternalProofSpace(sp.Name) {
			out = append(out, sp)
		}
	}
	if len(out) == 0 {
		return m.snap.Spaces
	}
	return out
}

func (m Model) openSpacePicker() (tea.Model, tea.Cmd) {
	if len(m.snap.Spaces) == 0 {
		m.setToast("Only Space '"+m.currentSpace()+"' exists so far — press n to save notes", false)
		return m, nil
	}
	m.pickerCursor = 0
	cur := m.currentSpace()
	spaces := m.pickerSpaces()
	for i, sp := range spaces {
		if normalizeSpaceKey(sp.Name) == normalizeSpaceKey(cur) {
			m.pickerCursor = i
			break
		}
	}
	m.overlay = overlaySpacePicker
	return m, nil
}

func (m Model) stepTab(delta int) TabID {
	cur := 0
	for i, t := range dashboardTabs {
		if t.ID == m.activeTab {
			cur = i
			break
		}
	}
	next := (cur + delta + len(dashboardTabs)) % len(dashboardTabs)
	return dashboardTabs[next].ID
}

func (m *Model) switchTab(id TabID) {
	m.activeTab = id
	m.overlay = overlayNone
	m.readerScroll = 0
	m.sealVault()
}

func (m *Model) moveActiveCursor(delta int) {
	n := m.activeListLen()
	if n <= 0 {
		m.cursors[m.activeTab] = 0
		return
	}
	m.cursors[m.activeTab] = clampInt(m.cursors[m.activeTab]+delta, 0, n-1)
}

func (m Model) activeListLen() int {
	switch m.activeTab {
	case TabNow:
		return len(m.nowRows())
	case TabBrain:
		return len(m.brainRows())
	case TabRules:
		return len(m.rulesRows())
	default:
		return 0
	}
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

func (m *Model) openInput(mode inputMode) {
	m.inputMode = mode
	m.prompt = ""
	m.paletteIdx = 0
	m.historyIdx = -1
	m.escArmed = false
}

func (m *Model) closeInput() {
	m.inputMode = inputNone
	m.prompt = ""
	m.paletteIdx = 0
	m.historyIdx = -1
}

func (m *Model) autocompleteCommand() {
	matches := m.activeSlashMatches()
	if len(matches) == 0 {
		return
	}
	sel := matches[clampInt(m.paletteIdx, 0, len(matches)-1)]
	m.prompt = sel.Name
	if strings.Contains(sel.Usage, "<") || strings.Contains(sel.Usage, "[") {
		m.prompt += " "
	}
	m.paletteIdx = 0
}

func (m *Model) stepCommandPalette(delta int) {
	matches := m.activeSlashMatches()
	if len(matches) == 0 {
		m.paletteIdx = 0
		return
	}
	m.paletteIdx = clampInt(m.paletteIdx+delta, 0, len(matches)-1)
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

func (m Model) handleEscapeKey() (tea.Model, tea.Cmd) {
	if m.activeTab == TabRules && m.lastRuleTest != nil {
		m.lastRuleTest = nil
		m.escArmed = false
		return m, nil
	}
	now := time.Now()
	if m.escArmed && now.Sub(m.lastEscAt) <= doubleEscWindow {
		m.escArmed = false
		return m.triggerUndo()
	}
	m.escArmed = true
	m.lastEscAt = now
	return m, nil
}
