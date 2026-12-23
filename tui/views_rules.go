package tui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
)

func (m Model) renderRulesTab(width, height int) string {
	innerW := max(width-4, 52)
	top := m.renderRulesHeader(innerW)
	banner := m.renderRulesModeBanner(innerW)
	listH := max(height-5, 5)

	var body string
	switch m.rulesSubView {
	case 1:
		body = m.renderRulesPacksAndTriggers(innerW, listH)
	case 2:
		body = m.renderRulesEscalations(innerW, listH)
	default:
		body = m.renderRulesList(innerW, listH)
	}
	return lipgloss.NewStyle().Padding(0, 2).Render(top + "\n" + banner + "\n\n" + body)
}

func (m Model) renderRulesHeader(width int) string {
	labels := []string{"What's Blocked", "Packs & Stats"}
	if len(m.snap.Escalations) > 0 {
		labels = append(labels, fmt.Sprintf("Waiting (%d)", len(m.snap.Escalations)))
	}
	pills := make([]string, 0, len(labels))
	for i, lbl := range labels {
		if i == m.rulesSubView {
			pills = append(pills, m.styles.badgeWarn.Render("● "+lbl))
		} else {
			pills = append(pills, m.styles.muted.Render("○ "+lbl))
		}
	}
	left := strings.Join(pills, "  ")
	right := m.styles.subtle.Render("v switch · Enter explain · m raw")
	if m.showRawMangle {
		rootStr := firstNonEmpty(truncateEllipsis(m.snap.PolicyRoot, 10), "default")
		right = m.styles.badgeInfo.Render("RAW AUDIT") + m.styles.subtle.Render(" · root "+rootStr+" · m plain")
	}
	gap := max(width-lipgloss.Width(left)-lipgloss.Width(right), 2)
	return left + strings.Repeat(" ", gap) + right
}

func (m Model) renderRulesModeBanner(width int) string {
	mode := m.activeMode()
	modeBadge := m.styles.badgeOK.Render("● PROTECTED")
	switch {
	case m.snap.RulesEngine.KillSwitch:
		modeBadge = m.styles.badgeBad.Render("● KILL SWITCH ON")
	case len(m.snap.Rules) == 0 && len(m.snap.ArmedRules) == 0:
		modeBadge = m.styles.badgeWarn.Render("○ NO RULES ARMED")
	case mode == ModeStrict:
		modeBadge = m.styles.badgeInfo.Render("● STRICT")
	case mode == ModeFreeze:
		modeBadge = m.styles.badgeWarn.Render("● FROZEN")
	case mode == ModeOffline:
		modeBadge = m.styles.badgeBad.Render("● OFFLINE")
	}

	summary := ruleModeSummary(mode, m.snap.Discipline.FreezePaths)
	counts := fmt.Sprintf("%d active", len(m.snap.Rules))
	if len(m.snap.Escalations) > 0 {
		counts += fmt.Sprintf(" · %d waiting", len(m.snap.Escalations))
	}
	line := fmt.Sprintf("%s  %s  %s  %s",
		modeBadge,
		m.styles.valueStrong.Render(string(mode)),
		m.styles.muted.Render("— "+truncateEllipsis(summary, max(width-46, 18))),
		m.styles.subtle.Render("("+counts+" · Shift+Tab)"),
	)
	return line
}

