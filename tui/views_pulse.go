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
	case TabReceipts:
		body = m.renderReceiptsTab(w, contentHeight)
	case TabHistory:
		body = m.renderHistoryTab(w, contentHeight)
	case TabAgents:
		body = m.renderAgentsTab(w, contentHeight)
	case TabSettings:
		body = m.renderSettingsTab(w, contentHeight)
	default:
		body = m.renderPulseTab(w, contentHeight)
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
			right += m.styles.badgeWarn.Render("starting engines…")
		} else if m.refreshing {
			right += m.styles.badgeWarn.Render("syncing…")
		} else if !m.snap.FetchedAt.IsZero() {
			right += m.styles.subtle.Render(m.snap.FetchedAt.Format("15:04:05"))
		}
		gap := max(width-lipgloss.Width(left)-lipgloss.Width(right)-1, 1)
		return left + strings.Repeat(" ", gap) + right
	}

	// Narrow terminals: place single-word nav strip cleanly on line 2.
	line1 := fmt.Sprintf(" %s %s  %s", ember, brand, netStyle.Render(netName))
	line2 := " " + tabs
	return line1 + "\n" + line2
}

func (m Model) renderTabStrip() string {
	items := make([]string, 0, len(dashboardTabs))
	for _, tab := range dashboardTabs {
		lbl := tab.Label
		switch tab.ID {
		case TabPulse:
			if len(m.snap.UndoQueue) > 0 {
				lbl += fmt.Sprintf("·%d", len(m.snap.UndoQueue))
			}
		case TabRules:
			if len(m.snap.Escalations) > 0 {
				lbl += fmt.Sprintf("!%d", len(m.snap.Escalations))
			}
		case TabSettings:
			if m.snap.Doctor.Verdict == "red" {
				lbl += "!"
			}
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
		m.styles.keyHint.Render("  1–7 / Tab / ← →   ") + m.styles.value.Render("Switch views (Pulse · Brain · Rules · Receipts · History · Agents · Settings)"),
		m.styles.keyHint.Render("  ↑ ↓ / j k         ") + m.styles.value.Render("Move selection"),
		m.styles.keyHint.Render("  Enter / o         ") + m.styles.value.Render("Expand / collapse details, Mangle clauses, Merkle & trace hashes"),
		m.styles.keyHint.Render("  v                 ") + m.styles.value.Render("Cycle sub-view inside current tab"),
		m.styles.keyHint.Render("  /                 ") + m.styles.value.Render("Search Brain or paste nektarr1… to verify (on-demand)"),
		m.styles.keyHint.Render("  :                 ") + m.styles.value.Render("Open command palette (:sync, :doctor, :backup, :protect, :kill…)"),
		m.styles.keyHint.Render("  n                 ") + m.styles.value.Render("Save a private note into Brain"),
		m.styles.keyHint.Render("  s                 ") + m.styles.value.Render("Start local Brain & Rules engines (nektar up)"),
		m.styles.keyHint.Render("  u / Esc Esc       ") + m.styles.value.Render("Instant Undo inside 5-minute window"),
		m.styles.keyHint.Render("  y                 ") + m.styles.value.Render("Copy full selected receipt, note, rule, or hash"),
		m.styles.keyHint.Render("  Shift+Tab         ") + m.styles.value.Render("Cycle Rule mode (Guardrail ↔ Strict ↔ Freeze ↔ Offline)"),
		m.styles.keyHint.Render("  m / p / d         ") + m.styles.value.Render("Toggle Mangle (Rules) · Open Proof Card (Receipts) · Run Doctor (Settings)"),
		m.styles.keyHint.Render("  a / x             ") + m.styles.value.Render("Allow / Deny pending escalation inline"),
		m.styles.keyHint.Render("  r / t / q         ") + m.styles.value.Render("Refresh data · Toggle Fullscreen/Inline · Quit"),
		"",
		m.styles.subtle.Render("  Press Esc, ?, or Enter to close"),
	}
	return m.styles.helpPanel.Render(strings.Join(lines, "\n"))
}

func (m Model) renderPulseTab(width, height int) string {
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
		lines = append(lines, m.renderPulseSummaryLines(leftW)...)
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
	lines = append(lines, m.renderPulseFeedLines(leftW, feedRows)...)

	master := strings.Join(lines, "\n")
	if m.isSplitLayout(innerW) {
		detail := m.renderPulseInspector(rightW)
		return lipgloss.NewStyle().Padding(0, 2).Render(m.renderMasterDetail(innerW, height, master, detail))
	}
	return lipgloss.NewStyle().Padding(0, 2).Render(master)
}

func (m Model) renderPulseInspector(width int) string {
	mode := m.activeMode()
	brainVal := m.styles.badgeMuted.Render("stopped") + m.styles.subtle.Render(" (s to start)")
	if m.snap.BrainEngine.Online {
		brainVal = m.styles.badgeOK.Render("running") + m.styles.muted.Render(fmt.Sprintf(" · %d spaces · %d sessions", len(m.snap.Spaces), m.snap.BrainEngine.SessionCount))
	}
	rulesVal := m.styles.badgeMuted.Render("stopped")
	if m.snap.RulesEngine.Online {
		rulesVal = m.styles.badgeOK.Render("running") + m.styles.muted.Render(fmt.Sprintf(" · %d active rules", len(m.snap.Rules)))
	}
	agentsVal := m.styles.muted.Render("none armed yet (press 6 → Enter)")
	if len(m.snap.ArmedRules) > 0 {
		agentsVal = m.styles.valueStrong.Render(truncateEllipsis(strings.Join(m.snap.ArmedRules, ", "), max(width-12, 16)))
	}
	lines := []string{
		m.styles.sectionTitle.Render("Cockpit Overview"),
		"",
		m.styles.label.Render("Mode    ") + m.styles.valueStrong.Render(string(mode)) + m.styles.subtle.Render(" (Shift+Tab)"),
		m.styles.label.Render("Brain   ") + brainVal,
		m.styles.label.Render("Rules   ") + rulesVal,
		m.styles.label.Render("Agents  ") + agentsVal,
		"",
		m.styles.sectionTitle.Render("Quick Keys"),
		"  " + m.styles.keyHint.Render("1–7") + m.styles.muted.Render("  Switch tabs (Brain · Rules · Receipts · Agents…)"),
		"  " + m.styles.keyHint.Render("/  ") + m.styles.muted.Render("  Search Brain or verify a nektarr1… token"),
		"  " + m.styles.keyHint.Render("n  ") + m.styles.muted.Render("  Save a private note into encrypted Brain"),
		"  " + m.styles.keyHint.Render(":  ") + m.styles.muted.Render("  Command palette (:sync, :doctor, :backup…)"),
	}
	return strings.Join(lines, "\n")
}

func (m Model) renderPulseSummaryLines(width int) []string {
	brainStatus := m.styles.badgeMuted.Render("Brain ○ stopped") + m.styles.subtle.Render(" (s to start)")
	if m.snap.BrainEngine.Online {
		brainStatus = m.styles.badgeOK.Render("Brain ●") + m.styles.muted.Render(fmt.Sprintf(" %s (%d spaces · %d sessions)",
			shortHost(m.snap.BrainEngine.URL), len(m.snap.Spaces), m.snap.BrainEngine.SessionCount))
	}
	rulesStatus := m.styles.badgeMuted.Render("Rules ○ stopped")
	if m.snap.RulesEngine.Online {
		armTag := fmt.Sprintf("%d active", len(m.snap.Rules))
		if len(m.snap.ArmedRules) > 0 {
			armTag = "ARMED · " + armTag
		}
		rulesStatus = m.styles.badgeOK.Render("Rules ●") + m.styles.muted.Render(fmt.Sprintf(" %s (%s)",
			shortHost(m.snap.RulesEngine.URL), armTag))
	}

	st := m.snap.Impact
	todayLine := m.styles.muted.Render("Ready — verified fixes auto-save as your agents work")
	if st.TotalSessions > 0 {
		todayLine = m.styles.valueStrong.Render(fmt.Sprintf("%d verified today", st.VerifiedToday)) +
			m.styles.muted.Render(fmt.Sprintf(" · %d dead-ends filtered · %d× reused (~%d steps saved)",
				st.DiscardedToday, st.TotalReuses, st.EstimatedSavedSteps))
	}

	h := m.snap.Hygiene
	zonesLine := m.styles.renderZoneBadge("Public") + "  " +
		m.styles.renderZoneBadge("Working Memory") + "  " +
		m.styles.renderZoneBadge("Locked Vault")
	if h.Available {
		drift := m.styles.badgeOK.Render("0 drifted")
		if h.DriftedNotes > 0 {
			drift = m.styles.badgeWarn.Render(fmt.Sprintf("%d drifted", h.DriftedNotes))
		}
		zonesLine = fmt.Sprintf("%s %d  ·  %s %d  ·  %s %d  ·  %s  ·  %s",
			m.styles.renderZoneBadge("Public"), h.PublicNotes,
			m.styles.renderZoneBadge("Working Memory"), h.WorkingMemoryNotes,
			m.styles.renderZoneBadge("Locked Vault"), h.LockedVaultNotes,
			drift,
			m.styles.muted.Render(fmt.Sprintf("%d anchored", h.SettledAnchors)),
		)
	}

	lines := []string{
		m.styles.label.Render("Status  ") + brainStatus + m.styles.subtle.Render("  ·  ") + rulesStatus,
		m.styles.label.Render("Today   ") + todayLine,
		m.styles.label.Render("Zones   ") + zonesLine,
	}
	if st.LatestTitle != "" {
		lines = append(lines,
			m.styles.label.Render("Latest  ")+m.styles.value.Render(truncateEllipsis(st.LatestTitle, max(width-24, 16)))+
				m.styles.subtle.Render("  (4 → p proof)"),
		)
	}
	return lines
}

func (m Model) renderPulseFeedLines(width, maxRows int) []string {
	liveTag := m.styles.badgeMuted.Render("polling")
	if m.sseCh != nil {
		liveTag = m.styles.badgeOK.Render("● live")
	}
	lines := []string{m.styles.sectionTitle.Render("Activity") + "  " + liveTag}
	if len(m.events) == 0 {
		lines = append(lines, m.styles.subtle.Render("  Listening for live agent recalls, auto-saves, and rule checks…"))
		return lines
	}
	cur := clampInt(m.cursors[TabPulse], 0, len(m.events)-1)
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
		row := fmt.Sprintf("%s  %s  %-12s  %s", ts, badge, truncateEllipsis(ev.Topic, 12), truncateEllipsis(ev.Summary, max(width-36, 16)))
		if i == cur {
			lines = append(lines, m.styles.rowSelected.Render("▸ "+row))
		} else {
			lines = append(lines, m.styles.rowNormal.Render("  "+row))
		}
	}
	return lines
}
