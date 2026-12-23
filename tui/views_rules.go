package tui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
)

func (m Model) renderRulesTab(width, height int) string {
	innerW := max(width-4, 52)
	sideW, mainW, detailW := m.threeColWidths(innerW)

	banner := m.renderRulesModeBanner(innerW)
	bodyH := max(height-3, 5)

	sidebar := m.renderRulesSidebar(sideW, bodyH)

	var main, detail string
	switch m.rulesSec {
	case 0:
		main, detail = m.renderSystemRulesPane(mainW, detailW, bodyH)
	case 1:
		main, detail = m.renderRulesPacksPane(mainW, detailW, bodyH)
	case 2:
		main, detail = m.renderRulesEscalationsPane(mainW, detailW, bodyH)
	default:
		if book, ok := m.selectedSpaceRuleBook(); ok {
			main, detail = m.renderProjectSpaceRulesPane(*book, mainW, detailW, bodyH)
		} else {
			main, detail = m.renderSystemRulesPane(mainW, detailW, bodyH)
		}
	}

	if testBanner := m.renderRuleTestCard(detailW); testBanner != "" {
		if detail != "" {
			detail = testBanner + "\n" + m.styles.renderHairline(detailW) + "\n" + detail
		} else {
			detail = testBanner
		}
	}

	return lipgloss.NewStyle().Padding(0, 2).Render(banner + "\n\n" + m.renderFinderLayout(innerW, bodyH, sidebar, main, detail))
}

func (m Model) renderRulesSidebar(sideW, maxHeight int) string {
	waitCount := fmt.Sprintf("%d", len(m.snap.Escalations))
	if len(m.snap.Escalations) > 0 {
		waitCount = fmt.Sprintf("!%d", len(m.snap.Escalations))
	}
	entries := []sidebarEntry{
		{Header: "SYSTEM · ALL AGENTS"},
		{Label: "All Agents", Count: fmt.Sprintf("%d", len(m.snap.Rules))},
		{Label: "1-Click Packs", Count: fmt.Sprintf("%d", len(m.snap.Packs))},
		{Label: "Waiting", Count: waitCount, Alert: len(m.snap.Escalations) > 0},
		{Header: "PROJECT SPACES"},
	}
	for _, b := range m.snap.SpaceRuleBooks {
		entries = append(entries, sidebarEntry{
			Label: b.Space,
			Count: fmt.Sprintf("%d", len(b.Rules)+len(b.Facts)),
		})
	}
	out := m.renderSidebarColumn(sideW, maxHeight, entries, m.rulesSec, m.paneFocus == focusSidebar)
	if len(m.snap.SpaceRuleBooks) == 0 {
		out += "\n" + m.styles.subtle.Render("  (none yet)")
	}
	return out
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
	counts := fmt.Sprintf("%d system", len(m.snap.Rules))
	if len(m.snap.SpaceRuleBooks) > 0 {
		counts += fmt.Sprintf(" · %d spaces", len(m.snap.SpaceRuleBooks))
	}
	left := fmt.Sprintf("%s  %s  %s",
		modeBadge,
		m.styles.valueStrong.Render(string(mode)),
		m.styles.muted.Render("— "+truncateEllipsis(summary, max(width-58, 16))),
	)
	right := m.styles.subtle.Render(counts + " · t test · m raw")
	if m.showRawMangle {
		right = m.styles.badgeInfo.Render("RAW AUDIT") + m.styles.subtle.Render(" · m plain")
	}
	if lipgloss.Width(left)+lipgloss.Width(right)+2 <= width {
		gap := max(width-lipgloss.Width(left)-lipgloss.Width(right), 2)
		return left + strings.Repeat(" ", gap) + right
	}
	return left
}

