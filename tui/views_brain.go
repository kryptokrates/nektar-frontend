package tui

import (
	"fmt"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
)

func (m Model) renderBrainTab(width, height int) string {
	innerW := max(width-4, 52)
	sideW, mainW, detailW := m.threeColWidths(innerW)

	top := m.renderBrainStatusBar(innerW)
	bodyH := max(height-3, 5)

	searchCount := ""
	if len(m.searchResults) > 0 {
		searchCount = fmt.Sprintf("%d", len(m.searchResults))
	}
	entries := []sidebarEntry{
		{Header: "BRAIN"},
		{Label: "Sessions", Count: fmt.Sprintf("%d", len(m.snap.Sessions))},
		{Label: "Spaces", Count: fmt.Sprintf("%d", len(m.snap.Spaces))},
		{Label: "Search", Count: searchCount},
	}
	sidebar := m.renderSidebarColumn(sideW, bodyH, entries, m.brainSec, m.paneFocus == focusSidebar)

	var main, detail string
	switch m.brainSec {
	case 1:
		main, detail = m.renderBrainSpacesPane(mainW, detailW, bodyH)
	case 2:
		main, detail = m.renderBrainSearchPane(mainW, detailW, bodyH)
	default:
		main, detail = m.renderBrainSessionsPane(mainW, detailW, bodyH)
	}

	return lipgloss.NewStyle().Padding(0, 2).Render(top + "\n\n" + m.renderFinderLayout(innerW, bodyH, sidebar, main, detail))
}

func (m Model) renderBrainStatusBar(width int) string {
	left := m.styles.sectionTitle.Render("Brain")
	if h := m.snap.Hygiene; h.Available {
		left += "  " + m.styles.renderZoneBadge("Public") + m.styles.muted.Render(fmt.Sprintf(" %d  ", h.PublicNotes)) +
			m.styles.renderZoneBadge("Working Memory") + m.styles.muted.Render(fmt.Sprintf(" %d  ", h.WorkingMemoryNotes)) +
			m.styles.renderZoneBadge("Locked Vault") + m.styles.muted.Render(fmt.Sprintf(" %d", h.LockedVaultNotes))
	} else if m.snap.BrainEngine.Online {
		left += m.styles.muted.Render(fmt.Sprintf("  %d spaces · %d sessions", len(m.snap.Spaces), m.snap.BrainEngine.SessionCount))
	} else {
		left += "  " + m.styles.badgeMuted.Render("stopped (press s)")
	}
	right := m.styles.subtle.Render("←→ pane · / search · n note")
	if lipgloss.Width(left)+lipgloss.Width(right)+2 <= width {
		gap := max(width-lipgloss.Width(left)-lipgloss.Width(right), 2)
		return left + strings.Repeat(" ", gap) + right
	}
	return left
}

func (m Model) renderBrainSessionsPane(mainW, detailW, maxHeight int) (main, detail string) {
	lines := []string{m.styles.sectionTitle.Render(fmt.Sprintf("Sessions (%d)", len(m.snap.Sessions)))}
	if len(m.snap.Sessions) == 0 {
		msg := "No captured sessions yet — verified fixes auto-save as your agents work."
		if !m.snap.BrainEngine.Online {
			msg = "Brain (:18422) is stopped — press s to start local engines."
		}
		lines = append(lines, m.styles.muted.Render("  "+msg))
		return strings.Join(lines, "\n"), m.styles.muted.Render("Select a session to inspect goal, modified files, and verification runs.")
	}

	cur := clampInt(m.cursors[TabBrain], 0, len(m.snap.Sessions)-1)
	maxRows := max(maxHeight-2, 3)
	start := max(cur-maxRows+1, 0)
	end := min(start+maxRows, len(m.snap.Sessions))

	for i := start; i < end; i++ {
		ses := m.snap.Sessions[i]
		vTag := m.styles.muted.Render("draft")
		if len(ses.VerificationRuns) > 0 {
			vTag = m.styles.badgeOK.Render("✓    ")
		}
		title := sessionRowSummary(ses)
		row := fmt.Sprintf("%-11s %s %s",
			truncateEllipsis(firstNonEmpty(ses.Client, "agent"), 11),
			vTag,
			truncateEllipsis(title, max(mainW-21, 10)),
		)
		if i == cur && m.paneFocus == focusMain {
			lines = append(lines, m.styles.rowSelected.Render("▸ "+row))
		} else if i == cur {
			lines = append(lines, m.styles.valueStrong.Render("● "+row))
		} else {
			lines = append(lines, m.styles.rowNormal.Render("  "+row))
		}
	}

	return strings.Join(lines, "\n"), m.renderSessionDetailBody(m.snap.Sessions[cur], detailW)
}

