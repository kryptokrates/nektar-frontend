package tui

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
)

var diffHunkRe = regexp.MustCompile(`^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@`)

type diffFileStats struct {
	adds int
	dels int
}

func computeDiffFileStats(diffText string) diffFileStats {
	var st diffFileStats
	for _, ln := range strings.Split(strings.ReplaceAll(diffText, "\r\n", "\n"), "\n") {
		switch {
		case strings.HasPrefix(ln, "+++ "), strings.HasPrefix(ln, "--- "), strings.HasPrefix(ln, "@@ "):
		case strings.HasPrefix(ln, "+"):
			st.adds++
		case strings.HasPrefix(ln, "-"):
			st.dels++
		}
	}
	return st
}

func visibleDiffEntries(entries []SpaceDiffEntry) []SpaceDiffEntry {
	var out []SpaceDiffEntry
	for _, e := range entries {
		if strings.Contains(e.Path, "#") {
			continue
		}
		out = append(out, e)
	}
	return out
}

func shortCommitSHA(e SpaceEdit) string {
	h := strings.TrimSpace(e.CommitHash)
	if len(h) >= 7 {
		return h[:7]
	}
	if h != "" {
		return h
	}
	if e.Seq > 0 {
		return fmt.Sprintf("#%d", e.Seq)
	}
	return "commit"
}

func diffStatusCode(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "added", "add":
		return "A"
	case "deleted", "removed", "del":
		return "D"
	case "sealed", "locked":
		return "L"
	default:
		return "M"
	}
}

func (m Model) renderDiffStatusBadge(status string) string {
	code := diffStatusCode(status)
	switch code {
	case "A":
		return m.styles.badgeOK.Render("A")
	case "D":
		return m.styles.badgeBad.Render("D")
	case "L":
		return m.styles.badgeVault.Render("■")
	default:
		return m.styles.badgeWarn.Render("M")
	}
}

func (m Model) renderDiffBar(adds, dels int) string {
	const blocks = 5
	total := adds + dels
	if total == 0 {
		return m.styles.subtle.Render(strings.Repeat("▱", blocks))
	}
	addBlocks := (adds*blocks + total/2) / total
	if adds > 0 && addBlocks == 0 {
		addBlocks = 1
	}
	delBlocks := min(blocks-addBlocks, blocks)
	if dels > 0 && delBlocks == 0 && addBlocks > 1 {
		addBlocks--
		delBlocks = 1
	}
	if adds == 0 {
		addBlocks = 0
		delBlocks = min(blocks, max(dels, 1))
	}
	empty := max(blocks-addBlocks-delBlocks, 0)
	return m.styles.badgeOK.Render(strings.Repeat("▰", addBlocks)) +
		m.styles.badgeBad.Render(strings.Repeat("▰", delBlocks)) +
		m.styles.subtle.Render(strings.Repeat("▱", empty))
}

func primaryCommitLabel(e SpaceEdit) string {
	if len(e.Paths) == 0 {
		return firstNonEmpty(SanitizeText(e.Message), "metadata update")
	}
	first := shortFileName(e.Paths[0])
	if first == "" {
		first = SanitizeText(e.Paths[0])
	}
	if len(e.Paths) == 1 {
		return first
	}
	return fmt.Sprintf("%s +%d", first, len(e.Paths)-1)
}