func (m Model) renderRulesList(width, maxHeight int) string {
	if len(m.snap.Rules) == 0 {
		lines := []string{
			m.styles.sectionTitle.Render("No safety rules turned on yet"),
			"",
			m.styles.value.Render("  Your AI agents can currently run terminal commands and read files freely."),
			m.styles.value.Render("  Turn on 1-click protection : ") + m.styles.keyHint.Render(":protect") + m.styles.muted.Render("  (blocks rm -rf, force-push, .env & SSH keys)"),
			m.styles.value.Render("  Browse all protection packs: ") + m.styles.keyHint.Render("v") + m.styles.muted.Render(" or ") + m.styles.keyHint.Render(":packs"),
		}
		return strings.Join(lines, "\n")
	}

	leftW, rightW := m.splitWidths(width)
	cur := clampInt(m.cursors[TabRules], 0, len(m.snap.Rules)-1)
	budget := max(maxHeight-1, 4)
	if !m.isSplitLayout(width) && m.expanded {
		budget = max(budget-6, 3)
	}

	// Build visual lines (category headers + selectable rule rows) and track selected line index.
	type visualRow struct {
		text      string
		ruleIndex int // -1 for category heading
	}
	var allRows []visualRow
	lastCat := ""
	selectedVisualIdx := 0

	whyColW := 0
	if !m.isSplitLayout(width) && leftW >= 78 {
		whyColW = 30
	}
	titleW := max(leftW-14-whyColW, 18)

	for i, r := range m.snap.Rules {
		cat := firstNonEmpty(r.Category, ruleCatCustom)
		if cat != lastCat {
			if len(allRows) > 0 {
				allRows = append(allRows, visualRow{text: "", ruleIndex: -1})
			}
			allRows = append(allRows, visualRow{
				text:      "  " + m.styles.subtle.Render(strings.ToUpper(cat)),
				ruleIndex: -1,
			})
			lastCat = cat
		}

		mainText := firstNonEmpty(r.Title, r.PlainSentence)
		if m.showRawMangle && r.RawClause != "" {
			mainText = r.RawClause
		}
		badge := m.renderRuleBadge(r.Badge)
		rowText := fmt.Sprintf("%s  %s", badge, truncateEllipsis(mainText, titleW))
		if whyColW > 0 && !m.showRawMangle && r.Why != "" {
			paddedTitle := fmt.Sprintf("%-*s", titleW, truncateEllipsis(mainText, titleW))
			rowText = fmt.Sprintf("%s  %s  %s", badge, paddedTitle, m.styles.subtle.Render(truncateEllipsis(r.Why, whyColW-2)))
		}

		if i == cur {
			selectedVisualIdx = len(allRows)
			allRows = append(allRows, visualRow{text: m.styles.rowSelected.Render("▸ " + rowText), ruleIndex: i})
		} else {
			allRows = append(allRows, visualRow{text: m.styles.rowNormal.Render("  " + rowText), ruleIndex: i})
		}
	}

	// Scroll window keeping the selected row (and its category header right above it) visible.
	start := max(selectedVisualIdx-budget+2, 0)
	if start > 0 && allRows[start-1].ruleIndex == -1 && allRows[start-1].text != "" {
		start--
	}
	end := min(start+budget, len(allRows))

	lines := make([]string, 0, end-start+2)
	for i := start; i < end; i++ {
		lines = append(lines, allRows[i].text)
	}
	if end < len(allRows) {
		lines = append(lines, m.styles.subtle.Render(fmt.Sprintf("  ↓ %d more rules (use ↑/↓ to scroll)", len(m.snap.Rules)-cur-1)))
	}

	master := strings.Join(lines, "\n")
	r := m.snap.Rules[cur]
	detail := strings.Join(m.renderRuleDetailCard(r, rightW), "\n")
	return m.renderMasterDetail(width, maxHeight, master, detail)
}

func (m Model) renderRuleDetailCard(r RuleItem, width int) []string {
	cat := firstNonEmpty(r.Category, r.Scope, ruleCatCustom)
	whatLabel := "What it stops : "
	bypassText := "No — blocked automatically before the AI tool runs."
	switch r.Badge {
	case "[ALLOW]":
		whatLabel = "What it allows: "
		bypassText = "Hard blocks always win over allow rules."
	case "[GATE]":
		whatLabel = "What it checks: "
		bypassText = "Enforced automatically by the local hook (toggle with Shift+Tab)."
	}
	detail := []string{
		m.renderRuleBadge(r.Badge) + "  " + m.styles.sectionTitle.Render(SanitizeText(cat)),
		m.styles.label.Render(whatLabel) + m.styles.valueStrong.Render(truncateEllipsis(firstNonEmpty(r.PlainSentence, r.Title), max(width-20, 24))),
	}
	if r.Why != "" {
		detail = append(detail, m.styles.label.Render("Why it matters: ")+m.styles.value.Render(truncateEllipsis(r.Why, max(width-20, 24))))
	}
	detail = append(detail, m.styles.label.Render("Can AI bypass?: ")+m.styles.muted.Render(bypassText))
	if m.showRawMangle && r.RawClause != "" {
		detail = append(detail, m.styles.label.Render("Engine rule   : ")+m.styles.subtle.Render(truncateEllipsis(r.RawClause, max(width-20, 24))))
	}
	return detail
}

func (m Model) renderRuleBadge(badge string) string {
	switch badge {
	case "[BLOCK]":
		return m.styles.badgeBad.Render("✕ BLOCK")
	case "[ALLOW]":
		return m.styles.badgeOK.Render("✓ ALLOW")
	case "[GATE]":
		return m.styles.badgeWarn.Render("! GATE ")
	default:
		return m.styles.badgeInfo.Render("• RULE ")
	}
}

