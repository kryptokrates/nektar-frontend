package tui

import (
	"fmt"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
)

// ruleListRow unifies 1-Click Safety Packs, System Rules, and active-Space Project Rules
// into one flat sidebar-free list in View 3 (Rules).
type ruleListRow struct {
	Pack      *PackItem
	Rule      *RuleItem
	IsProject bool
	Space     string
}

func (m Model) rulesRows() []ruleListRow {
	var rows []ruleListRow
	for i := range m.snap.Packs {
		p := m.snap.Packs[i]
		rows = append(rows, ruleListRow{Pack: &p})
	}
	for i := range m.snap.Rules {
		r := m.snap.Rules[i]
		rows = append(rows, ruleListRow{Rule: &r})
	}
	curSpace := m.currentSpace()
	for _, book := range m.snap.SpaceRuleBooks {
		if normalizeSpaceKey(book.Space) != normalizeSpaceKey(curSpace) {
			continue
		}
		for i := range book.Rules {
			r := book.Rules[i]
			rows = append(rows, ruleListRow{Rule: &r, IsProject: true, Space: book.Space})
		}
	}
	return rows
}

func (m Model) renderRulesTab(width, height int) string {
	innerW := max(width-4, 52)
	mainW, detailW := m.splitWidthsPct(innerW, 46)

	banner := m.renderRulesModeBanner(innerW)
	bodyH := max(height-3, 5)

	main, detail := m.renderUnifiedRulesPanes(mainW, detailW, bodyH)
	if testBanner := m.renderRuleTestCard(detailW); testBanner != "" {
		if detail != "" {
			detail = testBanner + "\n" + m.styles.renderHairline(detailW) + "\n" + detail
		} else {
			detail = testBanner
		}
	}

	return lipgloss.NewStyle().Padding(0, 2).Render(banner + "\n\n" + m.renderTwoPane(innerW, bodyH, 46, main, detail))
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
	}

	summary := ruleModeSummary(mode, m.snap.Discipline.FreezePaths)
	counts := fmt.Sprintf("%d system rules", len(m.snap.Rules))
	left := fmt.Sprintf("%s  %s  %s",
		modeBadge,
		m.styles.valueStrong.Render(string(mode)),
		m.styles.muted.Render("— "+truncateEllipsis(summary, max(width-58, 16))),
	)
	right := m.styles.subtle.Render(counts + " · Shift+Tab mode · t test · m raw")
	if m.showRawMangle {
		right = m.styles.badgeInfo.Render("RAW MANGLE") + m.styles.subtle.Render(" · m plain")
	}
	if lipgloss.Width(left)+lipgloss.Width(right)+2 <= width {
		gap := max(width-lipgloss.Width(left)-lipgloss.Width(right), 2)
		return left + strings.Repeat(" ", gap) + right
	}
	return left
}

