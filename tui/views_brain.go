package tui

import (
	"fmt"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
)

// renderBrainTab renders View 2 (Memory) as a clean 2-pane browser auto-pinned to the active Space:
// Left 40% = Notes, Files & Secret Doors │ Right 60% = Full Scrollable Markdown Reader + inline history.
// Zero 3rd Spaces sidebar, zero '$ sell' prompts, zero 300-char note truncation.
func (m Model) renderBrainTab(width, height int) string {
	innerW := max(width-4, 52)
	mainW, detailW := m.splitWidthsPct(innerW, 40)
	top := m.renderBrainTopBar(innerW)
	bodyH := max(height-4, 5)

	var main, detail string
	switch {
	case m.searchActive():
		main, detail = m.renderSearchColumns(mainW, detailW, bodyH)
	case m.brainHistory:
		main, detail = m.renderGitHubHistoryColumns(mainW, detailW, bodyH)
	default:
		main, detail = m.renderFilesColumns(mainW, detailW, bodyH)
	}
	body := m.renderTwoPane(innerW, bodyH, 40, main, detail)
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
	sp := SanitizeText(m.currentSpace())
	repoNote := ""
	if m.isCwdSpace(sp) {
		repoNote = " (this repo)"
	}
	left := m.styles.sectionTitle.Render("Memory") + "  " +
		m.styles.badgeInfo.Render("Space: "+sp) +
		m.styles.subtle.Render(repoNote)

	if !m.snap.BrainEngine.Online {
		left += "  " + m.styles.badgeMuted.Render("stopped (press s)")
	} else if len(m.snap.Spaces) > 1 {
		left += m.styles.muted.Render(fmt.Sprintf("  ·  %d spaces", len(m.snap.Spaces)))
	}

	right := m.styles.subtle.Render("S switch · r ruled out · h history · n note · Backspace forget")
	if m.brainRuledOutOnly {
		left += "  " + m.styles.badgeWarn.Render("[RULED OUT]")
	}
	if m.brainHistory {
		right = m.styles.subtle.Render("f file/all · h files · J/K scroll diff · Esc back")
	}
	if lipgloss.Width(left)+lipgloss.Width(right)+2 <= width {
		return left + strings.Repeat(" ", max(width-lipgloss.Width(left)-lipgloss.Width(right), 2)) + right
	}
	return left
}

func (m Model) renderListWindow(rows []string, cur, maxRows int) []string {
	start := max(cur-maxRows+1, 0)
	end := min(start+maxRows, len(rows))
	out := make([]string, 0, end-start)
	for i := start; i < end; i++ {
		if i == cur {
			out = append(out, m.styles.rowSelected.Render("▸ "+rows[i]))
		} else {
			out = append(out, m.styles.rowNormal.Render("  "+rows[i]))
		}
	}
	return out
}

func isRuledOutRow(r treeRow) bool {
	if r.IsDir || r.IsDoors || r.IsFacts {
		return false
	}
	return strings.Contains(r.NoteText, "::EXCLUDE{")
}

