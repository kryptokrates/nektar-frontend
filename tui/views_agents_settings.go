package tui

import (
	"fmt"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
)

func (m Model) renderAgentsTab(width, height int) string {
	innerW := max(width-4, 52)
	sideW, mainW, detailW := m.threeColWidths(innerW)

	top := m.renderAgentsStatusBar(innerW)
	bodyH := max(height-3, 5)

	healthBadge := "—"
	healthAlert := false
	if m.snap.Doctor.Available {
		switch m.snap.Doctor.Verdict {
		case "green":
			healthBadge = "PASS"
		case "amber":
			healthBadge = "WARN"
			healthAlert = true
		case "red":
			healthBadge = "FAIL"
			healthAlert = true
		}
	}

	entries := []sidebarEntry{
		{Header: "AGENTS & SYSTEM"},
		{Label: "AI Agents", Count: fmt.Sprintf("%d", len(m.snap.Agents))},
		{Label: "Health", Count: healthBadge, Alert: healthAlert},
		{Label: "Sync & Backups"},
		{Label: "Hubs", Count: fmt.Sprintf("%d", len(m.snap.Hubs))},
	}
	sidebar := m.renderSidebarColumn(sideW, bodyH, entries, m.agentsSec, m.paneFocus == focusSidebar)

	var main, detail string
	switch m.agentsSec {
	case 1:
		main, detail = m.renderHealthChecksPane(mainW, detailW, bodyH)
	case 2:
		main, detail = m.renderSyncBackupPane(mainW, detailW)
	case 3:
		main, detail = m.renderHubsPane(mainW, detailW, bodyH)
	default:
		main, detail = m.renderAIAgentsPane(mainW, detailW, bodyH)
	}

	return lipgloss.NewStyle().Padding(0, 2).Render(top + "\n\n" + m.renderFinderLayout(innerW, bodyH, sidebar, main, detail))
}

func (m Model) renderAgentsStatusBar(width int) string {
	docked, armed := 0, 0
	for _, a := range m.snap.Agents {
		if a.Docked {
			docked++
		}
		if a.RulesArmed {
			armed++
		}
	}
	left := m.styles.sectionTitle.Render("Agents") + "  " +
		m.styles.badgeOK.Render(fmt.Sprintf("%d connected", docked)) +
		m.styles.muted.Render(" · ") +
		m.styles.badgeWarn.Render(fmt.Sprintf("%d protected", armed))
	right := m.styles.subtle.Render("←→ pane · Enter connect · d health")
	if lipgloss.Width(left)+lipgloss.Width(right)+2 <= width {
		gap := max(width-lipgloss.Width(left)-lipgloss.Width(right), 2)
		return left + strings.Repeat(" ", gap) + right
	}
	return left
}

func (m Model) renderAIAgentsPane(mainW, detailW, maxHeight int) (main, detail string) {
	lines := []string{
		m.styles.sectionTitle.Render(fmt.Sprintf("Connected AI Agents (%d)", len(m.snap.Agents))),
		m.styles.subtle.Render(fmt.Sprintf("  %-14s %-10s %s", "AGENT", "BRAIN", "RULES")),
	}
	if len(m.snap.Agents) == 0 {
		lines = append(lines,
			"",
			m.styles.muted.Render("  No AI agents detected yet (or Brain daemon stopped)."),
			m.styles.value.Render("  Press ")+m.styles.keyHint.Render("s")+m.styles.value.Render(" to start engines, or run `")+m.styles.keyHint.Render("nektar setup")+m.styles.value.Render("`."),
		)
		return strings.Join(lines, "\n"), m.styles.muted.Render("Supports Claude Code, Cursor, Codex CLI, Gemini CLI, Hermes, and OpenClaw.")
	}

	cur := clampInt(m.cursors[TabAgents], 0, len(m.snap.Agents)-1)
	maxRows := max(maxHeight-3, 3)
	start := max(cur-maxRows+1, 0)
	end := min(start+maxRows, len(m.snap.Agents))

	for i := start; i < end; i++ {
		a := m.snap.Agents[i]
		brainBadge := m.styles.badgeMuted.Render("available ")
		if a.Docked {
			brainBadge = m.styles.badgeOK.Render("CONNECTED ")
		}
		rulesBadge := m.styles.badgeMuted.Render("unarmed")
		if a.RulesArmed {
			rulesBadge = m.styles.badgeWarn.Render("ARMED  ")
		}
		row := fmt.Sprintf("%-14s %s %s",
			truncateEllipsis(firstNonEmpty(a.Label, a.ID), min(14, max(mainW-22, 10))),
			brainBadge,
			rulesBadge,
		)
		if i == cur && m.paneFocus == focusMain {
			lines = append(lines, m.styles.rowSelected.Render("▸ "+row))
		} else if i == cur {
			lines = append(lines, m.styles.valueStrong.Render("● "+row))
		} else {
			lines = append(lines, m.styles.rowNormal.Render("  "+row))
		}
	}

	return strings.Join(lines, "\n"), m.renderAgentDetailBody(m.snap.Agents[cur], detailW)
}

