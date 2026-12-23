package tui

import (
	"fmt"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
)

func (m Model) renderAgentsTab(width, height int) string {
	innerW := max(width-4, 52)
	leftW, rightW := m.splitWidths(innerW)
	docked, armed := 0, 0
	for _, a := range m.snap.Agents {
		if a.Docked {
			docked++
		}
		if a.RulesArmed {
			armed++
		}
	}
	top := fmt.Sprintf("%s  %s · %s  %s",
		m.styles.sectionTitle.Render("Agents"),
		m.styles.badgeOK.Render(fmt.Sprintf("%d connected", docked)),
		m.styles.badgeWarn.Render(fmt.Sprintf("%d protected", armed)),
		m.styles.subtle.Render("(Enter to connect / update)"),
	)

	lines := []string{
		top,
		"",
		m.styles.subtle.Render(fmt.Sprintf("  %-16s %-10s %-9s %s", "AGENT", "BRAIN", "RULES", "LAST HOOK")),
	}
	if len(m.snap.Agents) == 0 {
		lines = append(lines,
			"",
			m.styles.muted.Render("  No AI agents detected yet (or Brain daemon stopped)."),
			m.styles.value.Render("  Press ")+m.styles.keyHint.Render("s")+m.styles.value.Render(" to start engines, or run `")+m.styles.keyHint.Render("nektar setup")+m.styles.value.Render("`."),
		)
		return lipgloss.NewStyle().Padding(0, 2).Render(strings.Join(lines, "\n"))
	}

	cur := clampInt(m.cursors[TabAgents], 0, len(m.snap.Agents)-1)
	maxRows := max(height-4, 3)
	if !m.isSplitLayout(innerW) && m.expanded {
		maxRows = max(maxRows-5, 2)
	}
	start := max(cur-maxRows+1, 0)
	end := min(start+maxRows, len(m.snap.Agents))

	for i := start; i < end; i++ {
		a := m.snap.Agents[i]
		brainBadge := m.styles.badgeMuted.Render("available ")
		if a.Docked {
			brainBadge = m.styles.badgeOK.Render("CONNECTED ")
		}
		rulesBadge := m.styles.badgeMuted.Render("unarmed  ")
		if a.RulesArmed {
			rulesBadge = m.styles.badgeWarn.Render("ARMED    ")
		}
		lastHook := "not seen"
		if a.LastSeenAt > 0 {
			lastHook = formatAgeShort(time.Since(time.UnixMilli(a.LastSeenAt))) + " ago"
		} else if !a.Docked {
			lastHook = "—"
		}
		row := fmt.Sprintf("%-16s %s %s %s",
			truncateEllipsis(firstNonEmpty(a.Label, a.ID), 16),
			brainBadge,
			rulesBadge,
			truncateEllipsis(lastHook, max(leftW-40, 10)),
		)
		if i == cur {
			lines = append(lines, m.styles.rowSelected.Render("▸ "+row))
		} else {
			lines = append(lines, m.styles.rowNormal.Render("  "+row))
		}
	}

	master := strings.Join(lines, "\n")
	detail := m.renderAgentDetailBody(m.snap.Agents[cur], rightW)
	return lipgloss.NewStyle().Padding(0, 2).Render(m.renderMasterDetail(innerW, height, master, detail))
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
	nextAction := "Connected and protected. Press Enter to reconcile/update."
	switch {
	case !a.Docked:
		nextAction = "Press Enter to connect & arm " + SanitizeText(firstNonEmpty(a.Label, a.ID))
	case a.Docked && a.LastSeenAt == 0 && a.HooksEnabled != nil && *a.HooksEnabled:
		nextAction = "Restart " + SanitizeText(firstNonEmpty(a.Label, a.ID)) + " once so hooks fire."
	case !a.RulesArmed:
		nextAction = "Press Enter to arm Rules for " + SanitizeText(firstNonEmpty(a.Label, a.ID))
	}
	return strings.Join([]string{
		m.styles.sectionTitle.Render("Agent · " + SanitizeText(firstNonEmpty(a.Label, a.ID))),
		"",
		m.styles.label.Render("Health  ") + m.styles.value.Render(firstNonEmpty(SanitizeText(a.Health), "ready")),
		m.styles.label.Render("Hooks   ") + m.styles.value.Render(fmt.Sprintf("%s · %d sessions", hooksState, a.Calls)),
		m.styles.label.Render("Action  ") + m.styles.keyHint.Render(truncateEllipsis(nextAction, max(width-10, 16))),
	}, "\n")
}