func (m Model) renderGitHubHistoryColumns(mainW, detailW, maxHeight int) (main, detail string) {
	tree, loaded := m.currentTree()
	space := SanitizeText(m.currentSpace())
	title := m.styles.sectionTitle.Render(space) + m.styles.subtle.Render(" · commits")
	if m.historyPath != "" {
		title = m.styles.sectionTitle.Render(shortFileName(m.historyPath)) + m.styles.subtle.Render(" · file history")
	}
	if !loaded {
		return title + "\n\n" + m.styles.subtle.Render("  Loading commit graph…"), ""
	}

	edits := m.visibleHistoryEdits()
	countLabel := fmt.Sprintf(" (%d)", len(edits))
	header := title + m.styles.subtle.Render(countLabel)
	if m.historyPath != "" {
		header += m.styles.subtle.Render(" · f all")
	}
	if len(edits) == 0 {
		emptyMsg := "  No commits yet."
		if m.historyPath != "" {
			emptyMsg = "  No commits touch " + SanitizeText(m.historyPath) + " (press f for all)."
		}
		return strings.Join([]string{header, "", m.styles.muted.Render(emptyMsg)}, "\n"), ""
	}

	cur := clampInt(m.historyCursor, 0, len(edits)-1)
	rowBudget := max((maxHeight-3)/2, 2)
	start := clampInt(cur-rowBudget/2, 0, max(len(edits)-rowBudget, 0))
	end := min(start+rowBudget, len(edits))

	lines := []string{header}
	if start > 0 {
		lines = append(lines, m.styles.subtle.Render(fmt.Sprintf("  ↑ %d newer", start)))
	}
	for i := start; i < end; i++ {
		e := edits[i]
		sha := shortCommitSHA(e)
		age := formatAgeShort(time.Since(time.Unix(e.Timestamp, 0)))
		target := primaryCommitLabel(e)
		maxTargetW := max(mainW-len(sha)-len(age)-7, 10)
		target = truncateEllipsis(SanitizeText(target), maxTargetW)
		pad := strings.Repeat(" ", max(mainW-len(sha)-lipgloss.Width(target)-len(age)-5, 1))

		node := m.styles.subtle.Render("○")
		pipe := m.styles.subtle.Render("│")
		if i == len(edits)-1 {
			pipe = " "
		}
		if i == cur {
			node = m.styles.brandTitle.Render("●")
			line1 := node + " " + m.styles.badgeWarn.Render(sha) + " " + m.styles.valueStrong.Render(target) + pad + m.styles.subtle.Render(age)
			msg := truncateEllipsis(firstNonEmpty(SanitizeText(e.Author), "local")+" · "+firstNonEmpty(SanitizeText(e.Message), "commit"), max(mainW-6, 12))
			line2 := pipe + "  " + m.editGlyph(e.Action) + " " + m.styles.muted.Render(msg)
			lines = append(lines, m.styles.rowSelected.Render(line1), line2)
		} else {
			line1 := node + " " + m.styles.badgeInfo.Render(sha) + " " + m.styles.rowNormal.Render(target) + pad + m.styles.subtle.Render(age)
			msg := truncateEllipsis(firstNonEmpty(SanitizeText(e.Author), "local")+" · "+firstNonEmpty(SanitizeText(e.Message), "commit"), max(mainW-6, 12))
			line2 := pipe + "  " + m.editGlyph(e.Action) + " " + m.styles.subtle.Render(msg)
			lines = append(lines, line1, line2)
		}
	}
	if end < len(edits) {
		lines = append(lines, m.styles.subtle.Render(fmt.Sprintf("  ↓ %d older", len(edits)-end)))
	}
	_ = tree
	return strings.Join(lines, "\n"), m.renderGitHubCommitDetail(edits[cur], detailW, maxHeight)
}