func sessionRowSummary(ses SessionItem) string {
	if g := strings.TrimSpace(ses.PromptGoal); g != "" && !isLikelyUUID(g) {
		return g
	}
	if o := strings.TrimSpace(ses.OutcomeSummary); o != "" && !isLikelyUUID(o) {
		return o
	}
	if len(ses.FilesModified) > 0 {
		first := shortFileName(ses.FilesModified[0])
		if len(ses.FilesModified) > 1 {
			return fmt.Sprintf("%s (+%d files · %d tools)", first, len(ses.FilesModified)-1, ses.ToolCount)
		}
		return fmt.Sprintf("%s (%d tools)", first, ses.ToolCount)
	}
	if ses.ToolCount > 0 {
		return fmt.Sprintf("%s · %d tools", firstNonEmpty(ses.Space, "session"), ses.ToolCount)
	}
	return firstNonEmpty(ses.Space, "work session")
}

func shortFileName(p string) string {
	clean := strings.ReplaceAll(strings.TrimSpace(p), "\\", "/")
	if idx := strings.LastIndexByte(clean, '/'); idx >= 0 && idx+1 < len(clean) {
		return clean[idx+1:]
	}
	return clean
}

func (m Model) renderSessionDetailBody(ses SessionItem, width int) string {
	valW := max(width-10, 16)
	lines := []string{
		m.styles.sectionTitle.Render("Session · " + firstNonEmpty(SanitizeText(ses.Space), "default")),
		m.styles.label.Render("Agent   ") + m.styles.value.Render(firstNonEmpty(SanitizeText(ses.Client), "local")),
		m.styles.label.Render("Goal    ") + m.styles.valueStrong.Render(truncateEllipsis(firstNonEmpty(ses.PromptGoal, "(auto-captured)"), valW)),
		m.styles.label.Render("Outcome ") + m.styles.value.Render(truncateEllipsis(firstNonEmpty(ses.OutcomeSummary, "in progress"), valW)),
		m.styles.label.Render("Stats   ") + m.styles.muted.Render(fmt.Sprintf("%d tools · %d files · %d verifications",
			ses.ToolCount, len(ses.FilesModified), len(ses.VerificationRuns))),
	}
	if len(ses.FilesModified) > 0 {
		lines = append(lines, "", m.styles.label.Render(fmt.Sprintf("Modified Files (%d)", len(ses.FilesModified))))
		limit := min(len(ses.FilesModified), 6)
		for i := 0; i < limit; i++ {
			lines = append(lines, "  "+m.styles.muted.Render(truncateEllipsis(ses.FilesModified[i], max(width-4, 18))))
		}
		if len(ses.FilesModified) > limit {
			lines = append(lines, "  "+m.styles.subtle.Render(fmt.Sprintf("+%d more", len(ses.FilesModified)-limit)))
		}
	}
	return strings.Join(lines, "\n")
}