func (m Model) renderUnifiedRulesPanes(mainW, detailW, maxHeight int) (main, detail string) {
	rows := m.rulesRows()
	if len(rows) == 0 {
		return m.styles.muted.Render("No rules or safety packs loaded — press s to start engines."), ""
	}
	cur := clampInt(m.cursors[TabRules], 0, len(rows)-1)

	type visLine struct {
		text string
		idx  int
	}
	var vis []visLine
	selVis := 0
	titleW := max(mainW-13, 14)

	inSystem := false
	inProject := false
	lastCat := ""

	if len(m.snap.Packs) > 0 {
		vis = append(vis, visLine{
			text: m.styles.sectionTitle.Render("1-CLICK SAFETY PACKS") + m.styles.subtle.Render("  (Enter arms + syncs hooks)"),
			idx:  -1,
		})
	}

	for i, row := range rows {
		if row.Pack != nil {
			tag := m.renderPackBadge(row.Pack.ID)
			txt := fmt.Sprintf("%s  %s", tag, truncateEllipsis(firstNonEmpty(row.Pack.Label, row.Pack.ID), titleW))
			if i == cur {
				selVis = len(vis)
				vis = append(vis, visLine{text: m.styles.rowSelected.Render("▸ " + txt), idx: i})
			} else {
				vis = append(vis, visLine{text: m.styles.rowNormal.Render("  " + txt), idx: i})
			}
			continue
		}

		r := *row.Rule
		if !row.IsProject && !inSystem {
			if len(vis) > 0 {
				vis = append(vis, visLine{text: "", idx: -1})
			}
			vis = append(vis, visLine{
				text: m.styles.sectionTitle.Render(fmt.Sprintf("ACTIVE RULES — ALL AGENTS (%d)", len(m.snap.Rules))),
				idx:  -1,
			})
			inSystem = true
			lastCat = ""
		}
		if row.IsProject && !inProject {
			if len(vis) > 0 {
				vis = append(vis, visLine{text: "", idx: -1})
			}
			vis = append(vis, visLine{
				text: m.styles.sectionTitle.Render("PROJECT RULES — " + SanitizeText(row.Space)),
				idx:  -1,
			})
			inProject = true
			lastCat = ""
		}

		cat := firstNonEmpty(r.Category, ruleCatCustom)
		if !row.IsProject && cat != lastCat {
			vis = append(vis, visLine{text: "  " + m.styles.subtle.Render(strings.ToUpper(cat)), idx: -1})
			lastCat = cat
		}

		lbl := firstNonEmpty(r.Title, r.PlainSentence)
		if m.showRawMangle && r.RawClause != "" {
			lbl = r.RawClause
		}
		txt := fmt.Sprintf("%s  %s", m.renderRuleBadge(r.Badge), truncateEllipsis(lbl, titleW))
		if i == cur {
			selVis = len(vis)
			vis = append(vis, visLine{text: m.styles.rowSelected.Render("▸ " + txt), idx: i})
		} else {
			vis = append(vis, visLine{text: m.styles.rowNormal.Render("  " + txt), idx: i})
		}
	}

	budget := max(maxHeight-1, 5)
	start := max(selVis-budget+2, 0)
	end := min(start+budget, len(vis))
	out := make([]string, 0, end-start)
	for i := start; i < end; i++ {
		out = append(out, vis[i].text)
	}

	sel := rows[cur]
	if sel.Pack != nil {
		return strings.Join(out, "\n"), m.renderPackDetailCard(*sel.Pack, detailW)
	}
	scope := "All connected AI agents (Claude Code, Cursor, Codex, Gemini, Hermes, OpenClaw)"
	if sel.IsProject {
		scope = "Project Space · " + SanitizeText(sel.Space)
	}
	return strings.Join(out, "\n"), strings.Join(m.renderRuleDetailCard(*sel.Rule, scope, detailW), "\n")
}

func (m Model) renderPackBadge(packID string) string {
	switch {
	case m.packBusyID == packID:
		return m.styles.badgeWarn.Render("[SYNC…]")
	case strings.HasPrefix(m.packStatus[packID], "✕"):
		return m.styles.badgeBad.Render("[RETRY]")
	case m.isPackLikelyArmed(packID):
		return m.styles.badgeOK.Render("[ARMED]")
	default:
		return m.styles.badgeMuted.Render("[ ARM ]")
	}
}

func (m Model) isPackLikelyArmed(packID string) bool {
	if m.packApplied[packID] {
		return true
	}
	if len(m.snap.Rules) == 0 {
		return false
	}
	switch packID {
	case "soul_baseline":
		for _, r := range m.snap.Rules {
			low := strings.ToLower(r.RawClause + " " + r.Title)
			if strings.Contains(low, "rm -rf") || strings.Contains(low, "force-push") || strings.Contains(low, ".ssh") {
				return true
			}
		}
	case "web_chat_shield":
		for _, r := range m.snap.Rules {
			low := strings.ToLower(r.RawClause + " " + r.Title)
			if strings.Contains(low, "browser_vault") || strings.Contains(low, "untrusted chat") || strings.Contains(low, "web_chat") {
				return true
			}
		}
	case "overnight_autopilot":
		for _, r := range m.snap.Rules {
			low := strings.ToLower(r.RawClause + " " + r.Title)
			if strings.Contains(low, "sudo") || strings.Contains(low, "pipe-to-sh") || strings.Contains(low, "curl | sh") {
				return true
			}
		}
	}
	return false
}

