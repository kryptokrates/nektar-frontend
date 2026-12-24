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
	default:
		body = m.renderNowTab(w, contentHeight)
	}

	if m.overlay != overlayNone {
		body = lipgloss.Place(w, contentHeight, lipgloss.Center, lipgloss.Center, m.renderActiveOverlay(w))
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

	sp := SanitizeText(m.currentSpace())
	spaceTag := m.styles.badgeInfo.Render(sp)
	if m.isCwdSpace(sp) {
		spaceTag += m.styles.subtle.Render(" (this repo)")
	}
	tabs := m.renderTabStrip()

	// Zero permanent 'MAIN' BSV badge — only surface non-default posture ([OFFLINE] or [TESTNET]).
	var envBadges []string
	if m.snap.RulesEngine.OfflineMode {
		envBadges = append(envBadges, m.styles.badgeWarn.Render("[OFFLINE]"))
	}
	netUp := strings.ToUpper(strings.TrimSpace(firstNonEmpty(m.snap.Network, m.cfg.Network)))
	if netUp == "TESTNET" || netUp == "REGTEST" {
		envBadges = append(envBadges, m.styles.badgeWarn.Render("["+netUp+"]"))
	}
	envPart := ""
	if len(envBadges) > 0 {
		envPart = "  " + strings.Join(envBadges, " ")
	}

	left := fmt.Sprintf(" %s %s  %s   %s%s", ember, brand, spaceTag, tabs, envPart)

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

	return fmt.Sprintf(" %s %s  %s%s\n %s", ember, brand, spaceTag, envPart, tabs)
}

func (m Model) renderTabStrip() string {
	items := make([]string, 0, len(dashboardTabs))
	for _, tab := range dashboardTabs {
		lbl := tab.Key + " " + tab.Label
		if tab.ID == TabRules && len(m.snap.Escalations) > 0 {
			lbl += fmt.Sprintf("!%d", len(m.snap.Escalations))
		}
		if tab.ID == TabBrain && m.snap.Hygiene.DriftedNotes > 0 {
			lbl += fmt.Sprintf("·%d", m.snap.Hygiene.DriftedNotes)
		}
		if tab.ID == m.activeTab {
			items = append(items, m.styles.tabActive.Render(lbl))
		} else {
			items = append(items, m.styles.tabInactive.Render(lbl))
		}
	}
	return strings.Join(items, "   ")
}

// renderNowTab renders View 1 (Now):
// Left 58% = Unified Live Stream (pinned Needs You + cross-agent & overnight feed)
// Right 42% = Calm Glance Rail (Agents Q1 · Vault & Secret Doors Q4 · Shield & Tax Q5/Q6 · 1-Key Actions Q7).
func (m Model) renderNowTab(width, height int) string {
	innerW := max(width-4, 52)
	leftW, rightW := m.splitWidthsPct(innerW, 58)

	var master string
	switch {
	case m.autoBooting:
		master = m.styles.gutterAccent.Width(leftW).Render(strings.Join([]string{
			m.styles.badgeWarn.Render("● Starting Memory & Rules in background…"),
			m.styles.muted.Render("Live cross-agent memory and protection pulse will appear in a moment."),
		}, "\n"))
	case !m.snap.RulesEngine.Online && !m.snap.BrainEngine.Online:
		master = m.styles.gutterAccent.Width(leftW).Render(strings.Join([]string{
			m.styles.badgeWarn.Render("● Local engines stopped"),
			m.styles.value.Render("Press ") + m.styles.keyHint.Render("s") + m.styles.value.Render(" to start Memory & Rules, or run ") + m.styles.keyHint.Render("nektar setup") + m.styles.value.Render(" to wire your AI agents."),
			m.styles.muted.Render("100% local · $0 forever · try the 60s demo anytime with `nektar demo -open`."),
		}, "\n"))
	default:
		master = m.renderNowStreamColumn(leftW, height)
	}

	right := m.renderNowGlanceRail(rightW)
	return lipgloss.NewStyle().Padding(0, 2).Render(m.renderTwoPane(innerW, height, 58, master, right))
}

