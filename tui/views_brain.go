package tui

import (
	"fmt"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
)

// renderBrainTab renders the GitHub-style Brain browser:
// Spaces │ Files (or History / Search results) │ File reader (or Edit diff), with search at the bottom.
func (m Model) renderBrainTab(width, height int) string {
	innerW := max(width-4, 52)
	sideW, mainW, detailW := m.threeColWidths(innerW)
	top := m.renderBrainTopBar(innerW)
	bodyH := max(height-4, 5)

	sidebar := m.renderSpacesColumn(sideW, bodyH)
	var main, detail string
	switch {
	case m.searchActive():
		main, detail = m.renderSearchColumns(mainW, detailW, bodyH)
	case m.brainHistory:
		main, detail = m.renderHistoryColumns(mainW, detailW, bodyH)
	default:
		main, detail = m.renderFilesColumns(mainW, detailW, bodyH)
	}
	body := m.renderFinderLayout(innerW, bodyH, sidebar, capLines(main, bodyH), capLines(detail, bodyH))
	return lipgloss.NewStyle().Padding(0, 2).Render(top + "\n\n" + body + "\n" + m.renderBrainSearchBar(innerW))
}

func capLines(s string, maxLines int) string {
	lines := strings.Split(s, "\n")
	if maxLines > 0 && len(lines) > maxLines {
		lines = lines[:maxLines]
	}
	return strings.Join(lines, "\n")
}

func (m Model) renderBrainTopBar(width int) string {
	left := m.styles.sectionTitle.Render("Brain")
	switch {
	case !m.snap.BrainEngine.Online:
		left += "  " + m.styles.badgeMuted.Render("stopped (press s)")
	default:
		left += m.styles.muted.Render(fmt.Sprintf("  %d spaces", len(m.snap.Spaces)))
	}
	right := m.styles.subtle.Render("← spaces · h history · n note · $ sell")
	if m.brainHistory {
		right = m.styles.subtle.Render("h files · Esc back")
	}
	if lipgloss.Width(left)+lipgloss.Width(right)+2 <= width {
		return left + strings.Repeat(" ", max(width-lipgloss.Width(left)-lipgloss.Width(right), 2)) + right
	}
	return left
}

func (m Model) renderSpacesColumn(width, maxHeight int) string {
	focused := m.paneFocus == focusSidebar
	hdr := m.styles.subtle
	if focused {
		hdr = m.styles.label
	}
	lines := []string{hdr.Render("SPACES")}
	if len(m.snap.Spaces) == 0 {
		msg := "No Spaces yet — press n to save your first note."
		if !m.snap.BrainEngine.Online {
			msg = "Brain is stopped — press s to start."
		}
		return strings.Join(append(lines, m.styles.muted.Render(msg)), "\n")
	}
	cur := clampInt(m.cursors[TabBrain], 0, len(m.snap.Spaces)-1)
	rowsH := max(maxHeight-1, 3)
	start := max(cur-rowsH+1, 0)
	end := min(start+rowsH, len(m.snap.Spaces))
	for i := start; i < end; i++ {
		sp := m.snap.Spaces[i]
		age := ""
		if sp.UpdatedAt > 0 {
			age = formatAgeShort(time.Since(time.Unix(sp.UpdatedAt, 0)))
		}
		nameW := max(width-lipgloss.Width(age)-3, 6)
		name := truncateEllipsis(SanitizeText(sp.Name), nameW)
		pad := strings.Repeat(" ", max(width-2-lipgloss.Width(name)-lipgloss.Width(age), 1))
		switch {
		case i == cur && focused:
			lines = append(lines, m.styles.rowSelected.Render("▸ "+name)+pad+m.styles.badgeWarn.Render(age))
		case i == cur:
			lines = append(lines, m.styles.valueStrong.Render("● "+name)+pad+m.styles.subtle.Render(age))
		default:
			lines = append(lines, m.styles.muted.Render("  "+name)+pad+m.styles.subtle.Render(age))
		}
	}
	return strings.Join(lines, "\n")
}

