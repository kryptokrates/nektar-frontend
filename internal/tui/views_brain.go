package tui

import (
	"fmt"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
)

func (m Model) renderBrainTab(width, height int) string {
	innerW := max(width-4, 52)
	top := m.renderBrainHeader(innerW)

	listHeight := max(height-3, 5)
	var body string
	switch m.brainSubView {
	case 1:
		body = m.renderBrainSpacesList(innerW, listHeight)
	case 2:
		body = m.renderBrainSearchResults(innerW, listHeight)
	default:
		body = m.renderBrainSessionsList(innerW, listHeight)
	}
	return lipgloss.NewStyle().Padding(0, 2).Render(top + "\n\n" + body)
}

func (m Model) renderBrainHeader(width int) string {
	labels := []string{"Sessions", "Spaces"}
	if m.searchQuery != "" || len(m.searchResults) > 0 || m.searchLoading {
		labels = append(labels, fmt.Sprintf("Search (%d)", len(m.searchResults)))
	}
	pills := make([]string, 0, len(labels))
	for i, lbl := range labels {
		if i == m.brainSubView {
			pills = append(pills, m.styles.badgeWarn.Render("● "+lbl))
		} else {
			pills = append(pills, m.styles.muted.Render("○ "+lbl))
		}
	}
	left := strings.Join(pills, "  ")
	right := m.styles.subtle.Render("v view · / search · n remember")
	if h := m.snap.Hygiene; h.Available {
		right = m.styles.muted.Render(fmt.Sprintf("Public %d · Working Memory %d · Locked Vault %d",
			h.PublicNotes, h.WorkingMemoryNotes, h.LockedVaultNotes))
	}
	gap := max(width-lipgloss.Width(left)-lipgloss.Width(right), 2)
	return left + strings.Repeat(" ", gap) + right
}

func (m Model) renderBrainSessionsList(width, maxHeight int) string {
	lines := []string{m.styles.sectionTitle.Render(fmt.Sprintf("Sessions (%d)", len(m.snap.Sessions)))}
	if len(m.snap.Sessions) == 0 {
		msg := "No captured sessions yet — verified fixes auto-save as your agents work."
		if !m.snap.BrainEngine.Online {
			msg = "Brain (:18422) is stopped — press s to start local engines."
		}
		lines = append(lines, m.styles.muted.Render("  "+msg))
		return strings.Join(lines, "\n")
	}

	cur := clampInt(m.cursors[TabBrain], 0, len(m.snap.Sessions)-1)
	maxRows := max(maxHeight-2, 3)
	if m.expanded {
		maxRows = max(maxRows-6, 2)
	}
	start := max(cur-maxRows+1, 0)
	end := min(start+maxRows, len(m.snap.Sessions))

	for i := start; i < end; i++ {
		ses := m.snap.Sessions[i]
		vTag := m.styles.muted.Render("draft   ")
		if len(ses.VerificationRuns) > 0 {
			vTag = m.styles.badgeOK.Render("verified")
		}
		title := firstNonEmpty(ses.PromptGoal, ses.OutcomeSummary, ses.SessionID)
		row := fmt.Sprintf("%-11s %-14s %s  %s",
			truncateEllipsis(firstNonEmpty(ses.Client, "agent"), 11),
			truncateEllipsis(firstNonEmpty(ses.Space, "default"), 14),
			vTag,
			truncateEllipsis(title, max(width-44, 16)),
		)
		if i == cur {
			lines = append(lines, m.styles.rowSelected.Render("▸ "+row))
		} else {
			lines = append(lines, m.styles.rowNormal.Render("  "+row))
		}
	}

	if !m.expanded {
		return strings.Join(lines, "\n")
	}
	return strings.Join(lines, "\n") + "\n\n" + m.renderSessionDetail(m.snap.Sessions[cur], width)
}

func (m Model) renderSessionDetail(ses SessionItem, width int) string {
	lines := []string{
		m.styles.sectionTitle.Render("Session · " + truncateEllipsis(ses.SessionID, 28)),
		m.styles.label.Render("Goal    ") + m.styles.valueStrong.Render(truncateEllipsis(ses.PromptGoal, max(width-14, 20))),
		m.styles.label.Render("Outcome ") + m.styles.value.Render(truncateEllipsis(firstNonEmpty(ses.OutcomeSummary, "in progress"), max(width-14, 20))),
		m.styles.label.Render("Stats   ") + m.styles.muted.Render(fmt.Sprintf("%d tools · %d files · %d verifications · %d dead-ends filtered",
			ses.ToolCount, len(ses.FilesModified), len(ses.VerificationRuns), len(ses.DiscardedAttempts))),
	}
	if len(ses.FilesModified) > 0 {
		lines = append(lines, m.styles.label.Render("Files   ")+m.styles.muted.Render(truncateEllipsis(strings.Join(ses.FilesModified, ", "), max(width-14, 20))))
	}
	return m.styles.gutterAccent.Width(width).Render(strings.Join(lines, "\n"))
}