func (m Model) renderNowStreamColumn(width, maxHeight int) string {
	rows := m.nowRows()
	if len(rows) == 0 {
		return strings.Join([]string{
			m.styles.sectionTitle.Render("LIVE STREAM"),
			"",
			m.styles.badgeOK.Render("  ✓ Calm & clean — nothing blocked, nothing drifted."),
			m.styles.muted.Render("  As Claude Code, Cursor, Codex, Gemini, and Hermes work, their"),
			m.styles.muted.Render("  shared recalls, saved fixes, and blocked prompts stream here live."),
			"",
			"  " + m.styles.keyHint.Render("n") + m.styles.muted.Render(" save a note  ·  ") +
				m.styles.keyHint.Render("c") + m.styles.muted.Render(" copy handoff  ·  ") +
				m.styles.keyHint.Render("t") + m.styles.muted.Render(" dry-run a rule"),
		}, "\n")
	}

	cur := clampInt(m.cursors[TabNow], 0, len(rows)-1)
	needsCount := 0
	for _, r := range rows {
		if r.NeedsYou {
			needsCount++
		}
	}

	type visualLine struct {
		text   string
		rowIdx int
	}
	var vis []visualLine
	selVis := 0
	inStream := false

	if needsCount > 0 {
		vis = append(vis, visualLine{text: m.styles.badgeWarn.Render(fmt.Sprintf("NEEDS YOU (%d)", needsCount)), rowIdx: -1})
	}

	for i, r := range rows {
		if !r.NeedsYou && !inStream {
			if len(vis) > 0 {
				vis = append(vis, visualLine{text: "", rowIdx: -1})
			}
			vis = append(vis, visualLine{text: m.styles.sectionTitle.Render("LIVE STREAM"), rowIdx: -1})
			inStream = true
		}

		badge := m.renderStreamBadge(r.Badge, r.Tone)
		ageStr := ""
		if r.Timestamp > 1000 {
			ageStr = formatAgeShort(time.Since(time.UnixMilli(r.Timestamp)))
		}
		titleBudget := max(width-lipgloss.Width(badge)-len(ageStr)-7, 14)
		title := truncateEllipsis(r.Title, titleBudget)
		pad := ""
		if ageStr != "" {
			pad = strings.Repeat(" ", max(width-lipgloss.Width(badge)-lipgloss.Width(title)-len(ageStr)-5, 1))
		}
		line := badge + " " + title + pad + m.styles.subtle.Render(ageStr)

		if i == cur {
			selVis = len(vis)
			vis = append(vis, visualLine{text: m.styles.rowSelected.Render("▸ " + line), rowIdx: i})
			if r.Detail != "" {
				vis = append(vis, visualLine{
					text:   "    " + m.styles.muted.Render(truncateEllipsis(r.Detail, max(width-6, 18))),
					rowIdx: i,
				})
			}
		} else {
			vis = append(vis, visualLine{text: m.styles.rowNormal.Render("  " + line), rowIdx: i})
		}
	}

	budget := max(maxHeight-1, 6)
	start := max(selVis-budget+3, 0)
	end := min(start+budget, len(vis))
	out := make([]string, 0, end-start)
	for i := start; i < end; i++ {
		out = append(out, vis[i].text)
	}
	return strings.Join(out, "\n")
}

func (m Model) renderStreamBadge(label, tone string) string {
	txt := "[" + label + "]"
	switch tone {
	case "bad":
		return m.styles.badgeBad.Render(txt)
	case "warn":
		return m.styles.badgeWarn.Render(txt)
	case "ok":
		return m.styles.badgeOK.Render(txt)
	case "vault":
		return m.styles.badgeVault.Render(txt)
	default:
		return m.styles.badgeInfo.Render(txt)
	}
}