func (m Model) spaceHeaderLine(suffix string) string {
	name := SanitizeText(m.selectedSpaceName())
	return m.styles.sectionTitle.Render(name) + m.styles.subtle.Render(suffix)
}

// renderListWindow renders rows with a scrolling window around cur.
func (m Model) renderListWindow(rows []string, cur, maxRows int, focused bool) []string {
	start := max(cur-maxRows+1, 0)
	end := min(start+maxRows, len(rows))
	out := make([]string, 0, end-start)
	for i := start; i < end; i++ {
		switch {
		case i == cur && focused:
			out = append(out, m.styles.rowSelected.Render("▸ "+rows[i]))
		case i == cur:
			out = append(out, m.styles.valueStrong.Render("● "+rows[i]))
		default:
			out = append(out, m.styles.rowNormal.Render("  "+rows[i]))
		}
	}
	return out
}

func (m Model) zoneGlyph(f SpaceFile) string {
	switch f.Zone() {
	case "Locked Vault":
		return m.styles.badgeVault.Render("■")
	case "Public":
		return m.styles.badgeOK.Render("○")
	default:
		return m.styles.badgeInfo.Render("•")
	}
}

// ---- Files ----

func (m Model) renderFilesColumns(mainW, detailW, maxHeight int) (main, detail string) {
	space := m.selectedSpaceName()
	tree, loaded := m.spaceTrees[space]
	if space == "" {
		return m.styles.muted.Render("Pick a Space on the left."), ""
	}
	suffix := ""
	if loaded {
		more := ""
		if tree.Truncated {
			more = "+"
		}
		suffix = fmt.Sprintf("  ·  %s  ·  %d%s changes", plural(len(tree.Files), "file"), len(tree.Edits), more)
	}
	lines := []string{m.spaceHeaderLine(suffix)}
	rows := m.treeRows()
	switch {
	case !loaded && m.treeErr[space] != "":
		lines = append(lines, "", m.styles.badgeWarn.Render("● "+m.treeErr[space]))
		return strings.Join(lines, "\n"), m.styles.muted.Render("Press r to retry.")
	case !loaded:
		lines = append(lines, "", m.styles.subtle.Render("  Loading files…"))
		return strings.Join(lines, "\n"), ""
	case len(rows) == 0:
		lines = append(lines, "", m.styles.muted.Render("  No files yet — press n to save a note into "+SanitizeText(space)+"."))
		return strings.Join(lines, "\n"), ""
	}
	labels := make([]string, len(rows))
	for i, r := range rows {
		labels[i] = m.treeRowLabel(r, mainW-2)
	}
	cur := clampInt(m.treeCursor, 0, len(rows)-1)
	lines = append(lines, m.renderListWindow(labels, cur, max(maxHeight-1, 3), m.paneFocus == focusMain)...)
	return strings.Join(lines, "\n"), m.renderTreeRowDetail(rows[cur], detailW)
}

func (m Model) treeRowLabel(r treeRow, width int) string {
	indent := strings.Repeat("  ", r.Depth)
	var left, right string
	switch {
	case r.IsFacts:
		left = m.styles.badgeInfo.Render("◆") + " Facts"
		right = fmt.Sprintf("%d", r.Count)
	case r.IsDir:
		arrow := "▸"
		if r.Open {
			arrow = "▾"
		}
		left = indent + arrow + " " + SanitizeText(r.Name) + "/"
		right = fmt.Sprintf("%d", r.Count)
	default:
		name := SanitizeText(r.Name)
		if r.File.Level >= 80 {
			name += " (sealed)"
		}
		left = indent + m.zoneGlyph(r.File) + " " + name
		if r.File.UpdatedAt > 0 {
			right = formatAgeShort(time.Since(time.Unix(r.File.UpdatedAt, 0)))
		}
	}
	avail := max(width-lipgloss.Width(right)-2, 8)
	if lipgloss.Width(left) > avail {
		left = truncateEllipsis(left, avail)
	}
	return left + strings.Repeat(" ", max(width-lipgloss.Width(left)-lipgloss.Width(right)-2, 1)) + m.styles.subtle.Render(right)
}