func filterRuledOutRows(rows []treeRow) []treeRow {
	var out []treeRow
	for _, r := range rows {
		if isRuledOutRow(r) {
			out = append(out, r)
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

func (m Model) renderFilesColumns(mainW, detailW, maxHeight int) (main, detail string) {
	space := m.currentSpace()
	tree, loaded := m.spaceTrees[space]
	rows := m.brainRows()

	suffix := ""
	if loaded {
		suffix = fmt.Sprintf("  ·  %s  ·  %d edits", plural(len(tree.Files), "file"), len(tree.Edits))
	}
	header := m.styles.sectionTitle.Render(SanitizeText(space)) + m.styles.subtle.Render(suffix)
	lines := []string{header}

	switch {
	case !m.snap.BrainEngine.Online:
		lines = append(lines, "", m.styles.muted.Render("  Memory is stopped — press s to start."))
		return strings.Join(lines, "\n"), ""
	case !loaded && m.treeErr[space] != "" && len(rows) == 0:
		lines = append(lines, "", m.styles.badgeWarn.Render("● "+m.treeErr[space]))
		return strings.Join(lines, "\n"), m.styles.muted.Render("Press n to save your first note into "+SanitizeText(space)+", or S to switch Spaces.")
	case !loaded && len(rows) == 0:
		lines = append(lines, "", m.styles.subtle.Render("  Loading Space…"))
		return strings.Join(lines, "\n"), ""
	case len(rows) == 0 && m.brainRuledOutOnly:
		lines = append(lines, "", m.styles.muted.Render("  No Ruled Out cards in "+SanitizeText(space)+" — press r to show all."))
		return strings.Join(lines, "\n"), ""
	case len(rows) == 0:
		lines = append(lines, "", m.styles.muted.Render("  Empty Space — press n to save your first note into "+SanitizeText(space)+"."))
		return strings.Join(lines, "\n"), ""
	}

	labels := make([]string, len(rows))
	for i, r := range rows {
		labels[i] = m.treeRowLabel(r, mainW-2)
	}
	cur := clampInt(m.treeCursor, 0, len(rows)-1)
	lines = append(lines, m.renderListWindow(labels, cur, max(maxHeight-1, 3))...)
	return strings.Join(lines, "\n"), m.renderTreeRowDetail(rows[cur], detailW, maxHeight)
}

func (m Model) treeRowLabel(r treeRow, width int) string {
	indent := strings.Repeat("  ", r.Depth)
	var left, right string
	switch {
	case r.IsDoors:
		left = m.styles.badgeVault.Render("🔑") + " Secret Doors"
		right = fmt.Sprintf("%d", r.Count)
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
		badge := ""
		if isRuledOutRow(r) {
			badge = " " + m.styles.badgeBad.Render("[OUT]")
			if r.Drifted {
				badge += " " + m.styles.badgeWarn.Render("[RE-CHECK]")
			}
		} else if r.Drifted {
			badge = " " + m.styles.badgeWarn.Render("[DRIFTED]")
		} else if r.Unverified {
			badge = " " + m.styles.subtle.Render("[unverified]")
		}
		branch := ""
		if r.Depth > 0 {
			branch = m.styles.subtle.Render("├─ ")
			indent = strings.Repeat("  ", r.Depth-1)
		}
		left = indent + branch + m.zoneGlyph(r.File) + " " + name + badge
		if r.File.UpdatedAt > 0 {
			age := formatAgeShort(time.Since(time.Unix(r.File.UpdatedAt, 0)))
			if r.File.Edits > 1 {
				right = fmt.Sprintf("%de·%s", r.File.Edits, age)
			} else {
				right = age
			}
		}
	}
	avail := max(width-lipgloss.Width(right)-2, 8)
	if lipgloss.Width(left) > avail {
		left = truncateEllipsis(left, avail)
	}
	return left + strings.Repeat(" ", max(width-lipgloss.Width(left)-lipgloss.Width(right)-2, 1)) + m.styles.subtle.Render(right)
}

func (m Model) renderTreeRowDetail(r treeRow, width, maxHeight int) string {
	switch {
	case r.IsDoors:
		return m.renderDoorsDetail(width)
	case r.IsFacts:
		return m.renderFactsDetail(width)
	case r.IsDir:
		lines := []string{
			m.styles.sectionTitle.Render(SanitizeText(r.Path)+"/") + m.styles.subtle.Render(fmt.Sprintf("  ·  %d files", r.Count)),
		}
		lines = append(lines, m.renderEditList(m.editsForPath(r.Path, true), width, 10, "Recent changes")...)
		return strings.Join(lines, "\n")
	case r.IsNoteOnly:
		return m.renderScrollableNoteDetail(r, r.NoteText, width, maxHeight)
	default:
		return m.renderFileDetail(r, width, maxHeight)
	}
}

func (m Model) renderDoorsDetail(width int) string {
	doors := m.doorsForSpace(m.currentSpace())
	lines := []string{
		m.styles.sectionTitle.Render(fmt.Sprintf("Secret Doors (%d)", len(doors))),
		m.styles.muted.Render("Forgotten inline API keys swapped into safe {{NAME}} placeholders (values stay encrypted in RAM/disk)."),
		"",
	}
	for i, d := range doors {
		if i >= 14 {
			lines = append(lines, m.styles.subtle.Render(fmt.Sprintf("+%d more Secret Doors…", len(doors)-14)))
			break
		}
		tag := m.styles.badgeOK.Render("{{ " + SanitizeText(d.Name) + " }}")
		if d.Stale {
			tag += " " + m.styles.badgeWarn.Render("[STALE]")
		}
		meta := SanitizeText(firstNonEmpty(d.Kind, d.GrantMode, "bsecret://"))
		lines = append(lines, "  "+tag+"  "+m.styles.subtle.Render(truncateEllipsis(meta, max(width-24, 12))))
	}
	return strings.Join(lines, "\n")
}

func (m Model) renderFileDetail(r treeRow, width, maxHeight int) string {
	f := r.File
	space := m.currentSpace()
	key := fileKey(space, f.Path)

	if f.Level >= 80 && m.revealKey != key {
		lines := []string{
			m.styles.sectionTitle.Render(truncateEllipsis(SanitizeText(f.Path), max(width-2, 16))),
			m.styles.renderZoneBadge(f.Zone()) + m.styles.subtle.Render(fileMetaLine(f)),
			"",
			m.styles.badgeVault.Render("■ Sealed in Locked Vault"),
			m.styles.muted.Render("Hidden from search, AI chat bots, and Proof Card exports."),
			m.styles.keyHint.Render("Enter") + m.styles.value.Render(" reveal in RAM on this screen only (moving or Esc seals immediately)"),
		}
		lines = append(lines, m.renderEditList(m.editsForPath(f.Path, false), width, 4, "History")...)
		return strings.Join(lines, "\n")
	}

	if f.Level >= 80 && m.revealKey == key {
		if m.revealText == "" {
			return m.styles.subtle.Render("Unsealing in RAM…")
		}
		return m.renderScrollableNoteDetail(r, m.revealText, width, maxHeight)
	}

	if m.fileErr[key] != "" {
		return m.styles.badgeWarn.Render("● " + m.fileErr[key])
	}
	text, ok := m.fileCache[key]
	if !ok {
		return m.styles.subtle.Render("Loading note…")
	}
	return m.renderScrollableNoteDetail(r, text, width, maxHeight)
}

// renderScrollableNoteDetail renders the FULL untruncated Markdown text wrapped to width
// with vertical scrolling (J/K, PgUp/PgDn, Ctrl+u/Ctrl+d), explicit [DRIFTED] banner, and 1-key forget hint.
func (m Model) renderScrollableNoteDetail(r treeRow, rawText string, width, maxHeight int) string {
	f := r.File
	header := []string{
		m.styles.sectionTitle.Render(truncateEllipsis(SanitizeText(firstNonEmpty(f.Path, r.Path, r.Name)), max(width-2, 16))),
		m.styles.renderZoneBadge(f.Zone()) + m.styles.subtle.Render(fileMetaLine(f)),
	}
	if f.Level >= 80 {
		header = append(header, m.styles.badgeWarn.Render("! Revealed in RAM — moving cursor or Esc seals again"))
	}
	if r.Drifted || strings.HasPrefix(strings.TrimSpace(rawText), "[⚠ CODE-DRIFTED:") {
		reason := firstNonEmpty(r.DriftNote, "Cited source file changed since this note was saved.")
		header = append(header, m.styles.badgeWarn.Render("⚠ CODE DRIFTED: "+truncateEllipsis(reason, max(width-18, 16))))
	}
	if r.NoteSeq > 0 {
		header = append(header, m.styles.subtle.Render(fmt.Sprintf("Note #%d · h file history · Backspace forget · y copy", r.NoteSeq)))
	}
	header = append(header, "")

	bodyLines := wrapSanitizedMultiline(stripDriftPrefixOnly(rawText), max(width-1, 24))
	if len(bodyLines) == 0 {
		bodyLines = []string{"(empty note)"}
	}

	var footer []string
	if f.LockedParts > 0 {
		footer = append(footer, "", m.styles.badgeVault.Render(fmt.Sprintf("■ %d sealed [> !LOCK] part(s) inside this file", f.LockedParts)))
	}
	edits := m.editsForPath(f.Path, false)
	footer = append(footer, m.renderEditList(edits, width, 3, "Recent edits")...)

	bodyBudget := max(maxHeight-len(header)-len(footer)-1, 5)
	maxScroll := max(len(bodyLines)-bodyBudget, 0)
	scroll := clampInt(m.readerScroll, 0, maxScroll)
	end := min(scroll+bodyBudget, len(bodyLines))

	renderedBody := make([]string, 0, end-scroll+1)
	for _, ln := range bodyLines[scroll:end] {
		renderedBody = append(renderedBody, m.styles.value.Render(ln))
	}
	if len(bodyLines) > bodyBudget {
		renderedBody = append(renderedBody,
			m.styles.subtle.Render(fmt.Sprintf("── lines %d–%d of %d (J/K or PgUp/PgDn to scroll) ──", scroll+1, end, len(bodyLines))))
	}

	all := append(header, renderedBody...)
	all = append(all, footer...)
	return strings.Join(all, "\n")
}

// wrapSanitizedMultiline strips ANSI/OSC/bidi control sequences line-by-line while preserving
// Markdown paragraphs, headings, and code indentation across multiple lines.
func wrapSanitizedMultiline(raw string, width int) []string {
	w := max(width, 20)
	rawLines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	var out []string
	for _, rl := range rawLines {
		clean := strings.TrimRight(SanitizeInput(rl), " ")
		if clean == "" {
			out = append(out, "")
			continue
		}
		runes := []rune(clean)
		for len(runes) > w {
			cut := w
			for i := w; i > w/2; i-- {
				if runes[i-1] == ' ' {
					cut = i
					break
				}
			}
			out = append(out, strings.TrimRight(string(runes[:cut]), " "))
			runes = runes[cut:]
		}
		out = append(out, string(runes))
	}
	return out
}

func stripDriftPrefixOnly(raw string) string {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "[⚠ CODE-DRIFTED:") {
		if end := strings.IndexByte(s, ']'); end > 0 && end+1 < len(s) {
			return strings.TrimSpace(s[end+1:])
		}
	}
	return raw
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
		out = append(out, m.styles.subtle.Render(fmt.Sprintf("+%d more · press h for commit history", len(edits)-limit)))
	}
	return out
}

func (m Model) renderFactsDetail(width int) string {
	facts := m.factsForSpace(m.currentSpace())
	lines := []string{m.styles.sectionTitle.Render(fmt.Sprintf("Facts (%d)", len(facts))), m.styles.subtle.Render("Structured facts your Rules evaluate"), ""}
	for i := 0; i < min(len(facts), 14); i++ {
		f := facts[i]
		lines = append(lines,
			m.styles.badgeInfo.Render("◆ ")+m.styles.valueStrong.Render(truncateEllipsis(SanitizeText(f.PlainText), max(width-3, 16))),
			"  "+m.styles.renderZoneBadge(f.Zone)+m.styles.subtle.Render(" · "+SanitizeText(f.Domain)),
		)
	}
	if len(facts) > 14 {
		lines = append(lines, m.styles.subtle.Render(fmt.Sprintf("+%d more", len(facts)-14)))
	}
	return strings.Join(lines, "\n")
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

func (m Model) renderSearchColumns(mainW, detailW, maxHeight int) (main, detail string) {
	scope := SanitizeText(m.currentSpace())
	if m.searchAllSpaces {
		scope = "All Spaces"
	}
	title := m.styles.sectionTitle.Render("Search") +
		m.styles.subtle.Render(fmt.Sprintf(" · [%s] · %q", scope, m.searchQuery))
	lines := []string{title}
	switch {
	case m.searchLoading:
		return strings.Join(append(lines, "", m.styles.subtle.Render("  Searching…")), "\n"), ""
	case m.searchErr != "":
		return strings.Join(append(lines, "", m.styles.badgeWarn.Render("● "+m.searchErr)), "\n"), ""
	case len(m.searchResults) == 0:
		hint := "  Nothing found in " + scope + ". Press Tab to search All Spaces or / for new words."
		if m.searchAllSpaces {
			hint = "  Nothing found across any Space. Press / to try other words."
		}
		return strings.Join(append(lines, "", m.styles.muted.Render(hint)), "\n"), ""
	}
	labels := make([]string, len(m.searchResults))
	for i, n := range m.searchResults {
		zone := AccessZoneName(n.Level, n.Class, n.Public)
		preview := cleanNotePreview(n.Text)
		if zone == "Locked Vault" {
			preview = firstNonEmpty(baseNotePath(SanitizeText(n.Path)), "secret") + " (sealed)"
		}
		badge := m.styles.renderZoneBadge(zone)
		if n.IsDrifted() {
			badge = m.styles.badgeWarn.Render("[DRIFTED]")
		}
		prefix := ""
		if m.searchAllSpaces && n.Space != "" {
			prefix = truncateEllipsis(SanitizeText(n.Space), 10) + " "
		}
		labels[i] = fmt.Sprintf("%s%s %s", prefix, badge, truncateEllipsis(preview, max(mainW-len(prefix)-lipgloss.Width(badge)-6, 8)))
	}
	cur := clampInt(m.searchCursor, 0, len(m.searchResults)-1)
	lines = append(lines, m.renderListWindow(labels, cur, max(maxHeight-1, 3))...)

	n := m.searchResults[cur]
	zone := AccessZoneName(n.Level, n.Class, n.Public)
	if zone == "Locked Vault" {
		detail = strings.Join([]string{
			m.styles.sectionTitle.Render(SanitizeText(n.Space)) + "  " + m.styles.renderZoneBadge(zone),
			"",
			m.styles.badgeVault.Render("■ Sealed") + m.styles.muted.Render(" — press Enter to jump to file, then Enter to reveal in RAM"),
		}, "\n")
		return strings.Join(lines, "\n"), detail
	}
	tr := treeRow{
		Name:      firstNonEmpty(baseNotePath(n.Path), fmt.Sprintf("note #%d", n.Seq)),
		Path:      baseNotePath(n.Path),
		NoteSeq:   n.Seq,
		Drifted:   n.IsDrifted(),
		DriftNote: n.DriftReason(),
		File:      SpaceFile{Path: n.Path, Level: n.Level, UpdatedAt: n.UpdatedAt},
	}
	return strings.Join(lines, "\n"), m.renderScrollableNoteDetail(tr, n.Text, detailW, maxHeight)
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
	scope := SanitizeText(m.currentSpace())
	if m.searchAllSpaces {
		scope = "All Spaces"
	}
	bar := m.styles.promptGlyph.Render("/ ") + m.styles.subtle.Render("Search "+scope+" (Tab switches Space/All)…")
	if m.searchActive() {
		bar = m.styles.promptGlyph.Render("/ ") + m.styles.valueStrong.Render(truncateEllipsis(m.searchQuery, 36)) +
			m.styles.subtle.Render(fmt.Sprintf("  ·  %d in %s  ·  Tab toggle All  ·  Backspace forget  ·  Esc clear", len(m.searchResults), scope))
	}
	return m.styles.hairline.Render(strings.Repeat("─", max(width, 10))) + "\n" + bar
}

func shortFileName(p string) string {
	clean := strings.ReplaceAll(strings.TrimSpace(p), "\\", "/")
	if idx := strings.LastIndexByte(clean, '/'); idx >= 0 && idx+1 < len(clean) {
		return clean[idx+1:]
	}
	return clean
}

// cleanNotePreview trims markdown heading markers and separates the [⚠ CODE-DRIFTED] header
// ONLY for compact single-line row text (callers always render an explicit [DRIFTED] badge alongside it).
func cleanNotePreview(raw string) string {
	s := SanitizeText(stripDriftPrefixOnly(raw))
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

func (m Model) selectedBrainCopy() (string, string) {
	switch {
	case m.searchActive():
		if len(m.searchResults) > 0 {
			return "memory note", m.searchResults[clampInt(m.searchCursor, 0, len(m.searchResults)-1)].Text
		}
	case m.brainHistory:
		if e, ok := m.selectedEdit(); ok {
			return "change", e.Message + "\n" + strings.Join(e.Paths, "\n")
		}
	default:
		row, ok := m.selectedTreeRow()
		if !ok || row.IsFacts || row.IsDoors {
			return "", ""
		}
		if row.IsNoteOnly {
			return "memory note", row.NoteText
		}
		key := fileKey(m.currentSpace(), row.Path)
		if row.File.Level >= 80 {
			if m.revealKey == key && m.revealText != "" {
				return "Locked Vault file", m.revealText
			}
			return "path", row.Path
		}
		if text, ok := m.fileCache[key]; ok && !row.IsDir {
			return "file", text
		}
		return "path", row.Path
	}
	return "", ""
}