func (m Model) renderBrainSpacesList(width, maxHeight int) string {
	lines := []string{m.styles.sectionTitle.Render(fmt.Sprintf("Spaces (%d)", len(m.snap.Spaces)))}
	if len(m.snap.Spaces) == 0 {
		msg := "No Spaces yet — press n to save your first note."
		if !m.snap.BrainEngine.Online {
			msg = "Brain (:18422) is stopped — press s to start local engines."
		}
		lines = append(lines, m.styles.muted.Render("  "+msg))
		return strings.Join(lines, "\n")
	}

	cur := clampInt(m.cursors[TabBrain], 0, len(m.snap.Spaces)-1)
	maxRows := max(maxHeight-2, 3)
	if m.expanded {
		maxRows = max(maxRows-5, 2)
	}
	start := max(cur-maxRows+1, 0)
	end := min(start+maxRows, len(m.snap.Spaces))

	for i := start; i < end; i++ {
		sp := m.snap.Spaces[i]
		age := "—"
		if sp.UpdatedAt > 0 {
			age = formatAgeShort(time.Since(time.Unix(sp.UpdatedAt, 0))) + " ago"
		}
		row := fmt.Sprintf("%-18s %-8s %3d notes · %3d commits · %2d anchored · %s",
			truncateEllipsis(sp.Name, 18),
			m.styles.badgeOK.Render(firstNonEmpty(sp.State, "active")),
			sp.FragmentCount,
			sp.CommitCount,
			sp.SettledAnchors,
			age,
		)
		if i == cur {
			lines = append(lines, m.styles.rowSelected.Render("▸ "+row))
		} else {
			lines = append(lines, m.styles.rowNormal.Render("  "+row))
		}
	}

	if !m.expanded {
		return strings.Join(lines, "\n")
	}
	sp := m.snap.Spaces[cur]
	detail := m.styles.gutterAccent.Width(width).Render(strings.Join([]string{
		m.styles.sectionTitle.Render("Space · " + SanitizeText(sp.Name)),
		m.styles.label.Render("Branch  ") + m.styles.value.Render(firstNonEmpty(SanitizeText(sp.Branch), "main")),
		m.styles.label.Render("Latest  ") + m.styles.value.Render(truncateEllipsis(firstNonEmpty(sp.LatestMessage, "(no commit message)"), max(width-14, 20))),
		m.styles.label.Render("Counts  ") + m.styles.muted.Render(fmt.Sprintf("%d files · %d notes · %d settled anchors", sp.FileCount, sp.FragmentCount, sp.SettledAnchors)),
	}, "\n"))
	return strings.Join(lines, "\n") + "\n\n" + detail
}

func (m Model) renderBrainSearchResults(width, maxHeight int) string {
	lines := []string{m.styles.sectionTitle.Render(fmt.Sprintf("Matches for %q (%d)", m.searchQuery, len(m.searchResults)))}
	if m.searchErr != "" {
		notice := m.styles.gutterAccent.Width(width).Render(
			m.styles.badgeWarn.Render("● "+m.searchErr),
		)
		lines = append(lines, "", notice)
		return strings.Join(lines, "\n")
	}
	if len(m.searchResults) == 0 {
		lines = append(lines, m.styles.muted.Render("  No matching memories — press / to search again or v to switch view."))
		return strings.Join(lines, "\n")
	}

	cur := clampInt(m.cursors[TabBrain], 0, len(m.searchResults)-1)
	maxRows := max(maxHeight-2, 3)
	if m.expanded {
		maxRows = max(maxRows-5, 2)
	}
	start := max(cur-maxRows+1, 0)
	end := min(start+maxRows, len(m.searchResults))

	for i := start; i < end; i++ {
		note := m.searchResults[i]
		zone := AccessZoneName(note.Level, note.Class, note.Public)
		row := fmt.Sprintf("%-14s %s %s",
			truncateEllipsis(note.Space, 14),
			m.styles.renderZoneBadge(zone),
			truncateEllipsis(note.Text, max(width-38, 16)),
		)
		if i == cur {
			lines = append(lines, m.styles.rowSelected.Render("▸ "+row))
		} else {
			lines = append(lines, m.styles.rowNormal.Render("  "+row))
		}
	}

	if !m.expanded {
		return strings.Join(lines, "\n")
	}
	note := m.searchResults[cur]
	zone := AccessZoneName(note.Level, note.Class, note.Public)
	detail := m.styles.gutterAccent.Width(width).Render(strings.Join([]string{
		m.styles.sectionTitle.Render(fmt.Sprintf("Note #%d · %s", note.Seq, SanitizeText(note.Space))) + "  " + m.styles.renderZoneBadge(zone),
		m.styles.label.Render("Path ") + m.styles.muted.Render(firstNonEmpty(SanitizeText(note.Path), "(note)")),
		m.styles.value.Render(truncateEllipsis(note.Text, max(width*2-12, 80))),
	}, "\n"))
	return strings.Join(lines, "\n") + "\n\n" + detail
}