func (m Model) renderNowGlanceRail(width int) string {
	var lines []string

	// Q1 — Live Agent Pulse (hook freshness + armed status right on Now).
	lines = append(lines, m.styles.sectionTitle.Render("AGENTS"))
	lines = append(lines, m.renderAgentPulseLines(width)...)

	// Q4 — Locked Vault + Secret Doors (forgotten inline keys caught).
	lines = append(lines, "", m.styles.sectionTitle.Render("SECRETS & VAULT"))
	switch {
	case !m.snap.BrainEngine.Online:
		lines = append(lines,
			m.styles.label.Render("Locked Vault ")+m.styles.muted.Render("unknown — Memory stopped (press s)"),
			m.styles.label.Render("Secret Doors ")+m.styles.muted.Render("unknown — Memory stopped (press s)"),
		)
	default:
		vaultCnt := m.snap.Hygiene.LockedVaultNotes
		lines = append(lines, m.styles.label.Render("Locked Vault ")+
			m.styles.badgeVault.Render(fmt.Sprintf("■ %d [!LOCK] block(s)", vaultCnt))+
			m.styles.subtle.Render(" (hidden)"))
		if len(m.snap.Doors) > 0 {
			names := make([]string, 0, min(len(m.snap.Doors), 3))
			for i := 0; i < min(len(m.snap.Doors), 3); i++ {
				names = append(names, "{{"+SanitizeText(m.snap.Doors[i].Name)+"}}")
			}
			more := ""
			if len(m.snap.Doors) > 3 {
				more = fmt.Sprintf(" +%d", len(m.snap.Doors)-3)
			}
			lines = append(lines, m.styles.label.Render("Secret Doors ")+
				m.styles.valueStrong.Render(truncateEllipsis(strings.Join(names, ", ")+more, max(width-14, 14))))
		} else {
			lines = append(lines, m.styles.label.Render("Secret Doors ")+
				m.styles.muted.Render("0 handles in active Space"))
		}
	}

	// Q5 & Q6 — Shield Summary & Design Footprint Budget.
	var allowedTotal, blockedTotal int64
	for _, tr := range m.snap.Triggers {
		allowedTotal += tr.Allowed
		blockedTotal += tr.Blocked
	}
	cutoffSec := time.Now().Add(-24 * time.Hour).Unix()
	cutoff := cutoffSec * 1000
	var blocks24h int64
	if len(m.snap.GateDecisions) > 0 {
		for _, gd := range m.snap.GateDecisions {
			if !strings.EqualFold(gd.Decision, "ALLOWED") && gd.AtUnix >= cutoffSec {
				blocks24h++
			}
		}
	}
	for _, r := range m.snap.Receipts {
		v := strings.ToUpper(r.Verdict)
		if (v == "DENIED" || v == "BLOCKED") && r.TimestampMS >= cutoff {
			blocks24h++
		}
	}
	blockedTotal = max(blockedTotal, blocks24h)
	blockedNote := fmt.Sprintf(" · %d blocked · %d× reused", blockedTotal, m.snap.Impact.TotalReuses)
	if blocks24h > 0 {
		blockedNote = fmt.Sprintf(" · %d blocked (%d in 24h) · %d× reused", blockedTotal, blocks24h, m.snap.Impact.TotalReuses)
	}

	mode := m.activeMode()
	lines = append(lines,
		"",
		m.styles.sectionTitle.Render("SHIELD & FOOTPRINT"),
		m.styles.label.Render("Posture      ")+m.styles.valueStrong.Render(string(mode))+m.styles.subtle.Render(" (Shift+Tab)"),
		m.styles.label.Render("Triggers     ")+
			m.styles.badgeOK.Render(fmt.Sprintf("%d allowed", allowedTotal))+
			m.styles.muted.Render(blockedNote),
		m.styles.label.Render("AI Budget    ")+m.styles.muted.Render("<140 ms hooks · 9 MCP tools · ≤1.8 KB"),
	)

	// Q7 & A2 — 1-Key Handoff, Proof Preview & Plain-Markdown Exit.
	lines = append(lines,
		"",
		m.styles.sectionTitle.Render("QUICK ACTIONS"),
		"  "+m.styles.keyHint.Render("c")+" "+m.styles.value.Render("Copy secret-safe handoff ("+truncateEllipsis(SanitizeText(m.currentSpace()), 16)+")"),
		"  "+m.styles.keyHint.Render("p")+" "+m.styles.value.Render("Preview Shared vs. Private & share Proof"),
		"  "+m.styles.keyHint.Render("n")+" "+m.styles.muted.Render("Save note · ")+
			m.styles.keyHint.Render("d")+" "+m.styles.muted.Render("Doctor & Sync · ")+
			m.styles.keyHint.Render(":export")+" "+m.styles.muted.Render(".md exit"),
	)
	return strings.Join(lines, "\n")
}

