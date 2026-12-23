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
// no permanent prompt box — only active alerts/toasts, an on-demand overlay when `/` `:` `n`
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
		placeholder = "Command (up, sync, doctor, backup, protect, proof, tui, kill…)"
		hint = "Tab complete · Enter run · Esc cancel"
	case inputRemember:
		prefix = m.styles.badgeOK.Render("+ ")
		placeholder = "Save private note into encrypted local Brain…"
		hint = "Enter save · Esc cancel"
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

	left := strings.Join(leftParts, m.styles.subtle.Render(" · "))
	right := m.styles.subtle.Render(m.contextualFooterHints())
	if lipgloss.Width(left)+lipgloss.Width(right)+4 > width {
		right = m.styles.subtle.Render("1-7 · / · : · ? · q")
	}
	gap := max(width-lipgloss.Width(left)-lipgloss.Width(right)-2, 1)
	return m.styles.statusBar.Width(width).Render(left + strings.Repeat(" ", gap) + right)
}

func (m Model) contextualFooterHints() string {
	if m.autoBooting {
		return "starting engines… · 1-7 views · ? help · q quit"
	}
	switch m.activeTab {
	case TabBrain:
		return "v view · / search · n remember · y copy · q quit"
	case TabRules:
		if m.rulesSubView == 1 {
			return "Enter turn on · v rules · Shift+Tab mode · q quit"
		}
		return "v packs · m raw · Shift+Tab mode · y copy · q quit"
	case TabReceipts:
		return "p proof · v cards · / verify · y copy · q quit"
	case TabHistory:
		return "v switch · y copy · / search · ? help · q quit"
	case TabAgents:
		return "Enter connect/update · r refresh · 1-7 views · q quit"
	case TabSettings:
		return "d doctor · v hubs · :sync · t inline · q quit"
	default:
		if !m.snap.BrainEngine.Online && !m.snap.RulesEngine.Online {
			return "s start · 1-7 views · ? help · q quit"
		}
		return "1-7 views · / search · : cmd · ? help · q quit"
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
	case TabBrain:
		return m.selectedBrainCopy()
	case TabRules:
		if m.rulesSubView == 0 && len(m.snap.Rules) > 0 {
			r := m.snap.Rules[clampInt(m.cursors[TabRules], 0, len(m.snap.Rules)-1)]
			return "rule", firstNonEmpty(r.RawClause, r.PlainSentence)
		}
		if m.rulesSubView == 1 && len(m.snap.Packs) > 0 {
			p := m.snap.Packs[clampInt(m.cursors[TabRules], 0, len(m.snap.Packs)-1)]
			return "pack command", p.Hint
		}
	case TabReceipts:
		if len(m.snap.Receipts) > 0 && m.receiptsSubView == 0 {
			r := m.snap.Receipts[clampInt(m.cursors[TabReceipts], 0, len(m.snap.Receipts)-1)]
			return "receipt", firstNonEmpty(r.Token, r.PostStateRoot, r.ID)
		}
	case TabHistory:
		return m.selectedHistoryCopy()
	case TabPulse:
		if len(m.events) > 0 {
			ev := m.events[clampInt(m.cursors[TabPulse], 0, len(m.events)-1)]
			return "event", ev.Topic + ": " + ev.Summary
		}
	case TabAgents:
		if len(m.snap.Agents) > 0 {
			a := m.snap.Agents[clampInt(m.cursors[TabAgents], 0, len(m.snap.Agents)-1)]
			return "agent", "nektar setup " + a.ID
		}
	case TabSettings:
		if m.settingsSubView == 1 && len(m.snap.Hubs) > 0 {
			return "hub URL", m.snap.Hubs[clampInt(m.cursors[TabSettings], 0, len(m.snap.Hubs)-1)].URL
		}
		if len(m.snap.Doctor.Checks) > 0 {
			c := m.snap.Doctor.Checks[clampInt(m.cursors[TabSettings], 0, len(m.snap.Doctor.Checks)-1)]
			return "check", c.Name + ": " + c.Detail
		}
	}
	return "", ""
}

func (m Model) selectedBrainCopy() (string, string) {
	switch m.brainSubView {
	case 1:
		if len(m.snap.Spaces) > 0 {
			return "space", m.snap.Spaces[clampInt(m.cursors[TabBrain], 0, len(m.snap.Spaces)-1)].Name
		}
	case 2:
		if len(m.searchResults) > 0 {
			return "memory note", m.searchResults[clampInt(m.cursors[TabBrain], 0, len(m.searchResults)-1)].Text
		}
	default:
		if len(m.snap.Sessions) > 0 {
			s := m.snap.Sessions[clampInt(m.cursors[TabBrain], 0, len(m.snap.Sessions)-1)]
			return "session", firstNonEmpty(s.OutcomeSummary, s.PromptGoal, s.SessionID)
		}
	}
	return "", ""
}

func (m Model) selectedHistoryCopy() (string, string) {
	switch m.historySubView {
	case 1:
		if len(m.snap.Commits) > 0 {
			return "commit hash", m.snap.Commits[clampInt(m.cursors[TabHistory], 0, len(m.snap.Commits)-1)].CommitHash
		}
	case 2:
		if len(m.snap.AccessLog) > 0 {
			a := m.snap.AccessLog[clampInt(m.cursors[TabHistory], 0, len(m.snap.AccessLog)-1)]
			return "access receipt", firstNonEmpty(a.Receipt, a.Client+" "+a.Op+" "+a.Space)
		}
	default:
		if len(m.snap.Traces) > 0 {
			tr := m.snap.Traces[clampInt(m.cursors[TabHistory], 0, len(m.snap.Traces)-1)]
			return "trace digest", firstNonEmpty(tr.OutputDigest, tr.ID)
		}
	}
	return "", ""
}
