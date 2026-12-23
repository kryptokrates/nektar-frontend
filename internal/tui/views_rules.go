package tui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
)

func (m Model) renderRulesTab(width, height int) string {
	innerW := max(width-4, 52)
	top := m.renderRulesHeader(innerW)
	listH := max(height-3, 5)

	var body string
	switch m.rulesSubView {
	case 1:
		body = m.renderRulesPacksAndTriggers(innerW, listH)
	case 2:
		body = m.renderRulesEscalations(innerW, listH)
	default:
		body = m.renderRulesList(innerW, listH)
	}
	return lipgloss.NewStyle().Padding(0, 2).Render(top + "\n\n" + body)
}

func (m Model) renderRulesHeader(width int) string {
	labels := []string{"Active", "Packs & Triggers"}
	if len(m.snap.Escalations) > 0 {
		labels = append(labels, fmt.Sprintf("Escalations (%d)", len(m.snap.Escalations)))
	}
	pills := make([]string, 0, len(labels))
	for i, lbl := range labels {
		if i == m.rulesSubView {
			pills = append(pills, m.styles.badgeWarn.Render("● "+lbl))
		} else {
			pills = append(pills, m.styles.muted.Render("○ "+lbl))
		}
	}
	mangleTag := m.styles.subtle.Render("plain")
	if m.showRawMangle {
		mangleTag = m.styles.badgeInfo.Render("raw Mangle")
	}
	rootStr := firstNonEmpty(truncateEllipsis(m.snap.PolicyRoot, 12), "default")
	left := strings.Join(pills, "  ")
	right := mangleTag + m.styles.subtle.Render(" · "+SanitizeText(m.snap.RulesSpace)+" · "+rootStr+" · /mangle")
	gap := max(width-lipgloss.Width(left)-lipgloss.Width(right), 2)
	return left + strings.Repeat(" ", gap) + right
}

func (m Model) renderRulesList(width, maxHeight int) string {
	lines := []string{m.styles.sectionTitle.Render(fmt.Sprintf("Active Rules (%d)", len(m.snap.Rules)))}
	if len(m.snap.Rules) == 0 {
		lines = append(lines,
			m.styles.muted.Render("  No active custom rules yet."),
			m.styles.value.Render("  Arm baseline rules : ")+m.styles.keyHint.Render("/protect"),
			m.styles.value.Render("  Browse rule packs  : ")+m.styles.keyHint.Render("/packs")+m.styles.subtle.Render(" or Ctrl+V"),
		)
		return strings.Join(lines, "\n")
	}

	cur := clampInt(m.cursors[TabRules], 0, len(m.snap.Rules)-1)
	maxRows := max(maxHeight-2, 3)
	if m.expanded {
		maxRows = max(maxRows-5, 2)
	}
	start := max(cur-maxRows+1, 0)
	end := min(start+maxRows, len(m.snap.Rules))

	for i := start; i < end; i++ {
		r := m.snap.Rules[i]
		text := truncateEllipsis(r.PlainSentence, max(width-14, 20))
		if m.showRawMangle && r.RawClause != "" {
			text = truncateEllipsis(r.RawClause, max(width-14, 20))
		}
		row := fmt.Sprintf("%s %s", m.renderRuleBadge(r.Badge), text)
		if i == cur {
			lines = append(lines, m.styles.rowSelected.Render("▸ "+row))
		} else {
			lines = append(lines, m.styles.rowNormal.Render("  "+row))
		}
	}

	if !m.expanded {
		return strings.Join(lines, "\n")
	}
	r := m.snap.Rules[cur]
	detailLines := []string{
		m.styles.sectionTitle.Render("Rule · " + SanitizeText(r.Scope)),
		m.styles.label.Render("Plain  ") + m.styles.valueStrong.Render(truncateEllipsis(r.PlainSentence, max(width-14, 20))),
	}
	if r.RawClause != "" {
		detailLines = append(detailLines, m.styles.label.Render("Mangle ")+m.styles.muted.Render(truncateEllipsis(r.RawClause, max(width-14, 20))))
	}
	return strings.Join(lines, "\n") + "\n\n" + m.styles.gutterAccent.Width(width).Render(strings.Join(detailLines, "\n"))
}

