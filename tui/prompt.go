package tui

import (
	"fmt"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
)

func (m Model) paletteOpen() bool {
	return m.inputMode == inputCommand
}

func (m Model) activeSlashMatches() []SlashCommand {
	if !m.paletteOpen() {
		return nil
	}
	return MatchSlashCommands(m.prompt)
}

// renderBottomDock renders the clean cockpit footer:
// no permanent prompt box — only active alerts/toasts, an on-demand overlay when `/` `:` `n` `t`
// is triggered, and the single persistent status line.
func (m Model) renderBottomDock(width int) string {
	var parts []string

	if banner := m.renderInlineConfirmation(width); banner != "" {
		parts = append(parts, m.styles.renderHairline(width), banner)
	}

	if m.toastText != "" {
		toast := m.styles.toastOK.Render("  ✓ " + m.toastText)
		if m.toastIsErr {
			toast = m.styles.toastErr.Render("  ✗ " + m.toastText)
		}
		parts = append(parts, toast)
	} else if m.lastErr != "" {
		parts = append(parts, m.styles.toastErr.Render("  ! "+truncateEllipsis(m.lastErr, max(width-6, 20))))
	} else if m.escArmed && time.Since(m.lastEscAt) < 700*time.Millisecond {
		parts = append(parts, "  "+m.styles.badgeWarn.Render("Press Esc again to undo latest auto-save"))
	}

	if m.inputMode != inputNone {
		parts = append(parts, m.styles.renderHairline(width), m.renderInputOverlayLine(width))
		if pal := m.renderSlashPalette(width); pal != "" {
			parts = append(parts, pal)
		}
	}

	parts = append(parts, m.renderStatusLine(width))
	return lipgloss.JoinVertical(lipgloss.Left, parts...)
}

func (m Model) renderInlineConfirmation(width int) string {
	if m.confirmKill {
		action := "Engage emergency Kill Switch?"
		if m.snap.RulesEngine.KillSwitch {
			action = "Clear emergency Kill Switch?"
		}
		lines := []string{
			m.styles.badgeBad.Render("! " + action),
			"  " + m.styles.keyHint.Render("[y]") + " " + m.styles.valueStrong.Render("Confirm") +
				"    " + m.styles.keyHint.Render("[n]") + " " + m.styles.muted.Render("Cancel (Esc)"),
		}
		return lipgloss.NewStyle().Padding(0, 1).Render(
			m.styles.gutterAccent.Width(max(width-4, 40)).Render(strings.Join(lines, "\n")),
		)
	}
	if sell := m.renderSellConfirmation(); sell != "" {
		return lipgloss.NewStyle().Padding(0, 1).Render(
			m.styles.gutterAccent.Width(max(width-4, 40)).Render(sell),
		)
	}

	if len(m.snap.Escalations) == 0 {
		return ""
	}
	esc := m.snap.Escalations[0]
	summary := truncateEllipsis(firstNonEmpty(esc.Summary, esc.Action, esc.ID), max(width-24, 20))
	badge := m.styles.badgeWarn.Render(fmt.Sprintf("! Approval required (%d)", len(m.snap.Escalations)))
	spaceTag := m.styles.muted.Render("[" + firstNonEmpty(SanitizeText(esc.Space), "default") + "]")
	choices := "  " + m.styles.keyHint.Render("[a]") + " " + m.styles.valueStrong.Render("Allow once") +
		"    " + m.styles.keyHint.Render("[x]") + " " + m.styles.value.Render("Deny (log signed DENIED receipt)")
	lines := []string{
		fmt.Sprintf("%s %s %s", badge, spaceTag, m.styles.valueStrong.Render(summary)),
		choices,
	}
	return lipgloss.NewStyle().Padding(0, 1).Render(
		m.styles.gutterAccent.Width(max(width-4, 40)).Render(strings.Join(lines, "\n")),
	)
}