func (m Model) renderGitHubCommitDetail(e SpaceEdit, width, maxHeight int) string {
	key := fileKey(m.currentSpace(), e.CommitHash)
	entries, hasEntries := m.diffEntries[key]
	if m.historyPath != "" && len(entries) > 1 {
		entries = prioritizeMatchingDiffEntries(entries, m.historyPath, m.historyPathIsDir)
	}

	var totalAdds, totalDels int
	fileStats := make([]diffFileStats, len(entries))
	for i, ent := range entries {
		st := computeDiffFileStats(ent.DiffText)
		fileStats[i] = st
		totalAdds += st.adds
		totalDels += st.dels
	}

	sha := shortCommitSHA(e)
	statText := ""
	if hasEntries && (totalAdds > 0 || totalDels > 0) {
		statText = "  " + m.styles.badgeOK.Render(fmt.Sprintf("+%d", totalAdds)) + " " + m.styles.badgeBad.Render(fmt.Sprintf("-%d", totalDels))
	}
	fileCount := len(e.Paths)
	if hasEntries && len(entries) > 0 {
		fileCount = len(entries)
	}

	header := []string{
		m.styles.brandTitle.Render("● "+sha) + "  " + m.styles.valueStrong.Render(truncateEllipsis(SanitizeText(e.Message), max(width-len(sha)-6, 14))),
		m.styles.subtle.Render(fmt.Sprintf("%s · %s · %s changed",
			firstNonEmpty(SanitizeText(e.Author), "local"),
			time.Unix(e.Timestamp, 0).Format("2006-01-02 15:04"),
			plural(fileCount, "file"))) + statText,
	}

	if !hasEntries {
		if text, ok := m.diffCache[key]; ok {
			if strings.TrimSpace(text) == "" {
				return strings.Join(append(header, "", m.styles.muted.Render("No visible file changes (metadata only).")), "\n")
			}
			return strings.Join(append(header, "", m.styles.muted.Render(truncateEllipsis(SanitizeText(text), max(width, 20)))), "\n")
		}
		return strings.Join(append(header, "", m.styles.subtle.Render("Loading per-file diff…")), "\n")
	}

	if len(entries) == 0 {
		return strings.Join(append(header, "", m.styles.muted.Render("No visible file changes (metadata only).")), "\n")
	}

	var doc []string
	// GitHub-style changed-files summary card at top.
	if len(entries) > 0 {
		doc = append(doc, m.styles.label.Render(fmt.Sprintf("Files changed (%d)", len(entries))))
		for i, ent := range entries {
			if i >= 6 {
				doc = append(doc, m.styles.subtle.Render(fmt.Sprintf("  +%d more file(s)…", len(entries)-6)))
				break
			}
			st := fileStats[i]
			mark := "  "
			if m.historyPath != "" && matchesHistoryFilter(ent.Path, m.historyPath, m.historyPathIsDir) {
				mark = m.styles.brandTitle.Render("▸ ")
			}
			counts := m.styles.badgeOK.Render(fmt.Sprintf("+%d", st.adds)) + " " + m.styles.badgeBad.Render(fmt.Sprintf("-%d", st.dels))
			bar := m.renderDiffBar(st.adds, st.dels)
			pMax := max(width-24, 16)
			p := truncateEllipsis(SanitizeText(ent.Path), pMax)
			gap := strings.Repeat(" ", max(pMax-lipgloss.Width(p)+2, 2))
			doc = append(doc, mark+m.renderDiffStatusBadge(ent.Status)+" "+m.styles.value.Render(p)+gap+counts+" "+bar)
		}
		doc = append(doc, "")
	}

	// Per-file unified diff blocks with line numbers, separated `+ ` / `− ` gutter, and word-wrap.
	for i, ent := range entries {
		doc = append(doc, m.renderGitHubDiffFileBlock(ent, fileStats[i], width)...)
		if i+1 < len(entries) {
			doc = append(doc, "")
		}
	}

	budget := max(maxHeight-len(header)-2, 5)
	maxScroll := max(len(doc)-budget, 0)
	scroll := clampInt(m.readerScroll, 0, maxScroll)
	end := min(scroll+budget, len(doc))

	out := append([]string{}, header...)
	out = append(out, "")
	out = append(out, doc[scroll:end]...)
	if len(doc) > budget {
		out = append(out, m.styles.subtle.Render(fmt.Sprintf("── lines %d–%d of %d (J/K or PgUp/PgDn to scroll) ──", scroll+1, end, len(doc))))
	}
	return strings.Join(out, "\n")
}