func (m Model) renderTreeRowDetail(r treeRow, width int) string {
	switch {
	case r.IsFacts:
		return m.renderFactsDetail(width)
	case r.IsDir:
		lines := []string{
			m.styles.sectionTitle.Render(SanitizeText(r.Path)+"/") + m.styles.subtle.Render(fmt.Sprintf("  ·  %d files", r.Count)),
		}
		lines = append(lines, m.renderEditList(m.editsForPath(r.Path, true), width, 10, "Recent changes")...)
		return strings.Join(lines, "\n")
	default:
		return m.renderFileDetail(r.File, width)
	}
}

func (m Model) renderFileDetail(f SpaceFile, width int) string {
	space := m.selectedSpaceName()
	key := fileKey(space, f.Path)
	lines := []string{
		m.styles.sectionTitle.Render(truncateEllipsis(SanitizeText(f.Path), max(width-2, 16))),
		m.styles.renderZoneBadge(f.Zone()) + m.styles.subtle.Render(fileMetaLine(f)),
		"",
	}
	switch {
	case f.Level >= 80 && m.revealKey == key && m.revealText != "":
		lines = append(lines,
			m.styles.badgeWarn.Render("! Revealed in RAM — moving or Esc seals it again"),
			"",
			m.styles.value.Render(truncateEllipsis(SanitizeText(m.revealText), max(width*12, 360))),
		)
	case f.Level >= 80 && m.revealKey == key:
		lines = append(lines, m.styles.subtle.Render("Unsealing…"))
	case f.Level >= 80:
		lines = append(lines,
			m.styles.badgeVault.Render("■ Sealed"),
			m.styles.muted.Render("Hidden from search, AI chat bots, and exports."),
			m.styles.keyHint.Render("Enter")+m.styles.value.Render(" reveal on this screen only"),
		)
	case m.fileErr[key] != "":
		lines = append(lines, m.styles.badgeWarn.Render("● "+m.fileErr[key]))
	default:
		text, ok := m.fileCache[key]
		if !ok {
			lines = append(lines, m.styles.subtle.Render("Loading…"))
		} else {
			if strings.TrimSpace(text) == "" {
				text = "(empty file)"
			}
			lines = append(lines, m.styles.value.Render(truncateEllipsis(SanitizeText(text), max(width*10, 300))))
		}
	}
	if f.LockedParts > 0 {
		lines = append(lines, "", m.styles.badgeVault.Render(fmt.Sprintf("■ %d sealed part(s) inside this file", f.LockedParts)))
	}
	lines = append(lines, m.renderEditList(m.editsForPath(f.Path, false), width, 5, "History")...)
	return strings.Join(lines, "\n")
}

func fileMetaLine(f SpaceFile) string {
	if f.UpdatedAt <= 0 {
		return ""
	}
	meta := fmt.Sprintf("  edited %s ago by %s", formatAgeShort(time.Since(time.Unix(f.UpdatedAt, 0))), firstNonEmpty(SanitizeText(f.LastAuthor), "local"))
	if f.Edits > 1 {
		meta += fmt.Sprintf(" · %d edits", f.Edits)
	}
	return meta
}

func (m Model) editGlyph(action string) string {
	switch action {
	case "verified":
		return m.styles.badgeOK.Render("✓")
	case "added":
		return m.styles.badgeOK.Render("+")
	case "removed":
		return m.styles.badgeBad.Render("−")
	case "sealed":
		return m.styles.badgeVault.Render("■")
	default:
		return m.styles.badgeInfo.Render("✎")
	}
}

func (m Model) editRow(e SpaceEdit, width int) string {
	age := formatAgeShort(time.Since(time.Unix(e.Timestamp, 0)))
	who := truncateEllipsis(firstNonEmpty(SanitizeText(e.Author), "local"), 11)
	return fmt.Sprintf("%s %-11s %4s  %s", m.editGlyph(e.Action), who, age, truncateEllipsis(SanitizeText(e.Message), max(width-22, 10)))
}