func (m Model) renderSystemRulesPane(mainW, detailW, maxHeight int) (main, detail string) {
	if len(m.snap.Rules) == 0 {
		lines := []string{
			m.styles.sectionTitle.Render("All Agents — System Rules (0)"),
			"",
			m.styles.value.Render("  No system safety rules armed yet."),
			m.styles.value.Render("  Turn on 1-click protection: ") + m.styles.keyHint.Render(":protect") + m.styles.muted.Render(" or select 1-Click Packs on the left."),
		}
		return strings.Join(lines, "\n"), m.styles.muted.Render("System rules apply globally to every connected AI agent (Claude Code, Cursor, Codex, Gemini, Hermes, OpenClaw).")
	}

	cur := clampInt(m.cursors[TabRules], 0, len(m.snap.Rules)-1)
	header := m.styles.sectionTitle.Render(fmt.Sprintf("All Agents (%d)", len(m.snap.Rules))) +
		"  " + m.styles.badgeOK.Render("SYSTEM")
	list := m.renderCategorizedRulesList(header, m.snap.Rules, cur, mainW, maxHeight)
	r := m.snap.Rules[cur]
	return list, strings.Join(m.renderRuleDetailCard(r, "System (applies to ALL AI agents)", detailW), "\n")
}

func (m Model) renderProjectSpaceRulesPane(book SpaceRuleBook, mainW, detailW, maxHeight int) (main, detail string) {
	total := len(book.Rules) + len(book.Facts)
	header := m.styles.sectionTitle.Render("Space · "+SanitizeText(book.Space)) +
		"  " + m.styles.badgeInfo.Render("PROJECT")

	if total == 0 {
		lines := []string{
			header,
			"",
			m.styles.muted.Render("  No project-specific rules or facts in this Space yet."),
		}
		return strings.Join(lines, "\n"), m.styles.muted.Render("Add business rules with `nektar rules add --space " + SanitizeText(book.Space) + "` or via MCP.")
	}

	cur := clampInt(m.cursors[TabRules], 0, total-1)
	budget := max(maxHeight-2, 4)

	type visualRow struct {
		text      string
		itemIndex int
	}
	var rows []visualRow
	selectedVisualIdx := 0
	titleW := max(mainW-11, 16)

	if len(book.Rules) > 0 {
		rows = append(rows, visualRow{
			text:      "  " + m.styles.subtle.Render(fmt.Sprintf("BUSINESS RULES (%d)", len(book.Rules))),
			itemIndex: -1,
		})
		for i, r := range book.Rules {
			label := firstNonEmpty(r.Title, r.PlainSentence)
			if m.showRawMangle && r.RawClause != "" {
				label = r.RawClause
			}
			rowText := fmt.Sprintf("%s  %s", m.renderRuleBadge(r.Badge), truncateEllipsis(label, titleW))
			if i == cur {
				selectedVisualIdx = len(rows)
				if m.paneFocus == focusMain {
					rows = append(rows, visualRow{text: m.styles.rowSelected.Render("▸ " + rowText), itemIndex: i})
				} else {
					rows = append(rows, visualRow{text: m.styles.valueStrong.Render("● " + rowText), itemIndex: i})
				}
			} else {
				rows = append(rows, visualRow{text: m.styles.rowNormal.Render("  " + rowText), itemIndex: i})
			}
		}
	}

	if len(book.Facts) > 0 {
		if len(rows) > 0 {
			rows = append(rows, visualRow{text: "", itemIndex: -1})
		}
		rows = append(rows, visualRow{
			text:      "  " + m.styles.subtle.Render(fmt.Sprintf("STORED FACTS (%d)", len(book.Facts))),
			itemIndex: -1,
		})
		for i, f := range book.Facts {
			idx := len(book.Rules) + i
			label := f.PlainText
			if m.showRawMangle && f.Atom != "" {
				label = f.Atom
			}
			rowText := fmt.Sprintf("%s  %s", m.styles.badgeInfo.Render("◆ FACT "), truncateEllipsis(label, titleW))
			if idx == cur {
				selectedVisualIdx = len(rows)
				if m.paneFocus == focusMain {
					rows = append(rows, visualRow{text: m.styles.rowSelected.Render("▸ " + rowText), itemIndex: idx})
				} else {
					rows = append(rows, visualRow{text: m.styles.valueStrong.Render("● " + rowText), itemIndex: idx})
				}
			} else {
				rows = append(rows, visualRow{text: m.styles.rowNormal.Render("  " + rowText), itemIndex: idx})
			}
		}
	}

	start := max(selectedVisualIdx-budget+2, 0)
	if start > 0 && rows[start-1].itemIndex == -1 && rows[start-1].text != "" {
		start--
	}
	end := min(start+budget, len(rows))
	lines := []string{header, m.styles.subtle.Render("  Adds to System rules · isolated to " + SanitizeText(book.Space))}
	for i := start; i < end; i++ {
		lines = append(lines, rows[i].text)
	}

	if cur < len(book.Rules) {
		r := book.Rules[cur]
		detail = strings.Join(m.renderRuleDetailCard(r, "Project · "+SanitizeText(book.Space)+" (adds to System rules)", detailW), "\n")
	} else {
		f := book.Facts[cur-len(book.Rules)]
		detail = m.renderFactDetailCard(book.Space, f, detailW)
	}
	return strings.Join(lines, "\n"), detail
}