func (m Model) renderSettingsTab(width, height int) string {
	innerW := max(width-4, 52)
	leftW, rightW := m.splitWidths(innerW)
	subBar := m.renderSettingsSubBar(innerW)

	if m.isSplitLayout(innerW) {
		listH := max(height-3, 5)
		var master string
		if m.settingsSubView == 1 {
			master = m.renderHubsList(leftW, listH)
		} else {
			master = m.renderDoctorChecksList(leftW, listH, false)
		}
		detail := m.renderSettingsOverview(rightW)
		if m.settingsSubView == 0 && len(m.snap.Doctor.Checks) > 0 {
			c := m.snap.Doctor.Checks[clampInt(m.cursors[TabSettings], 0, len(m.snap.Doctor.Checks)-1)]
			detail += "\n\n" + m.renderDoctorCheckDetail(c, rightW)
		}
		return lipgloss.NewStyle().Padding(0, 2).Render(subBar + "\n\n" + m.renderMasterDetail(innerW, listH, master, detail))
	}

	summary := m.renderSettingsOverview(innerW)
	listH := max(height-lipgloss.Height(summary)-4, 4)
	var body string
	if m.settingsSubView == 1 {
		body = m.renderHubsList(innerW, listH)
	} else {
		body = m.renderDoctorChecksList(innerW, listH, m.expanded)
	}
	return lipgloss.NewStyle().Padding(0, 2).Render(summary + "\n\n" + subBar + "\n" + body)
}

func (m Model) renderSettingsOverview(width int) string {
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
	runtimeVal := m.styles.muted.Render("daemon offline")
	if mt := m.snap.Metrics; mt.Available {
		runtimeVal = m.styles.value.Render(fmt.Sprintf("up %s · %s · %.0f goroutines · %s free (%.0f%%) · SPV #%d",
			formatUptime(mt.UptimeSeconds), formatBytesHuman(mt.HeapAllocBytes), mt.Goroutines,
			formatBytesHuman(mt.DiskFreeBytes), mt.DiskFreeRatio*100, int64(mt.SPVTipHeight)))
	}
	modeNote := string(m.activeMode())
	if len(m.snap.Discipline.FreezePaths) > 0 {
		modeNote += " [" + strings.Join(m.snap.Discipline.FreezePaths, ", ") + "]"
	}
	lines := []string{
		m.styles.label.Render("Node    ") + m.styles.valueStrong.Render(netName) + m.styles.muted.Render(" · "+truncateEllipsis(m.cfg.DataDir, max(width-36, 16))) +
			m.styles.subtle.Render("  ·  Kill ") + killBadge + m.styles.subtle.Render(" (:kill)"),
		m.styles.label.Render("Mode    ") + m.styles.valueStrong.Render(modeNote) + m.styles.subtle.Render(" (Shift+Tab)  ·  ") +
			m.styles.label.Render("Backups ") + bkState + m.styles.subtle.Render(" (:backup)"),
		m.styles.label.Render("Sync    ") + syncState + m.styles.subtle.Render(" (:sync)"),
		m.styles.label.Render("Runtime ") + runtimeVal,
	}
	return strings.Join(lines, "\n")
}