func (m Model) renderBrainSpacesPane(mainW, detailW, maxHeight int) (main, detail string) {
	lines := []string{m.styles.sectionTitle.Render(fmt.Sprintf("Spaces (%d)", len(m.snap.Spaces)))}
	if len(m.snap.Spaces) == 0 {
		msg := "No Spaces yet — press n to save your first note."
		if !m.snap.BrainEngine.Online {
			msg = "Brain (:18422) is stopped — press s to start local engines."
		}
		lines = append(lines, m.styles.muted.Render("  "+msg))
		return strings.Join(lines, "\n"), m.styles.muted.Render("Each project or topic gets its own encrypted Brain Space.")
	}

	cur := clampInt(m.cursors[TabBrain], 0, len(m.snap.Spaces)-1)
	maxRows := max(maxHeight-2, 3)
	start := max(cur-maxRows+1, 0)
	end := min(start+maxRows, len(m.snap.Spaces))

	for i := start; i < end; i++ {
		sp := m.snap.Spaces[i]
		age := "—"
		if sp.UpdatedAt > 0 {
			age = formatAgeShort(time.Since(time.Unix(sp.UpdatedAt, 0)))
		}
		meta := fmt.Sprintf("%3d notes · %s", sp.FragmentCount, age)
		if sp.FragmentCount == 0 {
			if fc := len(m.factsForSpace(sp.Name)); fc > 0 {
				meta = fmt.Sprintf("%3d facts", fc)
			}
		}
		nameW := max(mainW-22, 12)
		row := fmt.Sprintf("%-*s %s",
			nameW,
			truncateEllipsis(sp.Name, nameW),
			meta,
		)
		if i == cur && m.paneFocus == focusMain {
			lines = append(lines, m.styles.rowSelected.Render("▸ "+row))
		} else if i == cur {
			lines = append(lines, m.styles.valueStrong.Render("● "+row))
		} else {
			lines = append(lines, m.styles.rowNormal.Render("  "+row))
		}
	}

	sp := m.snap.Spaces[cur]
	detailLines := []string{
		m.styles.sectionTitle.Render("Space · " + SanitizeText(sp.Name)),
		m.styles.label.Render("Branch  ") + m.styles.value.Render(firstNonEmpty(SanitizeText(sp.Branch), "main")) +
			m.styles.subtle.Render(" · ") + m.styles.badgeOK.Render(firstNonEmpty(SanitizeText(sp.State), "active")),
		m.styles.label.Render("Counts  ") + m.styles.muted.Render(fmt.Sprintf("%d files · %d notes · %d commits · %d anchored", sp.FileCount, sp.FragmentCount, sp.CommitCount, sp.SettledAnchors)),
	}
	if msg := strings.TrimSpace(sp.LatestMessage); msg != "" {
		detailLines = append(detailLines, m.styles.label.Render("Latest  ")+m.styles.value.Render(truncateEllipsis(msg, max(detailW-10, 16))))
	}
	if rc := m.ruleCountForSpace(sp.Name); rc > 0 {
		detailLines = append(detailLines, m.styles.label.Render("Rules   ")+m.styles.badgeInfo.Render(fmt.Sprintf("%d business rule(s)", rc))+m.styles.subtle.Render(" (3 → Rules)"))
	}

	detailLines = append(detailLines, m.renderSpaceZoneBreakdown(sp, detailW)...)

	if facts := m.factsForSpace(sp.Name); len(facts) > 0 {
		detailLines = append(detailLines, "", m.styles.sectionTitle.Render(fmt.Sprintf("Structured Facts (%d)", len(facts))))
		limit := min(len(facts), 6)
		for i := 0; i < limit; i++ {
			f := facts[i]
			detailLines = append(detailLines,
				m.styles.badgeInfo.Render("◆ ")+m.styles.valueStrong.Render(truncateEllipsis(f.PlainText, max(detailW*2, 48))),
				"  "+m.styles.renderZoneBadge(f.Zone)+m.styles.subtle.Render(" · "+SanitizeText(f.Domain)),
			)
		}
		if len(facts) > limit {
			detailLines = append(detailLines, m.styles.subtle.Render(fmt.Sprintf("  +%d more facts", len(facts)-limit)))
		}
	}
	return strings.Join(lines, "\n"), strings.Join(detailLines, "\n")
}