func (m Model) renderFactDetailCard(space string, f FactItem, width int) string {
	lines := []string{
		m.styles.badgeInfo.Render("◆ FACT") + "  " + m.styles.sectionTitle.Render("Project · "+SanitizeText(space)),
		"",
		m.styles.label.Render("Value   ") + m.styles.valueStrong.Render(truncateEllipsis(f.PlainText, max(width-10, 18))),
		m.styles.label.Render("Zone    ") + m.styles.renderZoneBadge(f.Zone),
		m.styles.label.Render("Domain  ") + m.styles.value.Render(SanitizeText(f.Domain)),
	}
	if f.Annotation != "" {
		lines = append(lines, m.styles.label.Render("Note    ")+m.styles.muted.Render(truncateEllipsis(f.Annotation, max(width-10, 18))))
	}
	lines = append(lines,
		m.styles.label.Render("Atom    ")+m.styles.subtle.Render(truncateEllipsis(f.Atom, max(width-10, 18))),
		"",
		m.styles.subtle.Render("Press t to test a query against "+SanitizeText(space)+" · y to copy"),
	)
	return strings.Join(lines, "\n")
}

func (m Model) renderCategorizedRulesList(header string, rules []RuleItem, cur, mainW, maxHeight int) string {
	budget := max(maxHeight-2, 4)

	type visualRow struct {
		text      string
		ruleIndex int
	}
	var allRows []visualRow
	lastCat := ""
	selectedVisualIdx := 0
	titleW := max(mainW-11, 16)

	for i, r := range rules {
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
		rowText := fmt.Sprintf("%s  %s", m.renderRuleBadge(r.Badge), truncateEllipsis(mainText, titleW))
		if i == cur {
			selectedVisualIdx = len(allRows)
			if m.paneFocus == focusMain {
				allRows = append(allRows, visualRow{text: m.styles.rowSelected.Render("▸ " + rowText), ruleIndex: i})
			} else {
				allRows = append(allRows, visualRow{text: m.styles.valueStrong.Render("● " + rowText), ruleIndex: i})
			}
		} else {
			allRows = append(allRows, visualRow{text: m.styles.rowNormal.Render("  " + rowText), ruleIndex: i})
		}
	}

	start := max(selectedVisualIdx-budget+2, 0)
	if start > 0 && allRows[start-1].ruleIndex == -1 && allRows[start-1].text != "" {
		start--
	}
	end := min(start+budget, len(allRows))

	lines := []string{header}
	for i := start; i < end; i++ {
		lines = append(lines, allRows[i].text)
	}
	if end < len(allRows) {
		lines = append(lines, m.styles.subtle.Render(fmt.Sprintf("  ↓ %d more (↑/↓ scroll)", len(rules)-cur-1)))
	}
	return strings.Join(lines, "\n")
}

