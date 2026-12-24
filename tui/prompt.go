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

// renderBottomDock renders the single-line calm cockpit footer plus any active confirmation
// or on-demand prompt bar (`/`, `:`, `n`, `t`).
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
	if m.confirmForget != nil {
		lines := []string{
			m.styles.badgeWarn.Render("! Forget " + SanitizeText(m.confirmForget.Label) + " from active recall?"),
			"  " + m.styles.muted.Render("Removes bad/stale note from AI search while preserving append-only audit history."),
			"  " + m.styles.keyHint.Render("[y]") + " " + m.styles.valueStrong.Render("Forget note") +
				"    " + m.styles.keyHint.Render("[n]") + " " + m.styles.muted.Render("Keep (Esc)"),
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
	sp := truncateEllipsis(m.currentSpace(), 22)
	switch m.inputMode {
	case inputCommand:
		prefix = m.styles.promptGlyph.Render(": ")
		placeholder = "Command (export, doctor, sync, backup, freeze, offline, test, handoff…)"
		hint = "Tab complete · Enter run · Esc cancel"
	case inputRemember:
		prefix = m.styles.badgeOK.Render("+ [" + sp + "] ")
		placeholder = "Save a private note (prefix @space to target another Space)…"
		hint = "Enter save · Esc cancel"
	case inputTestRule:
		prefix = m.styles.badgeWarn.Render("? [" + sp + "] ")
		placeholder = "Dry-run command or query (e.g. git push --force, rm -rf /tmp)…"
		hint = "Enter test live · Esc cancel"
	default:
		scope := sp
		if m.searchAllSpaces {
			scope = "All Spaces"
		}
		prefix = m.styles.promptGlyph.Render("/ [" + scope + "] ")
		placeholder = "Search Memory or paste nektarr1… to verify offline"
		hint = "Tab toggle Space/All · Enter search · Esc cancel"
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
	}

	leftParts := []string{
		modeStyle.Render("● "+string(mode)) + m.styles.subtle.Render(" (Shift+Tab)"),
	}
	if m.snap.BrainEngine.Online {
		total := m.snap.Hygiene.PublicNotes + m.snap.Hygiene.WorkingMemoryNotes + m.snap.Hygiene.LockedVaultNotes
		if m.snap.Hygiene.Available {
			notePart := fmt.Sprintf("Memory %d", total)
			if m.snap.Hygiene.DriftedNotes > 0 {
				notePart += fmt.Sprintf(" (%d drifted)", m.snap.Hygiene.DriftedNotes)
			}
			leftParts = append(leftParts, m.styles.value.Render(notePart))
		} else {
			leftParts = append(leftParts, m.styles.value.Render(fmt.Sprintf("Memory %d spaces", len(m.snap.Spaces))))
		}
	} else {
		leftParts = append(leftParts, m.styles.muted.Render("Memory idle"))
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
		right = m.styles.subtle.Render("1-3 views · / search · c handoff · p proof · q")
	}
	gap := max(width-lipgloss.Width(left)-lipgloss.Width(right)-2, 1)
	return m.styles.statusBar.Width(width).Render(left + strings.Repeat(" ", gap) + right)
}

func (m Model) contextualFooterHints() string {
	if m.autoBooting {
		return "starting engines… · 1-3 views · ? help · q quit"
	}
	switch m.activeTab {
	case TabBrain:
		if m.searchActive() {
			return "↑↓ result · Tab Space/All · Backspace forget · Enter open · Esc clear"
		}
		if m.brainHistory {
			return "↑↓ change · J/K scroll · h notes · Esc back · q quit"
		}
		return "↑↓ item · J/K scroll · Enter reveal · Backspace forget · S space · / search · q"
	case TabRules:
		return "↑↓ rule/pack · Enter arm pack · t test · m raw Mangle · Shift+Tab mode · q"
	default:
		if !m.snap.BrainEngine.Online && !m.snap.RulesEngine.Online {
			return "s start · 1-3 views · ? help · q quit"
		}
		return "1-3 views · ↑↓ stream · c handoff · p proof · n note · d doctor · / search · q"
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
	case TabNow:
		if row, ok := m.selectedNowRow(); ok {
			if row.Token != "" {
				return "receipt", row.Token
			}
			return row.Badge, row.Title + " — " + row.Detail
		}
	case TabBrain:
		return m.selectedBrainCopy()
	case TabRules:
		return m.selectedRulesCopy()
	}
	return "", ""
}
