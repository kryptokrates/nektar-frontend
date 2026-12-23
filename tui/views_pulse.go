package tui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
)

func (m Model) renderDashboard() string {
	w := max(m.width, 64)
	h := max(m.height, 18)

	header := m.renderHeader(w)
	divider := m.styles.renderHairline(w)
	bottom := m.renderBottomDock(w)

	reserved := lipgloss.Height(header) + lipgloss.Height(divider) + lipgloss.Height(bottom) + 1
	contentHeight := max(h-reserved, 6)

	var body string
	switch m.activeTab {
	case TabBrain:
		body = m.renderBrainTab(w, contentHeight)
	case TabRules:
		body = m.renderRulesTab(w, contentHeight)
	case TabProofs:
		body = m.renderProofsTab(w, contentHeight)
	case TabAgents:
		body = m.renderAgentsTab(w, contentHeight)
	default:
		body = m.renderHomeTab(w, contentHeight)
	}

	if m.showHelp {
		body = lipgloss.Place(w, contentHeight, lipgloss.Center, lipgloss.Center, m.renderHelpOverlay())
	}

	if m.altScreen {
		body = lipgloss.NewStyle().Width(w).Height(contentHeight).Render(body)
	}
	return lipgloss.JoinVertical(lipgloss.Left, header, divider, body, bottom)
}

func (m Model) renderHeader(width int) string {
	alive := m.snap.RulesEngine.Online || m.snap.BrainEngine.Online
	ember := headerEmber(m.tickCount, alive)
	brand := m.styles.brandTitle.Render("nektar") + " " + m.styles.subtle.Render("v"+SanitizeText(m.cfg.Version))

	netName := strings.ToUpper(firstNonEmpty(m.snap.Network, m.cfg.Network, "main"))
	netStyle := m.styles.badgeOK
	if netName == "TESTNET" || netName == "REGTEST" {
		netStyle = m.styles.badgeWarn
	}

	tabs := m.renderTabStrip()
	left := fmt.Sprintf(" %s %s  %s   %s", ember, brand, netStyle.Render(netName), tabs)

	if lipgloss.Width(left)+10 <= width {
		right := ""
		if m.snap.RulesEngine.KillSwitch {
			right = m.styles.badgeBad.Render("KILL") + "  "
		}
		if m.autoBooting {
			right += m.styles.badgeWarn.Render("starting…")
		} else if m.refreshing {
			right += m.styles.badgeWarn.Render("syncing…")
		} else if !m.snap.FetchedAt.IsZero() {
			right += m.styles.subtle.Render(m.snap.FetchedAt.Format("15:04:05"))
		}
		gap := max(width-lipgloss.Width(left)-lipgloss.Width(right)-1, 1)
		return left + strings.Repeat(" ", gap) + right
	}

	line1 := fmt.Sprintf(" %s %s  %s", ember, brand, netStyle.Render(netName))
	line2 := " " + tabs
	return line1 + "\n" + line2
}

func (m Model) renderTabStrip() string {
	items := make([]string, 0, len(dashboardTabs))
	for _, tab := range dashboardTabs {
		lbl := tab.Label
		if tab.ID == TabRules && len(m.snap.Escalations) > 0 {
			lbl += fmt.Sprintf("!%d", len(m.snap.Escalations))
		}
		if tab.ID == m.activeTab {
			items = append(items, m.styles.tabActive.Render(lbl))
		} else {
			items = append(items, m.styles.tabInactive.Render(lbl))
		}
	}
	return strings.Join(items, "  ")
}