func (m Model) renderAgentPulseLines(width int) []string {
	if len(m.snap.Agents) == 0 && len(m.snap.ArmedRules) == 0 {
		return []string{m.styles.muted.Render("  ○ None connected yet — press Enter on CONNECT")}
	}
	now := time.Now()
	var active []AgentItem
	for _, a := range m.snap.Agents {
		if a.Docked || a.RulesArmed {
			active = append(active, a)
		}
	}
	// Prioritize agents with live hook activity or restart warnings ahead of passive MCP-only entries.
	var out []string
	priorityRank := func(a AgentItem) int {
		switch {
		case a.NeedsRestart():
			return 0
		case a.LastSeenAt > 0:
			return 1
		case a.RulesArmed:
			return 2
		default:
			return 3
		}
	}
	for rank := 0; rank <= 3 && len(out) < 8; rank++ {
		for _, a := range active {
			if priorityRank(a) != rank || len(out) >= 8 {
				continue
			}
			lbl := truncateEllipsis(firstNonEmpty(SanitizeText(a.Label), SanitizeText(a.ID)), 14)
			var status string
			switch {
			case a.NeedsRestart():
				if a.RulesArmed {
					status = m.styles.subtle.Render("◐") + " " + m.styles.muted.Render("armed · idle")
				} else {
					status = m.styles.subtle.Render("◐") + " " + m.styles.muted.Render("ready · idle")
				}
			case a.LastSeenAt > 0:
				age := formatAgeShort(now.Sub(time.UnixMilli(a.LastSeenAt)))
				status = m.styles.badgeOK.Render("●") + " " + m.styles.muted.Render("hook "+age+" ago")
				if a.RulesArmed {
					status += m.styles.subtle.Render(" · ARMED")
				}
			default:
				status = m.styles.badgeOK.Render("●") + " " + m.styles.muted.Render("connected")
			}
			out = append(out, fmt.Sprintf("  %-14s %s", lbl, truncateEllipsis(status, max(width-17, 16))))
		}
	}
	if len(out) == 0 {
		return []string{"  " + m.styles.badgeOK.Render("● ") + m.styles.valueStrong.Render(truncateEllipsis(strings.Join(m.snap.ArmedRules, ", "), max(width-6, 16)))}
	}
	return out
}

func (m Model) renderActiveOverlay(width int) string {
	boxW := clampInt(width-10, 48, 86)
	switch m.overlay {
	case overlaySpacePicker:
		return m.renderSpacePickerOverlay(boxW)
	case overlayProofPreview:
		return m.renderProofPreviewOverlay(boxW)
	case overlayDoctor:
		return m.renderDoctorOverlay(boxW)
	case overlayVerify:
		return m.renderVerifyOverlay(boxW)
	default:
		return m.renderHelpOverlay()
	}
}

func (m Model) renderSpacePickerOverlay(boxW int) string {
	spaces := m.pickerSpaces()
	hiddenProof := len(m.snap.Spaces) - len(spaces)
	title := m.styles.brandTitle.Render("Switch Active Space") + m.styles.subtle.Render("  (isolates search, notes & handoffs)")
	if len(spaces) > 0 {
		title += m.styles.subtle.Render(fmt.Sprintf("  %d/%d", clampInt(m.pickerCursor, 0, len(spaces)-1)+1, len(spaces)))
	}
	lines := []string{title, ""}

	const winSize = 12
	cur := clampInt(m.pickerCursor, 0, max(len(spaces)-1, 0))
	start := clampInt(cur-winSize/2, 0, max(len(spaces)-winSize, 0))
	end := min(start+winSize, len(spaces))
	nameW := clampInt(boxW-20, 20, 44)

	if start > 0 {
		lines = append(lines, m.styles.subtle.Render(fmt.Sprintf("  ↑ %d above", start)))
	}
	for i := start; i < end; i++ {
		sp := spaces[i]
		tag := ""
		if m.isCwdSpace(sp.Name) {
			tag = " (this repo)"
		}
		label := truncateEllipsis(SanitizeText(sp.Name)+tag, nameW)
		count := plural(max(sp.NoteCount, sp.FileCount), "item")
		pad := strings.Repeat(" ", max(nameW-lipgloss.Width(label)+2, 2))
		row := label + pad + m.styles.subtle.Render(count)
		if i == cur {
			lines = append(lines, m.styles.rowSelected.Render("▸ "+row))
		} else {
			lines = append(lines, m.styles.rowNormal.Render("  "+row))
		}
	}
	if end < len(spaces) {
		lines = append(lines, m.styles.subtle.Render(fmt.Sprintf("  ↓ %d below", len(spaces)-end)))
	}

	hint := "↑↓ / PgUp·PgDn scroll · Enter switch · Esc cancel"
	switch {
	case m.pickerShowAll:
		hint += " · a hide proof Spaces"
	case hiddenProof > 0:
		hint += fmt.Sprintf(" · a show %d proof Spaces", hiddenProof)
	}
	lines = append(lines, "", m.styles.subtle.Render(hint))
	return m.styles.helpPanel.Width(boxW).Render(strings.Join(lines, "\n"))
}