func (m Model) renderAgentDetailBody(a AgentItem, width int) string {
	hooksState := "unknown"
	if a.HooksEnabled != nil {
		if *a.HooksEnabled {
			hooksState = "enabled"
		} else {
			hooksState = "disabled"
		}
	}
	lastHook := "not seen yet"
	if a.LastSeenAt > 0 {
		lastHook = formatAgeShort(time.Since(time.UnixMilli(a.LastSeenAt))) + " ago"
	}
	nextAction := "Connected & protected. Press Enter to reconcile/update."
	switch {
	case !a.Docked:
		nextAction = "Press Enter to connect & arm " + SanitizeText(firstNonEmpty(a.Label, a.ID))
	case a.Docked && a.LastSeenAt == 0 && a.HooksEnabled != nil && *a.HooksEnabled:
		nextAction = "Restart " + SanitizeText(firstNonEmpty(a.Label, a.ID)) + " once so hooks fire."
	case !a.RulesArmed:
		nextAction = "Press Enter to arm Rules for " + SanitizeText(firstNonEmpty(a.Label, a.ID))
	}
	valW := max(width-11, 16)
	return strings.Join([]string{
		m.styles.sectionTitle.Render("Agent · " + SanitizeText(firstNonEmpty(a.Label, a.ID))),
		"",
		m.styles.label.Render("Health   ") + m.styles.value.Render(firstNonEmpty(SanitizeText(a.Health), "ready")),
		m.styles.label.Render("Hooks    ") + m.styles.value.Render(fmt.Sprintf("%s · %d sessions", hooksState, a.Calls)),
		m.styles.label.Render("Last hit ") + m.styles.muted.Render(lastHook),
		m.styles.label.Render("Action   ") + m.styles.keyHint.Render(truncateEllipsis(nextAction, valW)),
	}, "\n")
}

func (m Model) renderHealthChecksPane(mainW, detailW, maxHeight int) (main, detail string) {
	docBadge := m.styles.badgeMuted.Render("—")
	if m.snap.Doctor.Available {
		switch m.snap.Doctor.Verdict {
		case "green":
			docBadge = m.styles.badgeOK.Render("PASS")
		case "amber":
			docBadge = m.styles.badgeWarn.Render("WARN")
		case "red":
			docBadge = m.styles.badgeBad.Render("FAIL")
		}
	}
	lines := []string{
		m.styles.sectionTitle.Render(fmt.Sprintf("Health Checks (%d)", len(m.snap.Doctor.Checks))) + "  " + docBadge,
	}
	if !m.walletTabVisible() {
		lines = append(lines, m.styles.subtle.Render("Wallet: off (free mode)"))
	}
	checks := m.snap.Doctor.Checks
	if len(checks) == 0 {
		lines = append(lines, "", m.styles.muted.Render("  Press d to run live health diagnostics."))
		return strings.Join(lines, "\n"), m.styles.muted.Render("Doctor verifies local daemons, hooks, credentials, and Brain hygiene.")
	}
	cur := clampInt(m.cursors[TabAgents], 0, len(checks)-1)
	maxRows := max(maxHeight-2, 3)
	start := max(cur-maxRows+1, 0)
	end := min(start+maxRows, len(checks))

	for i := start; i < end; i++ {
		c := checks[i]
		row := fmt.Sprintf("%s %-16s %s",
			m.renderDoctorStatus(c.Status),
			truncateEllipsis(c.Name, 16),
			truncateEllipsis(c.Detail, max(mainW-27, 10)),
		)
		if i == cur && m.paneFocus == focusMain {
			lines = append(lines, m.styles.rowSelected.Render("▸ "+row))
		} else if i == cur {
			lines = append(lines, m.styles.valueStrong.Render("● "+row))
		} else {
			lines = append(lines, m.styles.rowNormal.Render("  "+row))
		}
	}
	return strings.Join(lines, "\n"), m.renderDoctorCheckDetail(checks[cur], detailW)
}