func (m Model) renderHelpOverlay() string {
	lines := []string{
		m.styles.brandTitle.Render("nektar — Cockpit Shortcuts"),
		"",
		m.styles.keyHint.Render("  1–5 / Tab / [ ]   ") + m.styles.value.Render("Switch top tabs (Home · Brain · Rules · Proofs · Agents)"),
		m.styles.keyHint.Render("  ← → / h l         ") + m.styles.value.Render("Move focus between Scope Sidebar and Main List"),
		m.styles.keyHint.Render("  ↑ ↓ / j k         ") + m.styles.value.Render("Select scope or list item (live preview on right)"),
		m.styles.keyHint.Render("  Enter             ") + m.styles.value.Render("Focus list · Arm selected pack · Connect selected agent"),
		m.styles.keyHint.Render("  t                 ") + m.styles.value.Render("Live Rule Tester — dry-run a command or query against Rules"),
		m.styles.keyHint.Render("  /                 ") + m.styles.value.Render("Search Brain or paste nektarr1… to verify offline"),
		m.styles.keyHint.Render("  n                 ") + m.styles.value.Render("Save a private note into encrypted local Brain"),
		m.styles.keyHint.Render("  :                 ") + m.styles.value.Render("Command palette (:test, :sync, :doctor, :backup, :protect, :kill…)"),
		m.styles.keyHint.Render("  Shift+Tab         ") + m.styles.value.Render("Cycle Rule mode (Guardrail ↔ Strict ↔ Freeze ↔ Offline)"),
		m.styles.keyHint.Render("  m / p / d / y     ") + m.styles.value.Render("Raw Mangle (Rules) · Proof Card · Health check · Copy full item"),
		m.styles.keyHint.Render("  u / Esc Esc       ") + m.styles.value.Render("Instant Undo inside 5-minute grace window"),
		m.styles.keyHint.Render("  a / x             ") + m.styles.value.Render("Allow once / Deny pending approval inline"),
		m.styles.keyHint.Render("  s / r / i / q     ") + m.styles.value.Render("Start engines · Refresh · Toggle Fullscreen/Inline · Quit"),
		"",
		m.styles.subtle.Render("  Press Esc, ?, or Enter to close"),
	}
	return m.styles.helpPanel.Render(strings.Join(lines, "\n"))
}

func (m Model) renderHomeTab(width, height int) string {
	innerW := max(width-4, 52)
	leftW, rightW := m.splitWidths(innerW)
	var lines []string

	switch {
	case m.autoBooting:
		lines = append(lines,
			"",
			m.styles.gutterAccent.Width(leftW).Render(strings.Join([]string{
				m.styles.badgeWarn.Render("● Starting Brain & Rules in background…"),
				m.styles.muted.Render("Live data will appear automatically in a moment."),
			}, "\n")),
		)
	case !m.snap.RulesEngine.Online && !m.snap.BrainEngine.Online:
		lines = append(lines,
			"",
			m.styles.gutterAccent.Width(leftW).Render(strings.Join([]string{
				m.styles.badgeWarn.Render("● Local engines stopped"),
				m.styles.value.Render("Press ") + m.styles.keyHint.Render("s") + m.styles.value.Render(" to start Brain & Rules, or run ") + m.styles.keyHint.Render("nektar setup") + m.styles.value.Render(" to wire your AI agents."),
				m.styles.muted.Render("Try the 60-second live demo anytime with `nektar demo -open`."),
			}, "\n")),
		)
	default:
		lines = append(lines, m.renderHomeSummaryLines(leftW)...)
	}

	if attn := m.renderHomeAttentionBanner(leftW); attn != "" {
		lines = append(lines, "", attn)
	}

	if len(m.snap.UndoQueue) > 0 {
		top := m.snap.UndoQueue[0]
		undoLine := fmt.Sprintf("%s  %s  %s  %s",
			m.styles.brandTitle.Render(fmt.Sprintf("Undo (%d)", len(m.snap.UndoQueue))),
			m.styles.badgeWarn.Render(formatCountdown(top.RemainingSec)+" left"),
			m.styles.value.Render(truncateEllipsis(top.Preview, max(leftW-42, 16))),
			m.styles.subtle.Render("u or Esc×2"),
		)
		lines = append(lines, "", m.styles.gutterAccent.Render(undoLine))
	}

	lines = append(lines, "")
	used := len(lines) + 2
	feedRows := max(height-used, 2)
	lines = append(lines, m.renderHomeFeedLines(leftW, feedRows)...)

	master := strings.Join(lines, "\n")
	if m.isSplitLayout(innerW) {
		detail := m.renderHomeRightColumn(rightW)
		return lipgloss.NewStyle().Padding(0, 2).Render(m.renderMasterDetail(innerW, height, master, detail))
	}
	return lipgloss.NewStyle().Padding(0, 2).Render(master)
}