func (m Model) renderEditList(edits []SpaceEdit, width, limit int, title string) []string {
	if len(edits) == 0 {
		return nil
	}
	out := []string{"", m.styles.label.Render(fmt.Sprintf("%s (%d)", title, len(edits)))}
	for i := 0; i < min(len(edits), limit); i++ {
		out = append(out, m.editRow(edits[i], width))
	}
	if len(edits) > limit {
		out = append(out, m.styles.subtle.Render(fmt.Sprintf("+%d more · press h for full history", len(edits)-limit)))
	}
	return out
}

func (m Model) renderFactsDetail(width int) string {
	facts := m.factsForSpace(m.selectedSpaceName())
	lines := []string{m.styles.sectionTitle.Render(fmt.Sprintf("Facts (%d)", len(facts))), m.styles.subtle.Render("Structured facts your Rules can check"), ""}
	for i := 0; i < min(len(facts), 12); i++ {
		f := facts[i]
		lines = append(lines,
			m.styles.badgeInfo.Render("◆ ")+m.styles.valueStrong.Render(truncateEllipsis(SanitizeText(f.PlainText), max(width-3, 16))),
			"  "+m.styles.renderZoneBadge(f.Zone)+m.styles.subtle.Render(" · "+SanitizeText(f.Domain)),
		)
	}
	if len(facts) > 12 {
		lines = append(lines, m.styles.subtle.Render(fmt.Sprintf("+%d more", len(facts)-12)))
	}
	return strings.Join(lines, "\n")
}

// ---- History ----

func (m Model) renderHistoryColumns(mainW, detailW, maxHeight int) (main, detail string) {
	tree, loaded := m.currentTree()
	if !loaded {
		return m.spaceHeaderLine("  ·  History") + "\n\n" + m.styles.subtle.Render("  Loading history…"), ""
	}
	suffix := fmt.Sprintf("  ·  History (%d)", len(tree.Edits))
	lines := []string{m.spaceHeaderLine(suffix)}
	if len(tree.Edits) == 0 {
		return strings.Join(append(lines, "", m.styles.muted.Render("  No changes yet.")), "\n"), ""
	}
	labels := make([]string, len(tree.Edits))
	for i, e := range tree.Edits {
		labels[i] = m.editRow(e, mainW-2)
	}
	cur := clampInt(m.historyCursor, 0, len(tree.Edits)-1)
	lines = append(lines, m.renderListWindow(labels, cur, max(maxHeight-1, 3), m.paneFocus == focusMain)...)
	if tree.Truncated && cur == len(tree.Edits)-1 {
		lines = append(lines, m.styles.subtle.Render(fmt.Sprintf("  showing latest %d of %d commits", len(tree.Edits), tree.TotalCommits)))
	}
	return strings.Join(lines, "\n"), m.renderEditDetail(tree.Edits[cur], detailW)
}