func (m Model) renderDoctorCheckDetail(c DoctorCheckItem, width int) string {
	detailLines := []string{
		m.styles.sectionTitle.Render("Check · "+SanitizeText(c.Name)) + "  " + m.renderDoctorStatus(c.Status),
		"",
		m.styles.value.Render(truncateEllipsis(c.Detail, max(width*3, 80))),
	}
	if len(m.snap.Doctor.NextSteps) > 0 {
		detailLines = append(detailLines, "", m.styles.keyHint.Render("Fix: ")+m.styles.value.Render(truncateEllipsis(m.snap.Doctor.NextSteps[0], max(width-8, 16))))
	}
	detailLines = append(detailLines, "", m.styles.subtle.Render("Press d to re-run health diagnostics"))
	return strings.Join(detailLines, "\n")
}

func (m Model) renderDoctorStatus(st string) string {
	switch strings.ToLower(strings.TrimSpace(st)) {
	case "green":
		return m.styles.badgeOK.Render("[PASS]")
	case "amber":
		return m.styles.badgeWarn.Render("[WARN]")
	case "red":
		return m.styles.badgeBad.Render("[FAIL]")
	default:
		return m.styles.badgeMuted.Render("[INFO]")
	}
}

func (m Model) renderSyncBackupPane(mainW, detailW int) (main, detail string) {
	netName := strings.ToUpper(firstNonEmpty(m.snap.Network, m.cfg.Network, "main"))
	killBadge := m.styles.badgeOK.Render("OFF")
	if m.snap.RulesEngine.KillSwitch {
		killBadge = m.styles.badgeBad.Render("ENGAGED")
	}
	bkState := m.styles.muted.Render("unconfigured")
	if m.snap.Backup.Configured {
		bkState = m.styles.badgeOK.Render(fmt.Sprintf("%d saved (%s)", m.snap.Backup.Count, m.snap.Backup.LastAt))
	}
	sy := m.snap.Sync
	syncState := m.styles.muted.Render("offline")
	if sy.Available {
		if sy.Paired {
			syncState = m.styles.badgeOK.Render(fmt.Sprintf("paired (%d) · %s · %s", sy.Devices, sy.Transport, sy.LastSync))
		} else {
			syncState = m.styles.muted.Render("single device (`nektar sync pair`)")
		}
	}
	modeNote := string(m.activeMode())
	if len(m.snap.Discipline.FreezePaths) > 0 {
		modeNote += " [" + strings.Join(m.snap.Discipline.FreezePaths, ", ") + "]"
	}

	mainLines := []string{
		m.styles.sectionTitle.Render("Node, Sync & Backups"),
		"",
		m.styles.label.Render("Network ") + m.styles.valueStrong.Render(netName),
		m.styles.label.Render("DataDir ") + m.styles.muted.Render(truncateEllipsis(m.cfg.DataDir, max(mainW-10, 18))),
		m.styles.label.Render("Mode    ") + m.styles.valueStrong.Render(modeNote) + m.styles.subtle.Render(" (Shift+Tab)"),
		m.styles.label.Render("Kill    ") + killBadge + m.styles.subtle.Render(" (:kill)"),
		m.styles.label.Render("Sync    ") + syncState,
		m.styles.label.Render("Backups ") + bkState,
	}

	runtimeLines := []string{m.styles.sectionTitle.Render("Runtime & Actions"), ""}
	if mt := m.snap.Metrics; mt.Available {
		runtimeLines = append(runtimeLines,
			m.styles.label.Render("Uptime  ")+m.styles.value.Render(formatUptime(mt.UptimeSeconds)),
			m.styles.label.Render("Memory  ")+m.styles.value.Render(fmt.Sprintf("%s · %.0f goroutines", formatBytesHuman(mt.HeapAllocBytes), mt.Goroutines)),
			m.styles.label.Render("Disk    ")+m.styles.value.Render(fmt.Sprintf("%s free (%.0f%%)", formatBytesHuman(mt.DiskFreeBytes), mt.DiskFreeRatio*100)),
			m.styles.label.Render("SPV Tip ")+m.styles.muted.Render(fmt.Sprintf("#%d", int64(mt.SPVTipHeight))),
		)
	} else {
		runtimeLines = append(runtimeLines, m.styles.muted.Render("Local Rules daemon metrics unavailable."))
	}
	runtimeLines = append(runtimeLines,
		"",
		m.styles.keyHint.Render(":sync  ")+m.styles.muted.Render(truncateEllipsis("Trigger multi-device E2E sync now", max(detailW-9, 16))),
		m.styles.keyHint.Render(":backup")+m.styles.muted.Render(truncateEllipsis(" Create encrypted WAL backup now", max(detailW-9, 16))),
		m.styles.keyHint.Render(":kill  ")+m.styles.muted.Render(truncateEllipsis(" Toggle emergency kill switch", max(detailW-9, 16))),
	)
	return strings.Join(mainLines, "\n"), strings.Join(runtimeLines, "\n")
}