func (m Model) renderRulesPacksAndTriggers(width, maxHeight int) string {
	leftW, rightW := m.splitWidths(width)
	trigLines := m.renderTriggerLines()
	packLines := []string{
		"",
		m.styles.sectionTitle.Render(fmt.Sprintf("1-Click Protection Packs (%d)", len(m.snap.Packs))) +
			m.styles.subtle.Render("  (↑/↓ select · Enter turn on)"),
	}
	var detail string
	if len(m.snap.Packs) == 0 {
		packLines = append(packLines, m.styles.muted.Render("  No built-in packs found."))
	} else {
		cur := clampInt(m.cursors[TabRules], 0, len(m.snap.Packs)-1)
		maxRows := max(maxHeight-len(trigLines)-3, 3)
		start := max(cur-maxRows+1, 0)
		end := min(start+maxRows, len(m.snap.Packs))
		descW := max(leftW-30, 14)
		for i := start; i < end; i++ {
			p := m.snap.Packs[i]
			row := fmt.Sprintf("%-24s %s",
				truncateEllipsis(firstNonEmpty(p.Label, p.ID), 24),
				m.styles.muted.Render(truncateEllipsis(firstNonEmpty(p.Summary, p.Hint), descW)),
			)
			if i == cur {
				packLines = append(packLines, m.styles.rowSelected.Render("▸ "+row))
			} else {
				packLines = append(packLines, m.styles.rowNormal.Render("  "+row))
			}
		}
		sel := m.snap.Packs[cur]
		detail = strings.Join([]string{
			m.styles.sectionTitle.Render(SanitizeText(firstNonEmpty(sel.Label, sel.ID))),
			m.styles.label.Render("Pack ID ") + m.styles.value.Render(SanitizeText(sel.ID)),
			"",
			m.styles.value.Render(truncateEllipsis(firstNonEmpty(sel.Summary, sel.Hint, "Built-in deterministic safety pack."), max(rightW*3, 60))),
			"",
			m.styles.keyHint.Render("Press Enter") + m.styles.muted.Render(" to turn on this protection pack now"),
		}, "\n")
	}
	master := strings.Join(append(trigLines, packLines...), "\n")
	return m.renderMasterDetail(width, maxHeight, master, detail)
}

func (m Model) renderTriggerLines() []string {
	lines := []string{m.styles.sectionTitle.Render("Protection Stats") + m.styles.subtle.Render("  (zero commands or secrets logged)")}
	if len(m.snap.Triggers) == 0 {
		lines = append(lines, m.styles.muted.Render("  No AI tool calls checked yet — stats appear as your agents work."))
		return lines
	}
	var totalAllow, totalBlock int64
	for _, c := range m.snap.Triggers {
		totalAllow += c.Allowed
		totalBlock += c.Blocked
	}
	lines = append(lines,
		"  "+m.styles.badgeOK.Render(fmt.Sprintf("%d safe actions allowed", totalAllow))+
			m.styles.muted.Render(" · ")+
			m.styles.badgeBad.Render(fmt.Sprintf("%d risky actions stopped", totalBlock)),
	)
	for i := 0; i < min(len(m.snap.Triggers), 4); i++ {
		c := m.snap.Triggers[i]
		lines = append(lines, fmt.Sprintf("  %-34s  %s  %s",
			truncateEllipsis(humanTriggerLabel(c.Category), 34),
			m.styles.badgeOK.Render(fmt.Sprintf("%4d ok", c.Allowed)),
			m.styles.badgeBad.Render(fmt.Sprintf("%d stopped", c.Blocked)),
		))
	}
	return lines
}

func (m Model) renderRulesEscalations(width, maxHeight int) string {
	lines := []string{m.styles.sectionTitle.Render(fmt.Sprintf("Waiting for Your Approval (%d)", len(m.snap.Escalations)))}
	if len(m.snap.Escalations) == 0 {
		lines = append(lines, m.styles.badgeOK.Render("  ✓ Nothing waiting for approval."))
		return strings.Join(lines, "\n")
	}
	cur := clampInt(m.cursors[TabRules], 0, len(m.snap.Escalations)-1)
	maxRows := max(maxHeight-3, 3)
	for i := 0; i < min(len(m.snap.Escalations), maxRows); i++ {
		e := m.snap.Escalations[i]
		row := fmt.Sprintf("%-14s  %s",
			truncateEllipsis(firstNonEmpty(e.Space, "default"), 14),
			truncateEllipsis(firstNonEmpty(e.Summary, e.Action, e.ID), max(width-24, 16)),
		)
		if i == cur {
			lines = append(lines, m.styles.rowSelected.Render("▸ "+row))
		} else {
			lines = append(lines, m.styles.rowNormal.Render("  "+row))
		}
	}
	lines = append(lines, "", m.styles.subtle.Render("  Press a to allow once, or x to block (logs signed DENIED receipt)"))
	return strings.Join(lines, "\n")
}