func (m Model) renderHomeSummaryLines(width int) []string {
	st := m.snap.Impact
	todayLine := m.styles.muted.Render("Ready — verified fixes auto-save as your agents work")
	if st.TotalSessions > 0 {
		todayLine = m.styles.valueStrong.Render(fmt.Sprintf("%d verified today", st.VerifiedToday)) +
			m.styles.muted.Render(fmt.Sprintf(" · %d dead-ends · %d× reused (~%d steps)",
				st.DiscardedToday, st.TotalReuses, st.EstimatedSavedSteps))
	}

	h := m.snap.Hygiene
	zonesLine := m.styles.renderZoneBadge("Public") + "  " +
		m.styles.renderZoneBadge("Working Memory") + "  " +
		m.styles.renderZoneBadge("Locked Vault")
	if h.Available {
		zonesLine = fmt.Sprintf("%s %d  ·  %s %d  ·  %s %d",
			m.styles.renderZoneBadge("Public"), h.PublicNotes,
			m.styles.renderZoneBadge("Working Memory"), h.WorkingMemoryNotes,
			m.styles.renderZoneBadge("Locked Vault"), h.LockedVaultNotes,
		)
	}

	lines := []string{
		m.styles.sectionTitle.Render("Today"),
		m.styles.label.Render("Impact  ") + todayLine,
		m.styles.label.Render("Zones   ") + zonesLine,
	}

	if h.Available && (h.DriftedNotes > 0 || h.SettledAnchors > 0) {
		drift := m.styles.badgeOK.Render("0 drifted")
		if h.DriftedNotes > 0 {
			drift = m.styles.badgeWarn.Render(fmt.Sprintf("%d drifted", h.DriftedNotes))
		}
		lines = append(lines,
			m.styles.label.Render("Health  ")+drift+
				m.styles.muted.Render(fmt.Sprintf(" · %d anchored · %d spaces", h.SettledAnchors, max(h.SpacesCount, len(m.snap.Spaces)))),
		)
	}

	if latest := resolveLatestSummary(m.snap); latest != "" {
		lines = append(lines,
			m.styles.label.Render("Latest  ")+m.styles.value.Render(truncateEllipsis(latest, max(width-24, 16)))+
				m.styles.subtle.Render("  (p proof)"),
		)
	}
	return lines
}

func (m Model) renderHomeAttentionBanner(width int) string {
	if !m.snap.Doctor.Available || (m.snap.Doctor.Verdict != "red" && m.snap.Doctor.Verdict != "amber") {
		return ""
	}
	var badCheck *DoctorCheckItem
	badCount := 0
	for i := range m.snap.Doctor.Checks {
		st := strings.ToLower(strings.TrimSpace(m.snap.Doctor.Checks[i].Status))
		if st == "red" || st == "amber" {
			badCount++
			if badCheck == nil || (st == "red" && strings.ToLower(badCheck.Status) != "red") {
				badCheck = &m.snap.Doctor.Checks[i]
			}
		}
	}
	badge := m.styles.badgeWarn.Render("! Health warning")
	if m.snap.Doctor.Verdict == "red" {
		badge = m.styles.badgeBad.Render(fmt.Sprintf("! Health check needs attention (%d)", max(badCount, 1)))
	}
	detail := "Press 5 → Health (or d) to inspect diagnostics."
	if badCheck != nil {
		detail = fmt.Sprintf("%s — %s", SanitizeText(badCheck.Name), truncateEllipsis(badCheck.Detail, max(width-22, 20)))
	}
	return m.styles.gutterAccent.Width(width).Render(strings.Join([]string{
		badge + m.styles.subtle.Render("  (5 → Health)"),
		m.styles.muted.Render(detail),
	}, "\n"))
}