func (m Model) renderRuleBadge(badge string) string {
	switch badge {
	case "[BLOCK]":
		return m.styles.badgeBad.Render("[BLOCK]")
	case "[ALLOW]":
		return m.styles.badgeOK.Render("[ALLOW]")
	case "[GATE]":
		return m.styles.badgeWarn.Render("[GATE] ")
	default:
		return m.styles.badgeInfo.Render("[RULE] ")
	}
}

func (m Model) renderRulesPacksAndTriggers(_, maxHeight int) string {
	trigLines := m.renderTriggerLines()
	packLines := []string{"", m.styles.sectionTitle.Render(fmt.Sprintf("Built-in Rule Packs (%d)", len(m.snap.Packs))) + m.styles.subtle.Render("  (arm via /protect <id>)")}
	if len(m.snap.Packs) == 0 {
		packLines = append(packLines, m.styles.muted.Render("  No built-in packs found."))
	} else {
		cur := clampInt(m.cursors[TabRules], 0, len(m.snap.Packs)-1)
		maxRows := max(maxHeight-len(trigLines)-3, 3)
		start := max(cur-maxRows+1, 0)
		end := min(start+maxRows, len(m.snap.Packs))
		for i := start; i < end; i++ {
			p := m.snap.Packs[i]
			row := fmt.Sprintf("%-20s %-26s %s",
				truncateEllipsis(p.ID, 20),
				truncateEllipsis(p.Label, 26),
				m.styles.keyHint.Render("/protect "+p.ID),
			)
			if i == cur {
				packLines = append(packLines, m.styles.rowSelected.Render("▸ "+row))
			} else {
				packLines = append(packLines, m.styles.rowNormal.Render("  "+row))
			}
		}
	}
	return strings.Join(append(trigLines, packLines...), "\n")
}

func (m Model) renderTriggerLines() []string {
	lines := []string{m.styles.sectionTitle.Render("Gate Triggers") + m.styles.subtle.Render("  (zero raw commands or secrets logged)")}
	if len(m.snap.Triggers) == 0 {
		lines = append(lines, m.styles.muted.Render("  No triggers recorded yet."))
		return lines
	}
	var totalAllow, totalBlock int64
	for _, c := range m.snap.Triggers {
		totalAllow += c.Allowed
		totalBlock += c.Blocked
	}
	lines = append(lines,
		"  "+m.styles.badgeOK.Render(fmt.Sprintf("%d allowed", totalAllow))+
			m.styles.muted.Render(" · ")+
			m.styles.badgeBad.Render(fmt.Sprintf("%d blocked", totalBlock)),
	)
	for i := 0; i < min(len(m.snap.Triggers), 4); i++ {
		c := m.snap.Triggers[i]
		lines = append(lines, fmt.Sprintf("  %-26s  %s  %s",
			truncateEllipsis(c.Category, 26),
			m.styles.badgeOK.Render(fmt.Sprintf("allow=%-4d", c.Allowed)),
			m.styles.badgeBad.Render(fmt.Sprintf("block=%d", c.Blocked)),
		))
	}
	return lines
}

func (m Model) renderRulesEscalations(width, maxHeight int) string {
	lines := []string{m.styles.sectionTitle.Render(fmt.Sprintf("Pending Escalations (%d)", len(m.snap.Escalations)))}
	if len(m.snap.Escalations) == 0 {
		lines = append(lines, m.styles.badgeOK.Render("  ✓ No pending escalations."))
		return strings.Join(lines, "\n")
	}
	cur := clampInt(m.cursors[TabRules], 0, len(m.snap.Escalations)-1)
	maxRows := max(maxHeight-3, 3)
	for i := 0; i < min(len(m.snap.Escalations), maxRows); i++ {
		e := m.snap.Escalations[i]
		row := fmt.Sprintf("%-14s %-14s %s",
			truncateEllipsis(e.ID, 14),
			truncateEllipsis(firstNonEmpty(e.Space, "default"), 14),
			truncateEllipsis(firstNonEmpty(e.Summary, e.Action), max(width-38, 16)),
		)
		if i == cur {
			lines = append(lines, m.styles.rowSelected.Render("▸ "+row))
		} else {
			lines = append(lines, m.styles.rowNormal.Render("  "+row))
		}
	}
	lines = append(lines, "", m.styles.subtle.Render("  Press 1 to allow or 2 to deny (when prompt is empty), or /approve · /deny"))
	return strings.Join(lines, "\n")
}