func (m Model) renderProofPreviewOverlay(boxW int) string {
	sp := SanitizeText(m.currentSpace())
	lines := []string{
		m.styles.brandTitle.Render("Proof Preview — Shared vs. Private (" + sp + ")"),
		"",
	}
	switch {
	case m.proofPreviewLoading:
		lines = append(lines, m.styles.subtle.Render("Building secret-scrubbed preview…"))
	case m.proofPreviewErr != "":
		lines = append(lines,
			m.styles.badgeWarn.Render("● "+m.proofPreviewErr),
			m.styles.muted.Render("Press Enter to export latest Proof Card directly, or Esc to close."),
		)
	case m.proofPreview != nil:
		p := m.proofPreview
		lines = append(lines,
			m.styles.valueStrong.Render(truncateEllipsis(firstNonEmpty(SanitizeText(p.Title), "Verified Agent Work"), boxW-6)),
			"",
			m.styles.badgeOK.Render(fmt.Sprintf("✓ WILL SHARE (%d item(s))", len(p.Shared))),
		)
		for i := 0; i < min(len(p.Shared), 4); i++ {
			it := p.Shared[i]
			lines = append(lines, "  + "+m.styles.value.Render(truncateEllipsis(SanitizeText(firstNonEmpty(it.Label, it.Detail)), boxW-8)))
		}
		if len(p.Shared) == 0 {
			lines = append(lines, "  "+m.styles.muted.Render("Verified steps & file hashes only (zero raw private notes)."))
		}
		lines = append(lines,
			"",
			m.styles.badgeVault.Render(fmt.Sprintf("■ KEPT PRIVATE ON YOUR MACHINE (%d private · %d [!LOCK] · %d secrets scrubbed)",
				p.PrivateNotesKept, p.LockedBlocksKept, p.SecretsScrubbed)),
		)
		for i := 0; i < min(len(p.KeptPrivate), 3); i++ {
			it := p.KeptPrivate[i]
			lines = append(lines, "  ■ "+m.styles.muted.Render(truncateEllipsis(SanitizeText(firstNonEmpty(it.Label, it.Detail)), boxW-8)))
		}
	}
	lines = append(lines,
		"",
		m.styles.keyHint.Render("[Enter]")+" "+m.styles.valueStrong.Render("Open .proof.html")+"   "+
			m.styles.keyHint.Render("[y]")+" "+m.styles.value.Render("Copy PR Markdown")+"   "+
			m.styles.keyHint.Render("[Esc]")+" "+m.styles.muted.Render("Cancel"),
	)
	return m.styles.helpPanel.Width(boxW).Render(strings.Join(lines, "\n"))
}

func (m Model) renderDoctorOverlay(boxW int) string {
	verdict := strings.ToUpper(firstNonEmpty(m.snap.Doctor.Verdict, "GREEN"))
	vBadge := m.styles.badgeOK.Render("● PASS")
	switch verdict {
	case "AMBER", "WARN":
		vBadge = m.styles.badgeWarn.Render("● WARN")
	case "RED", "FAIL":
		vBadge = m.styles.badgeBad.Render("● FAIL")
	}
	lines := []string{
		m.styles.brandTitle.Render("Doctor & Device Sync") + "  " + vBadge,
		"",
	}
	for i, c := range m.snap.Doctor.Checks {
		if i >= 8 {
			break
		}
		tag := m.styles.badgeOK.Render("[PASS]")
		if strings.EqualFold(c.Status, "amber") {
			tag = m.styles.badgeWarn.Render("[WARN]")
		} else if strings.EqualFold(c.Status, "red") {
			tag = m.styles.badgeBad.Render("[FAIL]")
		}
		lines = append(lines, fmt.Sprintf("%s %-16s %s", tag, truncateEllipsis(SanitizeText(c.Name), 16),
			m.styles.value.Render(truncateEllipsis(SanitizeText(c.Detail), max(boxW-28, 16)))))
	}
	syncDesc := "single device (run `nektar sync pair` to link a second machine)"
	if m.snap.Sync.Paired {
		syncDesc = fmt.Sprintf("paired (%d devices · last sync %s)", m.snap.Sync.Devices, firstNonEmpty(m.snap.Sync.LastSync, "just now"))
	}
	bkDesc := "not configured"
	if m.snap.Backup.Configured {
		bkDesc = fmt.Sprintf("%d backup(s) · last %s", m.snap.Backup.Count, firstNonEmpty(m.snap.Backup.LastAt, "recent"))
	}
	lines = append(lines,
		"",
		m.styles.label.Render("Device Sync : ")+m.styles.value.Render(syncDesc),
		m.styles.label.Render("Backups     : ")+m.styles.value.Render(bkDesc),
		"",
		m.styles.keyHint.Render("[s]")+" "+m.styles.value.Render("Sync now")+"   "+
			m.styles.keyHint.Render("[b]")+" "+m.styles.value.Render("Backup now")+"   "+
			m.styles.keyHint.Render("[r]")+" "+m.styles.value.Render("Re-check")+"   "+
			m.styles.keyHint.Render("[Esc]")+" "+m.styles.muted.Render("Close"),
	)
	return m.styles.helpPanel.Width(boxW).Render(strings.Join(lines, "\n"))
}