func (m Model) renderRuleDetailCard(r RuleItem, scopeDesc string, width int) []string {
	cat := firstNonEmpty(r.Category, r.Scope, ruleCatCustom)
	whatLabel := "What it stops"
	bypassText := "No — blocked automatically before the AI tool runs."
	switch r.Badge {
	case "[ALLOW]":
		whatLabel = "What it allows"
		bypassText = "Hard blocks always win over allow rules."
	case "[GATE]":
		whatLabel = "What it checks"
		bypassText = "Enforced automatically by the local hook (Shift+Tab)."
	}
	maxText := max(width*3, 80)
	detail := []string{
		m.renderRuleBadge(r.Badge) + "  " + m.styles.sectionTitle.Render(SanitizeText(cat)),
		m.styles.subtle.Render(truncateEllipsis(scopeDesc, max(width-1, 20))),
		"",
		m.styles.label.Render(whatLabel),
		m.styles.valueStrong.Render(truncateEllipsis(firstNonEmpty(r.PlainSentence, r.Title), maxText)),
	}
	if r.Why != "" {
		detail = append(detail,
			"",
			m.styles.label.Render("Why it matters"),
			m.styles.value.Render(truncateEllipsis(r.Why, maxText)),
		)
	}
	detail = append(detail,
		"",
		m.styles.label.Render("Can AI bypass?"),
		m.styles.muted.Render(bypassText),
	)
	if m.showRawMangle && r.RawClause != "" {
		detail = append(detail,
			"",
			m.styles.label.Render("Engine rule (Mangle)"),
			m.styles.subtle.Render(truncateEllipsis(r.RawClause, maxText)),
		)
	}
	detail = append(detail, "", m.styles.subtle.Render("t test rule · m raw Mangle"))
	return detail
}