func (m Model) renderSpaceZoneBreakdown(sp SpaceItem, width int) []string {
	if sp.FragmentCount == 0 {
		return nil
	}
	notes, loaded := m.spaceNotesCache[sp.Name]
	if !loaded {
		if m.spaceNotesLoading == sp.Name {
			return []string{"", m.styles.subtle.Render("Loading Public · Working Memory · Locked Vault…")}
		}
		return nil
	}

	var pubNotes, workNotes, vaultNotes []RecallNote
	for _, n := range notes {
		switch AccessZoneName(n.Level, n.Class, n.Public) {
		case "Public":
			pubNotes = append(pubNotes, n)
		case "Locked Vault":
			vaultNotes = append(vaultNotes, n)
		default:
			workNotes = append(workNotes, n)
		}
	}

	hdr := m.styles.sectionTitle.Render("Access Zones")
	if sp.FragmentCount > len(notes) && len(notes) > 0 {
		hdr += m.styles.subtle.Render(fmt.Sprintf(" (latest %d)", len(notes)))
	}
	countsLine := fmt.Sprintf("%s %d  ·  %s %d  ·  %s %d",
		m.styles.renderZoneBadge("Public"), len(pubNotes),
		m.styles.renderZoneBadge("Working Memory"), len(workNotes),
		m.styles.renderZoneBadge("Locked Vault"), len(vaultNotes),
	)
	out := []string{"", hdr, countsLine}

	itemW := max(width-4, 18)
	if len(pubNotes) > 0 {
		out = append(out, "", m.styles.renderZoneBadge("Public")+m.styles.subtle.Render(fmt.Sprintf(" (%d)", len(pubNotes))))
		out = append(out, m.formatZoneItemLines(pubNotes, itemW, false, 3)...)
	}
	if len(workNotes) > 0 {
		out = append(out, "", m.styles.renderZoneBadge("Working Memory")+m.styles.subtle.Render(fmt.Sprintf(" (%d)", len(workNotes))))
		out = append(out, m.formatZoneItemLines(workNotes, itemW, false, 3)...)
	}
	if len(vaultNotes) > 0 {
		out = append(out, "", m.styles.renderZoneBadge("Locked Vault")+m.styles.subtle.Render(fmt.Sprintf(" (%d · sealed)", len(vaultNotes))))
		out = append(out, m.formatZoneItemLines(vaultNotes, itemW, true, 3)...)
	}
	return out
}

func (m Model) formatZoneItemLines(notes []RecallNote, maxW int, locked bool, limit int) []string {
	type entry struct {
		label string
		count int
	}
	var grouped []entry
	idxByKey := make(map[string]int)

	for _, n := range notes {
		var label, key string
		if locked {
			// Never expose plaintext Locked Vault secret values in the glanceable Spaces detail view.
			key = firstNonEmpty(SanitizeText(n.Path), fmt.Sprintf("vault-note-#%d", n.Seq))
			label = key + " (sealed)"
		} else {
			path := SanitizeText(n.Path)
			preview := cleanNotePreview(n.Text)
			switch {
			case path != "" && preview != "":
				key = path
				label = shortFileName(path) + " — " + preview
			case path != "":
				key = path
				label = path
			default:
				key = fmt.Sprintf("note-#%d", n.Seq)
				label = preview
			}
		}
		if idx, exists := idxByKey[key]; exists {
			grouped[idx].count++
			continue
		}
		idxByKey[key] = len(grouped)
		grouped = append(grouped, entry{label: label, count: 1})
	}

	var lines []string
	shown := min(len(grouped), limit)
	for i := 0; i < shown; i++ {
		e := grouped[i]
		text := e.label
		if e.count > 1 {
			text = fmt.Sprintf("%s (×%d)", text, e.count)
		}
		bullet := m.styles.muted.Render("• ")
		valStyle := m.styles.value
		if locked {
			bullet = m.styles.badgeVault.Render("■ ")
			valStyle = m.styles.muted
		}
		lines = append(lines, "  "+bullet+valStyle.Render(truncateEllipsis(text, maxW)))
	}
	if len(grouped) > shown {
		lines = append(lines, "  "+m.styles.subtle.Render(fmt.Sprintf("+%d more", len(grouped)-shown)))
	}
	return lines
}