func (m Model) renderPackDetailCard(sel PackItem, width int) string {
	var totalAllow, totalBlock, blocks24h int64
	for _, c := range m.snap.Triggers {
		totalAllow += c.Allowed
		totalBlock += c.Blocked
	}
	cutoffSec := time.Now().Add(-24 * time.Hour).Unix()
	for _, gd := range m.snap.GateDecisions {
		if !strings.EqualFold(gd.Decision, "ALLOWED") && gd.AtUnix >= cutoffSec {
			blocks24h++
		}
	}
	totalBlock = max(totalBlock, blocks24h)
	blockedStr := fmt.Sprintf("%d blocked", totalBlock)
	if blocks24h > 0 {
		blockedStr = fmt.Sprintf("%d blocked (%d in 24h)", totalBlock, blocks24h)
	}
	statusLine := m.styles.keyHint.Render("Press Enter") + m.styles.valueStrong.Render(" to arm this pack & sync IDE pre-tool hooks")
	switch {
	case m.packBusyID == sel.ID:
		statusLine = m.styles.badgeWarn.Render("● SYNCING… ") + m.styles.valueStrong.Render("Arming "+sel.ID+" & syncing IDE pre-tool hooks…")
	case strings.HasPrefix(m.packStatus[sel.ID], "✕"):
		statusLine = m.styles.badgeBad.Render(truncateEllipsis(m.packStatus[sel.ID], max(width-2, 20)))
	case m.packStatus[sel.ID] != "":
		delta := ""
		if m.packRuleCountPrior > 0 && len(m.snap.Rules) != m.packRuleCountPrior {
			delta = fmt.Sprintf(" (%d → %d rules)", m.packRuleCountPrior, len(m.snap.Rules))
		} else if len(m.snap.Rules) > 0 {
			delta = fmt.Sprintf(" (%d rules active)", len(m.snap.Rules))
		}
		statusLine = m.styles.badgeOK.Render(m.packStatus[sel.ID]+delta) + "\n" + m.styles.subtle.Render("Press Enter again anytime to re-sync IDE hooks")
	case m.isPackLikelyArmed(sel.ID):
		statusLine = m.styles.badgeOK.Render("● Already armed") + m.styles.subtle.Render(" · press Enter to re-sync IDE pre-tool hooks")
	}
	lines := []string{
		m.styles.sectionTitle.Render(SanitizeText(firstNonEmpty(sel.Label, sel.ID))),
		m.styles.label.Render("CLI     ") + m.styles.muted.Render(truncateEllipsis(sel.Hint, max(width-10, 16))),
		"",
		m.styles.value.Render(truncateEllipsis(firstNonEmpty(sel.Summary, "Built-in deterministic safety pack."), max(width*4, 80))),
		"",
		statusLine,
		"",
		m.styles.label.Render("Triggers   ") +
			m.styles.badgeOK.Render(fmt.Sprintf("%d allowed", totalAllow)) +
			m.styles.muted.Render(" · ") +
			m.styles.badgeBad.Render(blockedStr),
	}
	return strings.Join(lines, "\n")
}

func (m Model) renderRuleDetailCard(r RuleItem, scopeDesc string, width int) []string {
	cat := firstNonEmpty(r.Category, r.Scope, ruleCatCustom)
	whatLabel := "What it stops"
	escapeHint := "Run intentionally in your own terminal if needed, or press t to dry-run a safer command (never need `nektar down`)."
	switch r.Badge {
	case "[ALLOW]":
		whatLabel = "What it allows"
		escapeHint = "Base Public-zone blocks always win over allow rules."
	case "[GATE]":
		whatLabel = "What it checks"
		escapeHint = "Press Shift+Tab to switch Strict -> Guardrail for normal edits, or run `:unfreeze` if path-frozen."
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
		m.styles.label.Render("If blocked on a legit task (10s escape hatch)"),
		m.styles.muted.Render(truncateEllipsis(escapeHint, maxText)),
	)
	if m.showRawMangle && r.RawClause != "" {
		detail = append(detail,
			"",
			m.styles.label.Render("Engine rule (Mangle)"),
			m.styles.subtle.Render(truncateEllipsis(r.RawClause, maxText)),
		)
	}
	detail = append(detail, "", m.styles.subtle.Render("t dry-run test · m raw Mangle · Shift+Tab Guardrail/Strict"))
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

func (m Model) selectedRulesCopy() (string, string) {
	rows := m.rulesRows()
	if len(rows) == 0 {
		return "", ""
	}
	sel := rows[clampInt(m.cursors[TabRules], 0, len(rows)-1)]
	if sel.Pack != nil {
		return "pack command", sel.Pack.Hint
	}
	if sel.Rule != nil {
		return "rule", firstNonEmpty(sel.Rule.RawClause, sel.Rule.PlainSentence)
	}
	return "", ""
}