func (m Model) renderInputOverlayLine(width int) string {
	var prefix, placeholder, hint string
	switch m.inputMode {
	case inputCommand:
		prefix = m.styles.promptGlyph.Render(": ")
		placeholder = "Command (test, sync, doctor, backup, protect, proof, tui, kill…)"
		hint = "Tab complete · Enter run · Esc cancel"
	case inputRemember:
		prefix = m.styles.badgeOK.Render("+ [" + truncateEllipsis(firstNonEmpty(m.rememberTargetSpace(), "personal"), 24) + "] ")
		placeholder = "Save a private note into this Space…"
		hint = "Enter save · Esc cancel"
	case inputTestRule:
		_, scopeLabel := m.activeRulesScopeLabel()
		prefix = m.styles.badgeWarn.Render("? [" + truncateEllipsis(scopeLabel, 20) + "] ")
		placeholder = "Test command or query (e.g. git push --force, rm -rf /tmp)…"
		hint = "Enter test live · Esc cancel"
	case inputTodo:
		space, _ := parseTodoInput(m.prompt, m.todoTargetSpace())
		prefix = m.styles.badgeOK.Render("☐ [" + truncateEllipsis(space, 24) + "] ")
		placeholder = "New todo… (start with @space to put it elsewhere)"
		hint = "Enter add · Esc cancel"
	case inputSellPrice:
		prefix = m.styles.badgeOK.Render("$ [" + truncateEllipsis(m.sellPriceSpace, 24) + "] ")
		placeholder = fmt.Sprintf("Price per answer in sats (default %d, %s)…", defaultSellPriceSats, plural(m.sellPricePubCount, "Public note"))
		hint = "Enter continue · Esc cancel"
	default:
		prefix = m.styles.promptGlyph.Render("/ ")
		placeholder = "Search Brain or paste nektarr1… to verify"
		hint = "Enter search · Esc cancel"
	}
	cursor := m.styles.brandTitle.Render("▌")

	if m.prompt != "" {
		line := " " + prefix + m.styles.valueStrong.Render(m.prompt) + cursor
		if m.searchLoading {
			line += "  " + m.styles.badgeWarn.Render("searching…")
		} else if m.ruleTestLoading {
			line += "  " + m.styles.badgeWarn.Render("testing…")
		}
		return line
	}

	left := " " + prefix + cursor + " " + m.styles.subtle.Render(placeholder)
	right := m.styles.subtle.Render(hint)
	if lipgloss.Width(left)+lipgloss.Width(right)+3 <= width {
		gap := max(width-lipgloss.Width(left)-lipgloss.Width(right)-1, 1)
		return left + strings.Repeat(" ", gap) + right
	}
	return " " + prefix + cursor + " " + m.styles.subtle.Render("Esc cancel")
}

func (m Model) renderSlashPalette(width int) string {
	matches := m.activeSlashMatches()
	if len(matches) == 0 {
		if m.paletteOpen() {
			return "   " + m.styles.subtle.Render("No matching commands — press Esc to cancel")
		}
		return ""
	}
	maxShown := min(len(matches), 6)
	cur := clampInt(m.paletteIdx, 0, len(matches)-1)
	start := max(cur-maxShown+1, 0)
	end := min(start+maxShown, len(matches))

	lines := make([]string, 0, end-start)
	for i := start; i < end; i++ {
		c := matches[i]
		row := fmt.Sprintf("%-20s %s", truncateEllipsis(c.Usage, 20), truncateEllipsis(c.Description, max(width-28, 16)))
		if i == cur {
			lines = append(lines, "  "+m.styles.rowSelected.Render("▸ "+row))
		} else {
			lines = append(lines, "  "+m.styles.muted.Render("  "+row))
		}
	}
	return strings.Join(lines, "\n")
}