func (m Model) renderSettingsSubBar(width int) string {
	docBadge := m.styles.badgeMuted.Render("Doctor: —")
	if m.snap.Doctor.Available {
		switch m.snap.Doctor.Verdict {
		case "green":
			docBadge = m.styles.badgeOK.Render("Doctor: PASS")
		case "amber":
			docBadge = m.styles.badgeWarn.Render("Doctor: WARN")
		case "red":
			docBadge = m.styles.badgeBad.Render("Doctor: FAIL")
		}
	}
	sub0 := m.styles.muted.Render("○ Doctor")
	sub1 := m.styles.muted.Render(fmt.Sprintf("○ Hubs (%d)", len(m.snap.Hubs)))
	if m.settingsSubView == 0 {
		sub0 = m.styles.badgeWarn.Render("● Doctor")
	} else {
		sub1 = m.styles.badgeWarn.Render(fmt.Sprintf("● Hubs (%d)", len(m.snap.Hubs)))
	}
	left := sub0 + "  " + sub1
	right := docBadge + m.styles.subtle.Render(" · d doctor · v view · :sync · :backup · t inline")
	gap := max(width-lipgloss.Width(left)-lipgloss.Width(right), 2)
	return left + strings.Repeat(" ", gap) + right
}

func (m Model) renderDoctorChecksList(width, maxHeight int, inlineDetail bool) string {
	checks := m.snap.Doctor.Checks
	if len(checks) == 0 {
		return m.styles.muted.Render("  Press d to run live health diagnostics.")
	}
	cur := clampInt(m.cursors[TabSettings], 0, len(checks)-1)
	maxRows := max(maxHeight-1, 3)
	if inlineDetail {
		maxRows = max(maxRows-4, 2)
	}
	start := max(cur-maxRows+1, 0)
	end := min(start+maxRows, len(checks))

	lines := make([]string, 0, end-start)
	for i := start; i < end; i++ {
		c := checks[i]
		row := fmt.Sprintf("%s %-18s %s", m.renderDoctorStatus(c.Status), truncateEllipsis(c.Name, 18), truncateEllipsis(c.Detail, max(width-30, 14)))
		if i == cur {
			lines = append(lines, m.styles.rowSelected.Render("▸ "+row))
		} else {
			lines = append(lines, m.styles.rowNormal.Render("  "+row))
		}
	}
	if !inlineDetail {
		return strings.Join(lines, "\n")
	}
	return strings.Join(lines, "\n") + "\n\n" + m.styles.gutterAccent.Width(width).Render(m.renderDoctorCheckDetail(checks[cur], width))
}

func (m Model) renderDoctorCheckDetail(c DoctorCheckItem, width int) string {
	detailLines := []string{
		m.styles.sectionTitle.Render("Check · " + SanitizeText(c.Name)),
		m.styles.value.Render(truncateEllipsis(c.Detail, max(width*2-8, 60))),
	}
	if len(m.snap.Doctor.NextSteps) > 0 {
		detailLines = append(detailLines, m.styles.keyHint.Render("Next: ")+m.styles.value.Render(truncateEllipsis(m.snap.Doctor.NextSteps[0], max(width-10, 16))))
	}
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

func (m Model) renderHubsList(width, maxHeight int) string {
	if len(m.snap.Hubs) == 0 {
		return m.styles.muted.Render("  No Hubs reported (join via `nektar hub join https://overlay.nektar.run`).")
	}
	cur := clampInt(m.cursors[TabSettings], 0, len(m.snap.Hubs)-1)
	maxRows := max(maxHeight-1, 3)
	start := max(cur-maxRows+1, 0)
	end := min(start+maxRows, len(m.snap.Hubs))

	lines := make([]string, 0, end-start)
	for i := start; i < end; i++ {
		h := m.snap.Hubs[i]
		badge := m.styles.badgeMuted.Render("[discovered]")
		switch {
		case h.Connected:
			badge = m.styles.badgeOK.Render("[CONNECTED] ")
		case !h.Reachable:
			badge = m.styles.badgeBad.Render("[offline]   ")
		}
		row := fmt.Sprintf("%s %-22s rtt=%-4dms  %s",
			badge,
			truncateEllipsis(firstNonEmpty(h.Name, shortHost(h.URL)), 22),
			h.LatencyMs,
			truncateEllipsis(h.URL, max(width-50, 16)),
		)
		if i == cur {
			lines = append(lines, m.styles.rowSelected.Render("▸ "+row))
		} else {
			lines = append(lines, m.styles.rowNormal.Render("  "+row))
		}
	}
	return strings.Join(lines, "\n")
}