func cleanNotePreview(raw string) string {
	s := SanitizeText(raw)
	if strings.HasPrefix(s, "[⚠ CODE-DRIFTED:") {
		if end := strings.IndexByte(s, ']'); end > 0 && end+1 < len(s) {
			s = strings.TrimSpace(s[end+1:])
		}
	}
	s = strings.TrimLeft(s, "#* -")
	return strings.TrimSpace(s)
}

func (m Model) factsForSpace(spaceName string) []FactItem {
	if len(m.snap.SpaceFacts) == 0 {
		return nil
	}
	if direct, ok := m.snap.SpaceFacts[spaceName]; ok && len(direct) > 0 {
		return direct
	}
	want := normalizeSpaceKey(spaceName)
	for k, v := range m.snap.SpaceFacts {
		if normalizeSpaceKey(k) == want && len(v) > 0 {
			return v
		}
	}
	return nil
}

func (m Model) ruleCountForSpace(spaceName string) int {
	want := normalizeSpaceKey(spaceName)
	for _, b := range m.snap.SpaceRuleBooks {
		if normalizeSpaceKey(b.Space) == want {
			return len(b.Rules)
		}
	}
	return 0
}

func (m Model) renderBrainSearchPane(mainW, detailW, maxHeight int) (main, detail string) {
	title := "Search Brain"
	if m.searchQuery != "" {
		title = fmt.Sprintf("Matches for %q (%d)", m.searchQuery, len(m.searchResults))
	}
	lines := []string{m.styles.sectionTitle.Render(title)}
	if m.searchErr != "" {
		lines = append(lines, "", m.styles.gutterAccent.Width(mainW).Render(m.styles.badgeWarn.Render("● "+m.searchErr)))
		return strings.Join(lines, "\n"), m.styles.muted.Render("Press s to start Brain, or / to try another query.")
	}
	if len(m.searchResults) == 0 {
		lines = append(lines, "", m.styles.muted.Render("  Press / to search across all encrypted Brain Spaces (~10 ms)."))
		return strings.Join(lines, "\n"), m.styles.muted.Render("Tip: Paste any nektarr1… token into / to verify it offline.")
	}

	cur := clampInt(m.cursors[TabBrain], 0, len(m.searchResults)-1)
	maxRows := max(maxHeight-2, 3)
	start := max(cur-maxRows+1, 0)
	end := min(start+maxRows, len(m.searchResults))

	for i := start; i < end; i++ {
		note := m.searchResults[i]
		zone := AccessZoneName(note.Level, note.Class, note.Public)
		row := fmt.Sprintf("%-10s %s %s",
			truncateEllipsis(note.Space, 10),
			m.styles.renderZoneBadge(zone),
			truncateEllipsis(note.Text, max(mainW-30, 10)),
		)
		if i == cur && m.paneFocus == focusMain {
			lines = append(lines, m.styles.rowSelected.Render("▸ "+row))
		} else if i == cur {
			lines = append(lines, m.styles.valueStrong.Render("● "+row))
		} else {
			lines = append(lines, m.styles.rowNormal.Render("  "+row))
		}
	}

	note := m.searchResults[cur]
	zone := AccessZoneName(note.Level, note.Class, note.Public)
	detail = strings.Join([]string{
		m.styles.sectionTitle.Render(fmt.Sprintf("Note #%d · %s", note.Seq, SanitizeText(note.Space))) + "  " + m.styles.renderZoneBadge(zone),
		m.styles.label.Render("Path ") + m.styles.muted.Render(firstNonEmpty(SanitizeText(note.Path), "(note)")),
		"",
		m.styles.value.Render(truncateEllipsis(note.Text, max(detailW*5, 100))),
	}, "\n")
	return strings.Join(lines, "\n"), detail
}
