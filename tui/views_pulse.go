package tui

import (
	"fmt"
	"strings"
	"time"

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
	case TabReceipts:
		body = m.renderReceiptsTab(w, contentHeight)
	case TabWallet:
		body = m.renderWalletTab(w, contentHeight)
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
	tabs := m.visibleTabs()
	items := make([]string, 0, len(tabs))
	for _, tab := range tabs {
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
		m.styles.keyHint.Render("  1–5 / Tab / [ ]   ") + m.styles.value.Render("Switch top tabs (Home · Brain · Rules · Receipts · Agents)"),
		m.styles.keyHint.Render("  ← → / h l         ") + m.styles.value.Render("Move focus between Scope Sidebar and Main List"),
		m.styles.keyHint.Render("  ↑ ↓ / j k         ") + m.styles.value.Render("Select scope or list item (live preview on right)"),
		m.styles.keyHint.Render("  Enter / →         ") + m.styles.value.Render("Open folder · Reveal Locked Vault · Arm pack · Connect agent"),
		m.styles.keyHint.Render("  h (in Brain)      ") + m.styles.value.Render("Toggle a Space's files ↔ who changed what (history)"),
		m.styles.keyHint.Render("  t                 ") + m.styles.value.Render("Live Rule Tester — dry-run a command or query against Rules"),
		m.styles.keyHint.Render("  /                 ") + m.styles.value.Render("Search Brain or paste nektarr1… to verify offline"),
		m.styles.keyHint.Render("  n                 ") + m.styles.value.Render("Save a private note into the selected Space"),
		m.styles.keyHint.Render("  $                 ") + m.styles.value.Render("Sell a Space's Public notes (or stop selling)"),
		m.styles.keyHint.Render("  + / x (Home)      ") + m.styles.value.Render("Add a todo (@space to target) · Tick a todo / dismiss an alert"),
		m.styles.keyHint.Render("  :                 ") + m.styles.value.Render("Command palette (:test, :sync, :doctor, :backup, :protect, :kill…)"),
		m.styles.keyHint.Render("  Shift+Tab         ") + m.styles.value.Render("Cycle Rule mode (Guardrail ↔ Strict ↔ Freeze ↔ Offline)"),
		m.styles.keyHint.Render("  m / p / d / y     ") + m.styles.value.Render("Raw Mangle (Rules) · Export HTML receipt · Health check · Copy full item"),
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
			m.styles.gutterAccent.Width(leftW).Render(strings.Join([]string{
				m.styles.badgeWarn.Render("● Starting Brain & Rules in background…"),
				m.styles.muted.Render("Live data will appear automatically in a moment."),
			}, "\n")),
		)
	case !m.snap.RulesEngine.Online && !m.snap.BrainEngine.Online:
		lines = append(lines,
			m.styles.gutterAccent.Width(leftW).Render(strings.Join([]string{
				m.styles.badgeWarn.Render("● Local engines stopped"),
				m.styles.value.Render("Press ") + m.styles.keyHint.Render("s") + m.styles.value.Render(" to start Brain & Rules, or run ") + m.styles.keyHint.Render("nektar setup") + m.styles.value.Render(" to wire your AI agents."),
				m.styles.muted.Render("Try the 60-second live demo anytime with `nektar demo -open`."),
			}, "\n")),
		)
	default:
		lines = append(lines, m.renderHomeActionList(leftW, height)...)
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

	master := strings.Join(lines, "\n")
	right := m.renderHomeRightColumn(rightW)
	if m.isSplitLayout(innerW) {
		return lipgloss.NewStyle().Padding(0, 2).Render(m.renderMasterDetail(innerW, height, master, right))
	}
	return lipgloss.NewStyle().Padding(0, 2).Render(master + "\n\n" + right)
}