func (m Model) renderEditDetail(e SpaceEdit, width int) string {
	lines := []string{
		m.editGlyph(e.Action) + " " + m.styles.valueStrong.Render(truncateEllipsis(SanitizeText(e.Message), max(width-3, 16))),
		m.styles.subtle.Render(fmt.Sprintf("by %s · %s · %s",
			firstNonEmpty(SanitizeText(e.Author), "local"),
			time.Unix(e.Timestamp, 0).Format("2006-01-02 15:04"),
			plural(len(e.Paths), "file"))),
		"",
	}
	key := fileKey(m.selectedSpaceName(), e.CommitHash)
	text, ok := m.diffCache[key]
	if !ok {
		return strings.Join(append(lines, m.styles.subtle.Render("Loading changes…")), "\n")
	}
	if strings.TrimSpace(text) == "" {
		text = "No visible changes (metadata only)."
	}
	for _, ln := range strings.Split(text, "\n") {
		ln = truncateEllipsis(SanitizeText(ln), max(width, 16))
		switch {
		case strings.HasPrefix(ln, "  +"):
			lines = append(lines, m.styles.badgeOK.Render(ln))
		case strings.HasPrefix(ln, "  -"):
			lines = append(lines, m.styles.badgeBad.Render(ln))
		case strings.HasPrefix(ln, "  ■"):
			lines = append(lines, m.styles.badgeVault.Render(ln))
		case !strings.HasPrefix(ln, "  "):
			lines = append(lines, m.styles.label.Render(ln))
		default:
			lines = append(lines, m.styles.muted.Render(ln))
		}
	}
	return strings.Join(lines, "\n")
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// ---- Search (bottom bar) ----

func (m Model) renderSearchColumns(mainW, detailW, maxHeight int) (main, detail string) {
	title := m.styles.sectionTitle.Render("Search") + m.styles.subtle.Render(fmt.Sprintf("  ·  %q", m.searchQuery))
	lines := []string{title}
	switch {
	case m.searchLoading:
		return strings.Join(append(lines, "", m.styles.subtle.Render("  Searching…")), "\n"), ""
	case m.searchErr != "":
		return strings.Join(append(lines, "", m.styles.badgeWarn.Render("● "+m.searchErr)), "\n"), ""
	case len(m.searchResults) == 0:
		return strings.Join(append(lines, "", m.styles.muted.Render("  Nothing found. Press / to try other words.")), "\n"), ""
	}
	labels := make([]string, len(m.searchResults))
	for i, n := range m.searchResults {
		where := truncateEllipsis(SanitizeText(n.Space), 12)
		zone := AccessZoneName(n.Level, n.Class, n.Public)
		preview := cleanNotePreview(n.Text)
		if zone == "Locked Vault" {
			preview = firstNonEmpty(baseNotePath(SanitizeText(n.Path)), "secret") + " (sealed)"
		}
		badge := m.styles.renderZoneBadge(zone)
		labels[i] = fmt.Sprintf("%-12s %s %s", where, badge, truncateEllipsis(preview, max(mainW-18-lipgloss.Width(badge), 8)))
	}
	cur := clampInt(m.searchCursor, 0, len(m.searchResults)-1)
	lines = append(lines, m.renderListWindow(labels, cur, max(maxHeight-1, 3), m.paneFocus == focusMain)...)
	n := m.searchResults[cur]
	zone := AccessZoneName(n.Level, n.Class, n.Public)
	body := m.styles.value.Render(truncateEllipsis(SanitizeText(n.Text), max(detailW*8, 200)))
	if zone == "Locked Vault" {
		body = m.styles.badgeVault.Render("■ Sealed") + m.styles.muted.Render(" — open it in its Space and press Enter to reveal")
	}
	detail = strings.Join([]string{
		m.styles.sectionTitle.Render(SanitizeText(n.Space)) + "  " + m.styles.renderZoneBadge(zone),
		m.styles.subtle.Render(firstNonEmpty(SanitizeText(baseNotePath(n.Path)), "(note)")),
		"",
		body,
		"",
		m.styles.keyHint.Render("Enter") + m.styles.subtle.Render(" open in its Space · Esc close search"),
	}, "\n")
	return strings.Join(lines, "\n"), detail
}

func baseNotePath(p string) string {
	if i := strings.IndexByte(p, '#'); i > 0 {
		return p[:i]
	}
	return p
}

func (m Model) renderBrainSearchBar(width int) string {
	if m.inputMode == inputSearch {
		return ""
	}
	bar := m.styles.promptGlyph.Render("/ ") + m.styles.subtle.Render("Search Brain…")
	if m.searchActive() {
		bar = m.styles.promptGlyph.Render("/ ") + m.styles.valueStrong.Render(truncateEllipsis(m.searchQuery, 40)) +
			m.styles.subtle.Render(fmt.Sprintf("  ·  %d results  ·  Enter open  ·  Esc clear", len(m.searchResults)))
	}
	return m.styles.hairline.Render(strings.Repeat("─", max(width, 10))) + "\n" + bar
}

// ---- shared helpers ----

func shortFileName(p string) string {
	clean := strings.ReplaceAll(strings.TrimSpace(p), "\\", "/")
	if idx := strings.LastIndexByte(clean, '/'); idx >= 0 && idx+1 < len(clean) {
		return clean[idx+1:]
	}
	return clean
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