func (m Model) renderVerifyOverlay(boxW int) string {
	lines := []string{
		m.styles.brandTitle.Render("Offline Receipt Verification"),
		m.styles.subtle.Render(truncateEllipsis(SanitizeText(m.verifyToken), boxW-6)),
		"",
	}
	switch {
	case m.verifyLoading:
		lines = append(lines, m.styles.subtle.Render("Verifying signature & Merkle proof offline…"))
	case m.verifyErr != "":
		lines = append(lines, m.styles.badgeBad.Render("✕ "+m.verifyErr))
	default:
		lines = append(lines, m.styles.badgeOK.Render("✓ "+m.verifyResult))
	}
	lines = append(lines, "", m.styles.subtle.Render("Press Esc or Enter to close"))
	return m.styles.helpPanel.Width(boxW).Render(strings.Join(lines, "\n"))
}

func (m Model) renderHelpOverlay() string {
	lines := []string{
		m.styles.brandTitle.Render("nektar — 3-View Cockpit Shortcuts"),
		"",
		m.styles.keyHint.Render("  1 · 2 · 3 / Tab   ") + m.styles.value.Render("Switch flat views (1 Now · 2 Memory · 3 Rules — zero sidebars)"),
		m.styles.keyHint.Render("  ↑ ↓ / j k         ") + m.styles.value.Render("Select item in stream, Memory notes, or Rules"),
		m.styles.keyHint.Render("  J K / PgUp PgDn   ") + m.styles.value.Render("Scroll full untruncated Markdown note in 2 Memory"),
		m.styles.keyHint.Render("  S                 ") + m.styles.value.Render("Switch active project Space (auto-pinned to this repo)"),
		m.styles.keyHint.Render("  /                 ") + m.styles.value.Render("Search active Space (Tab toggles All Spaces) or verify nektarr1…"),
		m.styles.keyHint.Render("  n                 ") + m.styles.value.Render("Save a private note into active Space (@space to target another)"),
		m.styles.keyHint.Render("  u / Backspace     ") + m.styles.value.Render("Undo recent save (5m) · Forget any bad/drifted note anytime"),
		m.styles.keyHint.Render("  c / p             ") + m.styles.value.Render("Copy secret-safe Handoff · Preview Shared vs. Private Proof Card"),
		m.styles.keyHint.Render("  t / m             ") + m.styles.value.Render("Live Rule Tester · Toggle plain-English vs. raw Mangle"),
		m.styles.keyHint.Render("  Shift+Tab         ") + m.styles.value.Render("Toggle Guardrail <-> Strict (:freeze & :offline in ':' palette)"),
		m.styles.keyHint.Render("  d / :export       ") + m.styles.value.Render("Doctor & Sync overlay · Export Space to plain .md files"),
		m.styles.keyHint.Render("  a / x / i / q     ") + m.styles.value.Render("Allow / Deny approval · Toggle Fullscreen/Inline · Quit"),
		"",
		m.styles.subtle.Render("  Press Esc, ?, or Enter to close"),
	}
	return m.styles.helpPanel.Render(strings.Join(lines, "\n"))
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