// renderHomeActionList renders ALERTS (only when any) and TODOS as one selectable list.
func (m Model) renderHomeActionList(width, height int) []string {
	rows := m.homeRows()
	cur := clampInt(m.cursors[TabHome], 0, max(len(rows)-1, 0))
	selected := func(i int, text string) string {
		if i == cur {
			return m.styles.rowSelected.Render("▸ " + text)
		}
		return m.styles.rowNormal.Render("  " + text)
	}
	var lines []string
	alerts := m.visibleAlerts()
	if len(alerts) > 0 {
		lines = append(lines, m.styles.badgeBad.Render(fmt.Sprintf("ALERTS (%d)", len(alerts))))
		for i, a := range alerts {
			glyph := m.styles.badgeBad.Render("!")
			if a.Kind == "secret" || a.Kind == "blocked" {
				glyph = m.styles.badgeWarn.Render("!")
			}
			lines = append(lines, selected(i, glyph+" "+m.styles.valueStrong.Render(truncateEllipsis(a.Title, max(width-6, 16)))))
			if i == cur && a.Detail != "" {
				lines = append(lines, "    "+m.styles.muted.Render(truncateEllipsis(a.Detail, max(width-6, 16))))
			}
		}
		lines = append(lines, "")
	}

	todos := m.homeTodos()
	title := m.styles.sectionTitle.Render("TODOS")
	if len(todos) > 0 {
		title += m.styles.subtle.Render(fmt.Sprintf(" (%d)", len(todos)))
	}
	lines = append(lines, title)
	switch {
	case !m.todosLoaded && m.todosErr != "":
		lines = append(lines, m.styles.badgeWarn.Render("  ● "+m.todosErr))
	case !m.todosLoaded:
		lines = append(lines, m.styles.subtle.Render("  Loading todos…"))
	case len(todos) == 0:
		lines = append(lines,
			m.styles.muted.Render("  Nothing to do. Press ")+m.styles.keyHint.Render("+")+m.styles.muted.Render(" to add a todo —"),
			m.styles.muted.Render("  agents add theirs automatically in their handoffs."))
	}
	lastSpace := ""
	shown := min(len(todos), homeTodoLimit)
	for i := 0; i < shown; i++ {
		t := todos[i]
		if t.Space != lastSpace {
			lines = append(lines, "  "+m.styles.label.Render(SanitizeText(t.Space)))
			lastSpace = t.Space
		}
		who := "you"
		if t.Source == "agent" {
			who = "agent"
		}
		text := truncateEllipsis(SanitizeText(t.Text), max(width-16, 12))
		pad := strings.Repeat(" ", max(width-10-len([]rune(text))-len(who), 1))
		lines = append(lines, selected(len(alerts)+i, "☐ "+m.styles.value.Render(text)+pad+m.styles.subtle.Render(who)))
	}
	if len(todos) > shown {
		lines = append(lines, m.styles.subtle.Render(fmt.Sprintf("  +%d more in Brain → todos.md", len(todos)-shown)))
	}
	if maxLines := max(height-2, 6); len(lines) > maxLines {
		lines = lines[:maxLines]
	}
	return lines
}

func (m Model) renderHomeRightColumn(width int) string {
	st := m.snap.Impact
	blocked := 0
	cutoff := time.Now().Add(-24 * time.Hour).UnixMilli()
	for _, r := range m.snap.Receipts {
		if v := strings.ToUpper(r.Verdict); (v == "DENIED" || v == "BLOCKED") && r.TimestampMS >= cutoff {
			blocked++
		}
	}
	today := m.styles.valueStrong.Render(fmt.Sprintf("%d verified", st.VerifiedToday)) +
		m.styles.muted.Render(fmt.Sprintf(" · %d blocked · %d× reused", blocked, st.TotalReuses))
	lines := []string{
		m.styles.sectionTitle.Render("TODAY"),
		m.styles.label.Render("Work    ") + today,
	}
	if m.snap.Wallet.Summary.TodayIn > 0 || len(m.snap.Wallet.Selling) > 0 {
		earned := m.styles.muted.Render("No payments yet")
		if m.snap.Wallet.Summary.TodayIn > 0 || m.snap.Wallet.Summary.CountIn > 0 {
			earned = m.styles.badgeOK.Render(formatSats(m.snap.Wallet.Summary.TodayIn) + " today")
		}
		lines = append(lines, m.styles.label.Render("Earned  ")+earned)
	}
	if latest := resolveLatestSummary(m.snap); latest != "" {
		lines = append(lines, m.styles.label.Render("Latest  ")+m.styles.value.Render(truncateEllipsis(latest, max(width-10, 16))))
	}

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
	lines = append(lines,
		"",
		m.styles.sectionTitle.Render("PROTECTION"),
		m.styles.label.Render("Mode    ")+m.styles.valueStrong.Render(string(mode))+m.styles.subtle.Render(" (Shift+Tab)"),
		m.styles.label.Render("Brain   ")+brainVal,
		m.styles.label.Render("Rules   ")+rulesVal,
		m.styles.label.Render("Agents  ")+agentsVal,
	)
	return strings.Join(lines, "\n")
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