func (m Model) renderStatusLine(width int) string {
	mode := m.activeMode()
	modeStyle := m.styles.badgeOK
	switch mode {
	case ModeStrict:
		modeStyle = m.styles.badgeInfo
	case ModeFreeze:
		modeStyle = m.styles.badgeWarn
	case ModeOffline:
		modeStyle = m.styles.badgeBad
	}

	leftParts := []string{
		modeStyle.Render("● "+string(mode)) + m.styles.subtle.Render(" (Shift+Tab)"),
	}
	if m.snap.BrainEngine.Online {
		total := m.snap.Hygiene.PublicNotes + m.snap.Hygiene.WorkingMemoryNotes + m.snap.Hygiene.LockedVaultNotes
		if m.snap.Hygiene.Available {
			leftParts = append(leftParts, m.styles.value.Render(fmt.Sprintf("Brain %d", total)))
		} else {
			leftParts = append(leftParts, m.styles.value.Render(fmt.Sprintf("Brain %d spaces", len(m.snap.Spaces))))
		}
	} else {
		leftParts = append(leftParts, m.styles.muted.Render("Brain idle"))
	}
	switch {
	case len(m.snap.ArmedRules) > 0:
		leftParts = append(leftParts, m.styles.badgeOK.Render("Rules ARMED"))
	case m.snap.RulesEngine.Online:
		leftParts = append(leftParts, m.styles.value.Render(fmt.Sprintf("Rules %d", len(m.snap.Rules))))
	default:
		leftParts = append(leftParts, m.styles.muted.Render("Rules idle"))
	}
	if len(m.snap.UndoQueue) > 0 {
		leftParts = append(leftParts, m.styles.badgeWarn.Render("Undo "+formatCountdown(m.snap.UndoQueue[0].RemainingSec)))
	}
	if n := len(m.visibleAlerts()); n > 0 {
		leftParts = append(leftParts, m.styles.badgeBad.Render("! "+plural(n, "alert")))
	}

	left := strings.Join(leftParts, m.styles.subtle.Render(" · "))
	right := m.styles.subtle.Render(m.contextualFooterHints())
	if lipgloss.Width(left)+lipgloss.Width(right)+4 > width {
		right = m.styles.subtle.Render("Tab/1-5 · ←→ · / · t · q")
	}
	gap := max(width-lipgloss.Width(left)-lipgloss.Width(right)-2, 1)
	return m.styles.statusBar.Width(width).Render(left + strings.Repeat(" ", gap) + right)
}

func (m Model) contextualFooterHints() string {
	if m.autoBooting {
		return "starting engines… · Tab/1-5 tabs · ? help · q quit"
	}
	switch m.activeTab {
	case TabBrain:
		switch {
		case m.paneFocus == focusSidebar:
			return "Tab next tab · ↑↓ space · → files · n note · $ sell · q quit"
		case m.searchActive():
			return "↑↓ result · Enter open · Esc clear · q quit"
		case m.brainHistory:
			return "↑↓ change · h files · y copy · Esc back · q quit"
		}
		return "← spaces · → open · Enter reveal · h history · n note · $ sell · q quit"
	case TabRules:
		if m.paneFocus == focusSidebar {
			return "Tab next tab · ↑↓ scope · → list · t test · q quit"
		}
		if m.rulesSec == 1 {
			return "Tab next tab · Enter arm · ← scopes · t test · q quit"
		}
		return "Tab next tab · ← scopes · t test · m raw · q quit"
	case TabReceipts:
		return "Tab next tab · ←→ pane · p export HTML · / verify · y copy · q quit"
	case TabWallet:
		if m.walletSec == 1 && len(m.snap.Wallet.Selling) > 0 {
			return "Tab next tab · ←→ pane · $ stop · f fund address · q quit"
		}
		return "Tab next tab · ←→ pane · f fund address · y copy · read-only · q quit"
	case TabAgents:
		if m.agentsSec == 0 {
			return "Tab next tab · ←→ pane · Enter connect · d health · q quit"
		}
		return "Tab next tab · ←→ pane · d health · :sync · q quit"
	default:
		if !m.snap.BrainEngine.Online && !m.snap.RulesEngine.Online {
			return "s start · Tab/1-5 tabs · ? help · q quit"
		}
		return "Tab/1-5 tabs · ↑↓ select · Enter open · x done/dismiss · + todo · q quit"
	}
}

func (m Model) activeMode() RuleMode {
	if m.snap.ActiveMode != "" {
		return m.snap.ActiveMode
	}
	return ModeGuardrail
}

// selectedCopyPayload returns the untruncated text or receipt token for `y` clipboard copy.
func (m Model) selectedCopyPayload() (label, payload string) {
	switch m.activeTab {
	case TabHome:
		if row, ok := m.selectedHomeRow(); ok {
			if row.Todo != nil {
				return "todo", row.Todo.Text
			}
			return "alert", row.Alert.Title + " — " + row.Alert.Detail
		}
	case TabBrain:
		return m.selectedBrainCopy()
	case TabRules:
		return m.selectedRulesCopy()
	case TabReceipts:
		return m.selectedReceiptsCopy()
	case TabWallet:
		if m.showFundAddr && m.snap.Wallet.FundAddress != "" {
			return "funding address", m.snap.Wallet.FundAddress
		}
		items := m.snap.Wallet.Payments
		if m.walletSec == 2 {
			items = m.filteredPayments(PaymentDirOut)
		}
		if len(items) > 0 {
			p := items[clampInt(m.cursors[TabWallet], 0, len(items)-1)]
			return "txid", firstNonEmpty(p.TxID, formatSats(p.Sats))
		}
		return "", ""
	case TabAgents:
		return m.selectedAgentsCopy()
	}
	return "", ""
}