func (m Model) renderRuleTestCard(width int) string {
	if m.ruleTestLoading {
		return m.styles.badgeWarn.Render("● Testing rule live…")
	}
	if m.lastRuleTest == nil {
		return ""
	}
	res := m.lastRuleTest
	verdict := strings.ToUpper(strings.TrimSpace(res.Verdict))
	badge := m.styles.badgeWarn.Render("● " + firstNonEmpty(verdict, "UNPROVABLE"))
	switch verdict {
	case "BLOCKED", "DENIED":
		badge = m.styles.badgeBad.Render("✕ BLOCKED")
	case "ALLOWED", "PROVEN":
		badge = m.styles.badgeOK.Render("✓ " + verdict)
	}
	valW := max(width-12, 18)
	lines := []string{
		badge + m.styles.subtle.Render(fmt.Sprintf("  (%dms · %s)", res.ElapsedMs, firstNonEmpty(SanitizeText(res.Space), "All Agents"))),
		m.styles.label.Render("Input   ") + m.styles.valueStrong.Render(truncateEllipsis(res.Input, valW)),
	}
	if res.Reason != "" {
		lines = append(lines, m.styles.label.Render("Reason  ")+m.styles.value.Render(truncateEllipsis(res.Reason, valW)))
	}
	if res.Receipt != "" {
		lines = append(lines, m.styles.label.Render("Receipt ")+m.styles.keyHint.Render(truncateEllipsis(res.Receipt, valW)))
	}
	lines = append(lines, m.styles.subtle.Render("t test another · Esc dismiss"))
	return strings.Join(lines, "\n")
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

func (m Model) renderRulesPacksPane(mainW, detailW, maxHeight int) (main, detail string) {
	trigLines := m.renderTriggerLines(mainW)
	packLines := []string{
		"",
		m.styles.sectionTitle.Render(fmt.Sprintf("1-Click Packs (%d)", len(m.snap.Packs))) +
			m.styles.subtle.Render("  (Enter arms)"),
	}
	if len(m.snap.Packs) == 0 {
		packLines = append(packLines, m.styles.muted.Render("  No built-in packs found."))
		return strings.Join(append(trigLines, packLines...), "\n"), ""
	}
	cur := clampInt(m.cursors[TabRules], 0, len(m.snap.Packs)-1)
	maxRows := max(maxHeight-len(trigLines)-3, 3)
	start := max(cur-maxRows+1, 0)
	end := min(start+maxRows, len(m.snap.Packs))
	labelW := max(mainW-4, 16)
	for i := start; i < end; i++ {
		p := m.snap.Packs[i]
		row := truncateEllipsis(firstNonEmpty(p.Label, p.ID), labelW)
		if i == cur && m.paneFocus == focusMain {
			packLines = append(packLines, m.styles.rowSelected.Render("▸ "+row))
		} else if i == cur {
			packLines = append(packLines, m.styles.valueStrong.Render("● "+row))
		} else {
			packLines = append(packLines, m.styles.rowNormal.Render("  "+row))
		}
	}
	sel := m.snap.Packs[cur]
	detail = strings.Join([]string{
		m.styles.sectionTitle.Render(SanitizeText(firstNonEmpty(sel.Label, sel.ID))),
		m.styles.label.Render("Pack ID ") + m.styles.value.Render(SanitizeText(sel.ID)),
		m.styles.label.Render("CLI     ") + m.styles.muted.Render(truncateEllipsis(sel.Hint, max(detailW-10, 16))),
		"",
		m.styles.value.Render(truncateEllipsis(firstNonEmpty(sel.Summary, "Built-in deterministic safety pack."), max(detailW*4, 80))),
		"",
		m.styles.keyHint.Render("Press Enter") + m.styles.muted.Render(" to arm this pack now"),
	}, "\n")
	return strings.Join(append(trigLines, packLines...), "\n"), detail
}

func (m Model) renderTriggerLines(width int) []string {
	lines := []string{m.styles.sectionTitle.Render("Protection Stats")}
	if len(m.snap.Triggers) == 0 {
		lines = append(lines, m.styles.muted.Render("  No tool calls checked yet."))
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
			m.styles.badgeBad.Render(fmt.Sprintf("%d stopped", totalBlock)),
	)
	lblW := max(width-22, 14)
	for i := 0; i < min(len(m.snap.Triggers), 3); i++ {
		c := m.snap.Triggers[i]
		lines = append(lines, fmt.Sprintf("  %-*s %s %s",
			lblW,
			truncateEllipsis(humanTriggerLabel(c.Category), lblW),
			m.styles.badgeOK.Render(fmt.Sprintf("%3d", c.Allowed)),
			m.styles.badgeBad.Render(fmt.Sprintf("%d!", c.Blocked)),
		))
	}
	return lines
}

func (m Model) renderRulesEscalationsPane(mainW, detailW, maxHeight int) (main, detail string) {
	lines := []string{m.styles.sectionTitle.Render(fmt.Sprintf("Waiting for Approval (%d)", len(m.snap.Escalations)))}
	if len(m.snap.Escalations) == 0 {
		lines = append(lines, "", m.styles.badgeOK.Render("  ✓ Nothing waiting for approval."))
		return strings.Join(lines, "\n"), m.styles.muted.Render("When an AI hits a gated rule requiring human sign-off, it appears here for 1-key Approve (a) or Deny (x).")
	}
	cur := clampInt(m.cursors[TabRules], 0, len(m.snap.Escalations)-1)
	maxRows := max(maxHeight-3, 3)
	for i := 0; i < min(len(m.snap.Escalations), maxRows); i++ {
		e := m.snap.Escalations[i]
		row := fmt.Sprintf("%-10s %s",
			truncateEllipsis(firstNonEmpty(e.Space, "default"), 10),
			truncateEllipsis(firstNonEmpty(e.Summary, e.Action, e.ID), max(mainW-15, 12)),
		)
		if i == cur && m.paneFocus == focusMain {
			lines = append(lines, m.styles.rowSelected.Render("▸ "+row))
		} else if i == cur {
			lines = append(lines, m.styles.valueStrong.Render("● "+row))
		} else {
			lines = append(lines, m.styles.rowNormal.Render("  "+row))
		}
	}
	sel := m.snap.Escalations[cur]
	detail = strings.Join([]string{
		m.styles.badgeWarn.Render("! Approval Needed"),
		m.styles.label.Render("Space   ") + m.styles.value.Render(firstNonEmpty(SanitizeText(sel.Space), "default")),
		m.styles.label.Render("Action  ") + m.styles.valueStrong.Render(truncateEllipsis(firstNonEmpty(sel.Summary, sel.Action, sel.ID), max(detailW-10, 16))),
		"",
		m.styles.keyHint.Render("a") + m.styles.muted.Render(" Allow once  ·  ") + m.styles.keyHint.Render("x") + m.styles.muted.Render(" Deny (signed receipt)"),
	}, "\n")
	return strings.Join(lines, "\n"), detail
}