func (m Model) renderHubsPane(mainW, detailW, maxHeight int) (main, detail string) {
	lines := []string{m.styles.sectionTitle.Render(fmt.Sprintf("Overlay Hubs (%d)", len(m.snap.Hubs)))}
	if len(m.snap.Hubs) == 0 {
		lines = append(lines, "", m.styles.muted.Render("  No Hubs reported (optional — join via `nektar hub join`)."))
		return strings.Join(lines, "\n"), m.styles.muted.Render("Nektar works 100% locally without any Hub.")
	}
	cur := clampInt(m.cursors[TabAgents], 0, len(m.snap.Hubs)-1)
	maxRows := max(maxHeight-2, 3)
	start := max(cur-maxRows+1, 0)
	end := min(start+maxRows, len(m.snap.Hubs))

	for i := start; i < end; i++ {
		h := m.snap.Hubs[i]
		badge := m.styles.badgeMuted.Render("[found]")
		switch {
		case h.Connected:
			badge = m.styles.badgeOK.Render("[LIVE] ")
		case !h.Reachable:
			badge = m.styles.badgeBad.Render("[down] ")
		}
		row := fmt.Sprintf("%s %-18s %dms",
			badge,
			truncateEllipsis(firstNonEmpty(h.Name, shortHost(h.URL)), min(18, max(mainW-16, 10))),
			h.LatencyMs,
		)
		if i == cur && m.paneFocus == focusMain {
			lines = append(lines, m.styles.rowSelected.Render("▸ "+row))
		} else if i == cur {
			lines = append(lines, m.styles.valueStrong.Render("● "+row))
		} else {
			lines = append(lines, m.styles.rowNormal.Render("  "+row))
		}
	}
	sel := m.snap.Hubs[cur]
	detail = strings.Join([]string{
		m.styles.sectionTitle.Render("Hub · " + SanitizeText(firstNonEmpty(sel.Name, shortHost(sel.URL)))),
		"",
		m.styles.label.Render("URL     ") + m.styles.value.Render(truncateEllipsis(sel.URL, max(detailW-10, 16))),
		m.styles.label.Render("Latency ") + m.styles.value.Render(fmt.Sprintf("%d ms", sel.LatencyMs)),
		m.styles.label.Render("Fee     ") + m.styles.muted.Render(firstNonEmpty(SanitizeText(sel.FeePreset), "standard")),
		"",
		m.styles.subtle.Render("Press y to copy Hub URL"),
	}, "\n")
	return strings.Join(lines, "\n"), detail
}