func (m Model) selectedBrainCopy() (string, string) {
	switch {
	case m.paneFocus == focusSidebar:
		if name := m.selectedSpaceName(); name != "" {
			return "space", name
		}
	case m.searchActive():
		if len(m.searchResults) > 0 {
			return "memory note", m.searchResults[clampInt(m.searchCursor, 0, len(m.searchResults)-1)].Text
		}
	case m.brainHistory:
		if e, ok := m.selectedEdit(); ok {
			return "change", e.Message + "\n" + strings.Join(e.Paths, "\n")
		}
	default:
		row, ok := m.selectedTreeRow()
		if !ok || row.IsFacts {
			return "", ""
		}
		key := fileKey(m.selectedSpaceName(), row.Path)
		if row.File.Level >= 80 {
			if m.revealKey == key && m.revealText != "" {
				return "Locked Vault file", m.revealText
			}
			return "path", row.Path
		}
		if text, ok := m.fileCache[key]; ok && !row.IsDir {
			return "file", text
		}
		return "path", row.Path
	}
	return "", ""
}

func (m Model) selectedRulesCopy() (string, string) {
	switch m.rulesSec {
	case 0:
		if len(m.snap.Rules) > 0 {
			r := m.snap.Rules[clampInt(m.cursors[TabRules], 0, len(m.snap.Rules)-1)]
			return "rule", firstNonEmpty(r.RawClause, r.PlainSentence)
		}
	case 1:
		if len(m.snap.Packs) > 0 {
			p := m.snap.Packs[clampInt(m.cursors[TabRules], 0, len(m.snap.Packs)-1)]
			return "pack command", p.Hint
		}
	case 2:
		if len(m.snap.Escalations) > 0 {
			e := m.snap.Escalations[clampInt(m.cursors[TabRules], 0, len(m.snap.Escalations)-1)]
			return "escalation", firstNonEmpty(e.Summary, e.Action, e.ID)
		}
	default:
		if book, ok := m.selectedSpaceRuleBook(); ok && len(book.Rules) > 0 {
			r := book.Rules[clampInt(m.cursors[TabRules], 0, len(book.Rules)-1)]
			return "space rule", firstNonEmpty(r.RawClause, r.PlainSentence)
		}
	}
	return "", ""
}

func (m Model) selectedReceiptsCopy() (string, string) {
	if m.receiptsSec == 1 {
		entries := m.buildUnifiedActivityLog()
		if len(entries) > 0 {
			e := entries[clampInt(m.cursors[TabReceipts], 0, len(entries)-1)]
			return e.CopyLabel, e.CopyValue
		}
		return "", ""
	}
	if len(m.snap.Receipts) > 0 {
		r := m.snap.Receipts[clampInt(m.cursors[TabReceipts], 0, len(m.snap.Receipts)-1)]
		return "receipt", firstNonEmpty(r.Token, r.PostStateRoot, r.ID)
	}
	return "", ""
}

func (m Model) selectedAgentsCopy() (string, string) {
	switch m.agentsSec {
	case 1:
		if len(m.snap.Doctor.Checks) > 0 {
			c := m.snap.Doctor.Checks[clampInt(m.cursors[TabAgents], 0, len(m.snap.Doctor.Checks)-1)]
			return "health check", c.Name + ": " + c.Detail
		}
	case 3:
		if len(m.snap.Hubs) > 0 {
			return "hub URL", m.snap.Hubs[clampInt(m.cursors[TabAgents], 0, len(m.snap.Hubs)-1)].URL
		}
	default:
		if len(m.snap.Agents) > 0 {
			a := m.snap.Agents[clampInt(m.cursors[TabAgents], 0, len(m.snap.Agents)-1)]
			return "agent", "nektar setup " + a.ID
		}
	}
	return "", ""
}