func (m Model) renderHomeRightColumn(width int) string {
	mode := m.activeMode()
	brainVal := m.styles.badgeMuted.Render("stopped")
	if m.snap.BrainEngine.Online {
		brainVal = m.styles.badgeOK.Render("● running") + m.styles.muted.Render(fmt.Sprintf(" · %d spaces", len(m.snap.Spaces)))
	}
	rulesVal := m.styles.badgeMuted.Render("stopped")
	if m.snap.RulesEngine.Online {
		armTag := fmt.Sprintf("%d system rules", len(m.snap.Rules))
		if len(m.snap.ArmedRules) > 0 {
			armTag = "ARMED · " + armTag
		}
		rulesVal = m.styles.badgeOK.Render("● ") + m.styles.muted.Render(armTag)
	}
	agentsVal := m.styles.muted.Render("none armed (press 5 → Enter)")
	if len(m.snap.ArmedRules) > 0 {
		agentsVal = m.styles.valueStrong.Render(truncateEllipsis(strings.Join(m.snap.ArmedRules, ", "), max(width-12, 16)))
	}

	lines := []string{
		m.styles.sectionTitle.Render("Protection"),
		m.styles.label.Render("Mode    ") + m.styles.valueStrong.Render(string(mode)) + m.styles.subtle.Render(" (Shift+Tab)"),
		m.styles.label.Render("Brain   ") + brainVal,
		m.styles.label.Render("Rules   ") + rulesVal,
		m.styles.label.Render("Agents  ") + agentsVal,
	}

	if len(m.snap.SpaceRuleBooks) > 0 {
		lines = append(lines, "", m.styles.sectionTitle.Render(fmt.Sprintf("Project Rule Spaces (%d)", len(m.snap.SpaceRuleBooks)))+m.styles.subtle.Render("  (3 → Rules)"))
		for i := 0; i < min(len(m.snap.SpaceRuleBooks), 4); i++ {
			b := m.snap.SpaceRuleBooks[i]
			counts := formatSpaceRuleCounts(len(b.Rules), len(b.Facts))
			lines = append(lines, "  "+m.styles.value.Render(truncateEllipsis(b.Space, 20))+m.styles.subtle.Render("  "+counts))
		}
	}

	lines = append(lines,
		"",
		m.styles.sectionTitle.Render("Quick Keys"),
		"  "+m.styles.keyHint.Render("Tab")+m.styles.muted.Render("  Next tab · ")+m.styles.keyHint.Render("1–5")+m.styles.muted.Render(" Jump · ")+m.styles.keyHint.Render("←→")+m.styles.muted.Render(" Sidebar / list"),
		"  "+m.styles.keyHint.Render("t  ")+m.styles.muted.Render("  Test a command against live Rules"),
		"  "+m.styles.keyHint.Render("/  ")+m.styles.muted.Render("  Search Brain or verify nektarr1…"),
		"  "+m.styles.keyHint.Render("n  ")+m.styles.muted.Render("  Save private note · ")+m.styles.keyHint.Render(":")+m.styles.muted.Render(" Commands"),
	)
	return strings.Join(lines, "\n")
}

func (m Model) renderHomeFeedLines(width, maxRows int) []string {
	liveTag := m.styles.badgeMuted.Render("polling")
	if m.sseCh != nil {
		liveTag = m.styles.badgeOK.Render("● live")
	}
	lines := []string{m.styles.sectionTitle.Render("Activity") + "  " + liveTag}
	if len(m.events) == 0 {
		lines = append(lines, m.styles.subtle.Render("  Listening for live agent recalls, auto-saves, and rule checks…"))
		return lines
	}
	cur := clampInt(m.cursors[TabHome], 0, len(m.events)-1)
	start := max(cur-maxRows+1, 0)
	end := min(start+maxRows, len(m.events))
	for i := start; i < end; i++ {
		ev := m.events[i]
		ts := m.styles.subtle.Render(ev.At.Format("15:04:05"))
		badge := m.styles.badgeInfo.Render("LIVE")
		switch ev.Kind {
		case "action":
			badge = m.styles.badgeOK.Render("DONE")
		case "alert":
			badge = m.styles.badgeBad.Render("ERR ")
		}
		row := fmt.Sprintf("%s  %s  %-10s  %s", ts, badge, truncateEllipsis(ev.Topic, 10), truncateEllipsis(ev.Summary, max(width-34, 14)))
		if i == cur {
			lines = append(lines, m.styles.rowSelected.Render("▸ "+row))
		} else {
			lines = append(lines, m.styles.rowNormal.Render("  "+row))
		}
	}
	return lines
}

func resolveLatestSummary(snap Snapshot) string {
	if s := strings.TrimSpace(snap.Impact.LatestTitle); s != "" && !isLikelyUUID(s) {
		return s
	}
	for _, ses := range snap.Sessions {
		if g := strings.TrimSpace(ses.PromptGoal); g != "" && !isLikelyUUID(g) {
			return g
		}
		if o := strings.TrimSpace(ses.OutcomeSummary); o != "" && !isLikelyUUID(o) {
			return o
		}
	}
	if sp := strings.TrimSpace(snap.Impact.LatestSpace); sp != "" && !isLikelyUUID(sp) {
		return "Latest session in " + sp
	}
	return ""
}

func formatSpaceRuleCounts(rules, facts int) string {
	var parts []string
	if rules == 1 {
		parts = append(parts, "1 rule")
	} else if rules > 1 {
		parts = append(parts, fmt.Sprintf("%d rules", rules))
	}
	if facts == 1 {
		parts = append(parts, "1 fact")
	} else if facts > 1 {
		parts = append(parts, fmt.Sprintf("%d facts", facts))
	}
	if len(parts) == 0 {
		return "empty"
	}
	return strings.Join(parts, " · ")
}