func (m Model) renderGitHubDiffFileBlock(ent SpaceDiffEntry, st diffFileStats, width int) []string {
	titleText := fmt.Sprintf(" %s  %s  (+%d -%d) ", diffStatusCode(ent.Status), truncateEllipsis(SanitizeText(ent.Path), max(width-20, 14)), st.adds, st.dels)
	ruleLen := max(width-lipgloss.Width(titleText)-2, 2)
	fileHeader := m.styles.hairline.Render("┌─ ") +
		m.renderDiffStatusBadge(ent.Status) +
		m.styles.valueStrong.Render("  "+truncateEllipsis(SanitizeText(ent.Path), max(width-22, 14))+" ") +
		m.styles.subtle.Render(fmt.Sprintf("(+%d -%d) ", st.adds, st.dels)) +
		m.styles.hairline.Render(strings.Repeat("─", max(ruleLen-4, 1)))
	lines := []string{fileHeader}

	bodyW := max(width-11, 20)
	oldLine, newLine := 1, 1
	rawLines := strings.Split(strings.TrimRight(strings.ReplaceAll(ent.DiffText, "\r\n", "\n"), "\n"), "\n")
	for _, raw := range rawLines {
		switch {
		case raw == "", strings.HasPrefix(raw, "--- "), strings.HasPrefix(raw, "+++ "):
			continue
		case strings.HasPrefix(raw, "@@ "):
			if hm := diffHunkRe.FindStringSubmatch(raw); len(hm) == 3 {
				_, _ = fmt.Sscanf(hm[1], "%d", &oldLine)
				_, _ = fmt.Sscanf(hm[2], "%d", &newLine)
			}
			lines = append(lines, m.styles.badgeInfo.Render(truncateEllipsis(SanitizeInput(raw), max(width-1, 20))))
		case strings.Contains(raw, "[locked"):
			lines = append(lines, m.styles.subtle.Render("     │ ")+m.styles.badgeVault.Render("■  Locked Vault change (sealed)"))
		case strings.HasPrefix(raw, "+"):
			content := strings.TrimPrefix(raw, "+")
			wrapped := wrapSanitizedMultiline(content, bodyW)
			if len(wrapped) == 0 {
				wrapped = []string{""}
			}
			for j, wl := range wrapped {
				gutter := m.styles.subtle.Render("     │ ")
				sign := m.styles.badgeOK.Render("  ")
				if j == 0 {
					gutter = m.styles.badgeOK.Render(fmt.Sprintf("%4d", newLine)) + m.styles.subtle.Render(" │ ")
					sign = m.styles.badgeOK.Render("+ ")
				}
				lines = append(lines, gutter+sign+m.styles.value.Render(wl))
			}
			newLine++
		case strings.HasPrefix(raw, "-"):
			content := strings.TrimPrefix(raw, "-")
			wrapped := wrapSanitizedMultiline(content, bodyW)
			if len(wrapped) == 0 {
				wrapped = []string{""}
			}
			for j, wl := range wrapped {
				gutter := m.styles.subtle.Render("     │ ")
				sign := m.styles.badgeBad.Render("  ")
				if j == 0 {
					gutter = m.styles.badgeBad.Render(fmt.Sprintf("%4d", oldLine)) + m.styles.subtle.Render(" │ ")
					sign = m.styles.badgeBad.Render("− ")
				}
				lines = append(lines, gutter+sign+m.styles.muted.Render(wl))
			}
			oldLine++
		default:
			content := strings.TrimPrefix(raw, " ")
			wrapped := wrapSanitizedMultiline(content, bodyW)
			if len(wrapped) == 0 {
				wrapped = []string{""}
			}
			for j, wl := range wrapped {
				gutter := m.styles.subtle.Render("     │ ")
				if j == 0 {
					gutter = m.styles.subtle.Render(fmt.Sprintf("%4d │ ", newLine))
				}
				lines = append(lines, gutter+"  "+m.styles.muted.Render(wl))
			}
			oldLine++
			newLine++
		}
	}
	return lines
}

func matchesHistoryFilter(path, filter string, isDir bool) bool {
	if filter == "" {
		return true
	}
	return path == filter || (isDir && strings.HasPrefix(path, filter+"/"))
}

func prioritizeMatchingDiffEntries(entries []SpaceDiffEntry, filter string, isDir bool) []SpaceDiffEntry {
	var first, rest []SpaceDiffEntry
	for _, ent := range entries {
		if matchesHistoryFilter(ent.Path, filter, isDir) {
			first = append(first, ent)
		} else {
			rest = append(rest, ent)
		}
	}
	return append(first, rest...)
}
