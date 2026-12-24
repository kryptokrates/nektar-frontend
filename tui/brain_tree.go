package tui

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// Memory view = flat 2-pane browser auto-pinned to the active project Space (zero 3rd Spaces sidebar):
//   Notes, Files & Secret Doors │ Full Scrollable Markdown Reader + inline recent edits.

type treeRow struct {
	Depth      int
	Name       string
	Path       string
	IsDir      bool
	Open       bool
	IsDoors    bool
	IsFacts    bool
	IsNoteOnly bool
	Count      int
	NoteSeq    int64
	Drifted    bool
	Unverified bool
	DriftNote  string
	NoteText   string
	File       SpaceFile
}

type dirNode struct {
	name  string
	path  string
	dirs  map[string]*dirNode
	files []SpaceFile
}

const autoOpenFolderLimit = 30

func (m *Model) resetBrainCaches() {
	m.spaceTrees = make(map[string]SpaceTree)
	m.spaceNotes = make(map[string][]RecallNote)
	m.treeErr = make(map[string]string)
	m.fileCache = make(map[string]string)
	m.fileErr = make(map[string]string)
	m.diffCache = make(map[string]string)
	m.diffEntries = make(map[string][]SpaceDiffEntry)
	if m.openDirs == nil {
		m.openDirs = make(map[string]bool)
	}
	m.treeLoading, m.notesLoading, m.fileLoading, m.diffLoading = "", "", "", ""
	m.readerScroll = 0
	m.sealVault()
}

func (m *Model) sealVault() {
	m.revealKey = ""
	m.revealText = ""
}

func fileKey(space, path string) string { return space + "\x00" + path }

func (m Model) currentTree() (SpaceTree, bool) {
	t, ok := m.spaceTrees[m.currentSpace()]
	return t, ok
}

func (m Model) searchActive() bool {
	return m.searchQuery != "" || m.searchLoading || m.searchErr != ""
}

func (m Model) doorsForSpace(space string) []DoorHandleItem {
	want := normalizeSpaceKey(space)
	var out []DoorHandleItem
	for _, d := range m.snap.Doors {
		if d.Space == "brain" || normalizeSpaceKey(d.Space) == want {
			out = append(out, d)
		}
	}
	return out
}

func (m Model) dirIsOpen(space, dir string, totalFiles int) bool {
	if v, ok := m.openDirs[fileKey(space, dir)]; ok {
		return v
	}
	return totalFiles <= autoOpenFolderLimit
}

// brainRows builds the active Space's unified left-pane list:
// Secret Doors + Facts headers (when present), file/folder tree annotated with live drift & seqs,
// plus any pathless notes so every saved note can be read, drift-checked, and forgotten in 1 key.
func (m Model) brainRows() []treeRow {
	space := m.currentSpace()
	var rows []treeRow

	if doors := m.doorsForSpace(space); len(doors) > 0 {
		rows = append(rows, treeRow{Name: "Secret Doors", IsDoors: true, Count: len(doors)})
	}
	if facts := m.factsForSpace(space); len(facts) > 0 {
		rows = append(rows, treeRow{Name: "Facts", IsFacts: true, Count: len(facts)})
	}

	notes := m.spaceNotes[space]
	noteByPath := make(map[string]RecallNote, len(notes))
	var orphanNotes []RecallNote
	for _, n := range notes {
		bp := strings.Trim(baseNotePath(strings.TrimSpace(n.Path)), "/")
		if bp == "" {
			orphanNotes = append(orphanNotes, n)
			continue
		}
		if prev, exists := noteByPath[bp]; !exists || n.IsDrifted() || n.Seq > prev.Seq {
			noteByPath[bp] = n
		}
	}

	tree, ok := m.spaceTrees[space]
	seenPaths := make(map[string]bool)
	if ok && len(tree.Files) > 0 {
		root := &dirNode{dirs: map[string]*dirNode{}}
		for _, f := range tree.Files {
			cleanPath := strings.Trim(f.Path, "/")
			seenPaths[cleanPath] = true
			parts := strings.Split(cleanPath, "/")
			cur := root
			for i := 0; i < len(parts)-1; i++ {
				next, exists := cur.dirs[parts[i]]
				if !exists {
					next = &dirNode{name: parts[i], path: strings.Join(parts[:i+1], "/"), dirs: map[string]*dirNode{}}
					cur.dirs[parts[i]] = next
				}
				cur = next
			}
			cur.files = append(cur.files, f)
		}
		total := len(tree.Files)
		var walk func(n *dirNode, depth int)
		walk = func(n *dirNode, depth int) {
			names := make([]string, 0, len(n.dirs))
			for k := range n.dirs {
				names = append(names, k)
			}
			sort.Strings(names)
			for _, k := range names {
				d := n.dirs[k]
				open := m.dirIsOpen(space, d.path, total)
				rows = append(rows, treeRow{Depth: depth, Name: d.name, Path: d.path, IsDir: true, Open: open, Count: countDirFiles(d)})
				if open {
					walk(d, depth+1)
				}
			}
			sort.Slice(n.files, func(i, j int) bool { return n.files[i].Path < n.files[j].Path })
			for _, f := range n.files {
				cleanPath := strings.Trim(f.Path, "/")
				tr := treeRow{Depth: depth, Name: shortFileName(f.Path), Path: f.Path, File: f}
				if meta, hasMeta := noteByPath[cleanPath]; hasMeta {
					tr.NoteSeq = meta.Seq
					tr.Drifted = meta.IsDrifted()
					tr.Unverified = meta.IsUnverified()
					tr.DriftNote = meta.DriftReason()
					tr.NoteText = meta.Text
				}
				rows = append(rows, tr)
			}
		}
		walk(root, 0)
	}

	// Include any pathless or unmaterialized notes (e.g. quick `n` notes) so nothing hides.
	for bp, n := range noteByPath {
		if !seenPaths[bp] {
			orphanNotes = append(orphanNotes, n)
		}
	}
	sort.Slice(orphanNotes, func(i, j int) bool { return orphanNotes[i].Seq > orphanNotes[j].Seq })
	for _, n := range orphanNotes {
		lbl := firstNonEmpty(shortFileName(baseNotePath(n.Path)), fmt.Sprintf("note #%d", n.Seq))
		rows = append(rows, treeRow{
			Name:       lbl,
			Path:       firstNonEmpty(baseNotePath(n.Path), fmt.Sprintf("note-%d.md", n.Seq)),
			IsNoteOnly: true,
			NoteSeq:    n.Seq,
			Drifted:    n.IsDrifted(),
			Unverified: n.IsUnverified(),
			DriftNote:  n.DriftReason(),
			NoteText:   n.Text,
			File:       SpaceFile{Path: n.Path, Level: n.Level, UpdatedAt: n.UpdatedAt},
		})
	}
	if m.brainRuledOutOnly {
		return filterRuledOutRows(rows)
	}
	return rows
}

func countDirFiles(d *dirNode) int {
	n := len(d.files)
	for _, sub := range d.dirs {
		n += countDirFiles(sub)
	}
	return n
}

func (m Model) selectedTreeRow() (treeRow, bool) {
	rows := m.brainRows()
	if len(rows) == 0 {
		return treeRow{}, false
	}
	return rows[clampInt(m.treeCursor, 0, len(rows)-1)], true
}

func (m Model) visibleHistoryEdits() []SpaceEdit {
	tree, ok := m.currentTree()
	if !ok {
		return nil
	}
	if m.historyPath != "" {
		return m.editsForPath(m.historyPath, m.historyPathIsDir)
	}
	return tree.Edits
}

func (m Model) selectedEdit() (SpaceEdit, bool) {
	edits := m.visibleHistoryEdits()
	if len(edits) == 0 {
		return SpaceEdit{}, false
	}
	return edits[clampInt(m.historyCursor, 0, len(edits)-1)], true
}

func (m Model) editsForPath(path string, isDir bool) []SpaceEdit {
	tree, ok := m.currentTree()
	if !ok {
		return nil
	}
	var out []SpaceEdit
	for _, e := range tree.Edits {
		for _, p := range e.Paths {
			if p == path || (isDir && strings.HasPrefix(p, path+"/")) {
				out = append(out, e)
				break
			}
		}
	}
	return out
}

func (m Model) selectedForgettableNote() (forgetTarget, bool) {
	if m.activeTab == TabNow {
		if row, ok := m.selectedNowRow(); ok && row.NoteSeq > 0 && row.Space != "" {
			return forgetTarget{
				Space: row.Space,
				Seq:   row.NoteSeq,
				Label: fmt.Sprintf("%s #%d", row.Space, row.NoteSeq),
			}, true
		}
		return forgetTarget{}, false
	}
	if m.activeTab != TabBrain {
		return forgetTarget{}, false
	}
	if m.searchActive() && len(m.searchResults) > 0 {
		hit := m.searchResults[clampInt(m.searchCursor, 0, len(m.searchResults)-1)]
		if hit.Seq > 0 {
			sp := firstNonEmpty(hit.Space, m.currentSpace())
			return forgetTarget{
				Space: sp,
				Seq:   hit.Seq,
				Label: fmt.Sprintf("%s #%d (%s)", sp, hit.Seq, firstNonEmpty(shortFileName(baseNotePath(hit.Path)), "note")),
			}, true
		}
	}
	if row, ok := m.selectedTreeRow(); ok && row.NoteSeq > 0 {
		sp := m.currentSpace()
		return forgetTarget{
			Space: sp,
			Seq:   row.NoteSeq,
			Label: fmt.Sprintf("%s #%d (%s)", sp, row.NoteSeq, row.Name),
		}, true
	}
	return forgetTarget{}, false
}

// ---- async fetches ----

func (m *Model) maybeFetchBrain() tea.Cmd {
	if m.ds == nil || m.activeTab != TabBrain || !m.snap.BrainEngine.Online {
		return nil
	}
	space := m.currentSpace()
	if space == "" {
		return nil
	}
	var cmds []tea.Cmd

	if _, loadedNotes := m.spaceNotes[space]; !loadedNotes && m.notesLoading != space {
		m.notesLoading = space
		cmds = append(cmds, m.fetchSpaceNotesCmd(space))
	}

	var stamp int64
	for _, sp := range m.snap.Spaces {
		if normalizeSpaceKey(sp.Name) == normalizeSpaceKey(space) {
			stamp = sp.UpdatedAt
			break
		}
	}

	if _, cached := m.spaceTrees[space]; !cached {
		if _, failed := m.treeErr[space]; !failed && m.treeLoading != space {
			m.treeLoading = space
			cmds = append(cmds, m.fetchSpaceTreeCmd(space, stamp))
		}
		return tea.Batch(cmds...)
	}

	if m.brainHistory {
		if diffCmd := m.maybeFetchDiff(); diffCmd != nil {
			cmds = append(cmds, diffCmd)
		}
		return tea.Batch(cmds...)
	}

	row, ok := m.selectedTreeRow()
	if !ok || row.IsDir || row.IsDoors || row.IsFacts || row.IsNoteOnly || row.File.Level >= 80 {
		return tea.Batch(cmds...)
	}
	key := fileKey(space, row.Path)
	if _, done := m.fileCache[key]; !done && m.fileLoading != key {
		if _, failed := m.fileErr[key]; !failed {
			m.fileLoading = key
			cmds = append(cmds, m.fetchSpaceFileCmd(space, row.File, false))
		}
	}
	return tea.Batch(cmds...)
}

func (m Model) fetchSpaceNotesCmd(space string) tea.Cmd {
	ds, ctx := m.ds, m.ctx
	return func() tea.Msg {
		nCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		notes, err := ds.ListSpaceNotes(nCtx, space, 60)
		return spaceNotesMsg{space: space, notes: notes, err: err}
	}
}

func (m Model) handleSpaceNotes(msg spaceNotesMsg) (tea.Model, tea.Cmd) {
	if m.notesLoading == msg.space {
		m.notesLoading = ""
	}
	if msg.err == nil {
		m.spaceNotes[msg.space] = msg.notes
	} else if _, exists := m.spaceNotes[msg.space]; !exists {
		m.spaceNotes[msg.space] = nil
	}
	return m, nil
}

func (m *Model) maybeFetchDiff() tea.Cmd {
	e, ok := m.selectedEdit()
	if !ok || e.CommitHash == "" {
		return nil
	}
	space := m.currentSpace()
	key := fileKey(space, e.CommitHash)
	if _, done := m.diffCache[key]; done || m.diffLoading == key {
		return nil
	}
	m.diffLoading = key
	ds, ctx := m.ds, m.ctx
	return func() tea.Msg {
		dCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
		defer cancel()
		entries, err := ds.DiffSpace(dCtx, space, e.FromCommit, e.CommitHash)
		return spaceDiffMsg{key: key, text: formatEditDiff(entries), entries: visibleDiffEntries(entries), err: err}
	}
}

func (m Model) fetchSpaceTreeCmd(space string, stamp int64) tea.Cmd {
	ds, ctx := m.ds, m.ctx
	return func() tea.Msg {
		tCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		tree, err := ds.ListSpaceTree(tCtx, space)
		return spaceTreeMsg{space: space, stamp: stamp, tree: tree, err: err}
	}
}

func (m Model) fetchSpaceFileCmd(space string, f SpaceFile, reveal bool) tea.Cmd {
	ds, ctx := m.ds, m.ctx
	key := fileKey(space, f.Path)
	return func() tea.Msg {
		fCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		text, err := ds.ReadSpaceFile(fCtx, space, f, reveal)
		return spaceFileMsg{key: key, text: text, reveal: reveal, err: err}
	}
}

func (m Model) handleSpaceTree(msg spaceTreeMsg) (tea.Model, tea.Cmd) {
	if m.treeLoading == msg.space {
		m.treeLoading = ""
	}
	if msg.err != nil {
		m.treeErr[msg.space] = FriendlyEngineError(msg.err, "Memory")
		return m, nil
	}
	tree := msg.tree
	tree.stamp = msg.stamp
	m.spaceTrees[msg.space] = tree
	delete(m.treeErr, msg.space)
	if m.pendingFocusPath != "" && normalizeSpaceKey(msg.space) == normalizeSpaceKey(m.currentSpace()) {
		for i, r := range m.brainRows() {
			if !r.IsDir && r.Path == m.pendingFocusPath {
				m.treeCursor = i
				break
			}
		}
		m.pendingFocusPath = ""
	}
	return m, m.maybeFetchBrain()
}

func (m Model) handleSpaceFile(msg spaceFileMsg) (tea.Model, tea.Cmd) {
	if m.fileLoading == msg.key {
		m.fileLoading = ""
	}
	if msg.reveal {
		if msg.err != nil {
			m.sealVault()
			m.setToast("Could not open Locked Vault file: "+friendlyVaultError(msg.err), true)
			return m, nil
		}
		if m.revealKey == msg.key {
			m.revealText = msg.text
		}
		return m, nil
	}
	if msg.err != nil {
		m.fileErr[msg.key] = FriendlyEngineError(msg.err, "Memory")
		return m, nil
	}
	m.fileCache[msg.key] = msg.text
	return m, nil
}

func (m Model) handleSpaceDiff(msg spaceDiffMsg) (tea.Model, tea.Cmd) {
	if m.diffLoading == msg.key {
		m.diffLoading = ""
	}
	if msg.err != nil {
		m.diffCache[msg.key] = "Could not load changes: " + FriendlyEngineError(msg.err, "Memory")
		return m, nil
	}
	m.diffCache[msg.key] = msg.text
	m.diffEntries[msg.key] = msg.entries
	return m, nil
}

func friendlyVaultError(err error) string {
	low := strings.ToLower(err.Error())
	if strings.Contains(low, "decrypt") {
		return "sealed with a different master key than this Memory runs on"
	}
	return FriendlyEngineError(err, "Memory")
}

func (m *Model) invalidateStaleSpaceTree() {
	cur := m.currentSpace()
	for _, sp := range m.snap.Spaces {
		if normalizeSpaceKey(sp.Name) != normalizeSpaceKey(cur) {
			continue
		}
		if t, cached := m.spaceTrees[sp.Name]; cached && t.stamp != sp.UpdatedAt {
			delete(m.spaceTrees, sp.Name)
			delete(m.spaceNotes, sp.Name)
			prefix := sp.Name + "\x00"
			for k := range m.fileCache {
				if strings.HasPrefix(k, prefix) {
					delete(m.fileCache, k)
				}
			}
		}
		return
	}
}

func formatEditDiff(entries []SpaceDiffEntry) string {
	var b strings.Builder
	for _, e := range entries {
		if strings.Contains(e.Path, "#") {
			continue
		}
		fmt.Fprintf(&b, "%s %s\n", diffStatusGlyph(e.Status), e.Path)
		for _, ln := range strings.Split(strings.TrimRight(e.DiffText, "\n"), "\n") {
			switch {
			case ln == "", strings.HasPrefix(ln, "--- "), strings.HasPrefix(ln, "+++ "):
				continue
			case strings.Contains(ln, "[locked"):
				b.WriteString("  ■ Locked Vault change (sealed)\n")
			default:
				b.WriteString("  " + ln + "\n")
			}
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

func diffStatusGlyph(status string) string {
	switch status {
	case "added":
		return "+"
	case "deleted", "removed":
		return "−"
	default:
		return "✎"
	}
}

// ---- keys ----

func (m Model) handleBrainKey(keyStr string) (tea.Model, tea.Cmd, bool) {
	switch keyStr {
	case "up", "k":
		m.moveBrainCursor(-1)
		return m, m.maybeFetchBrain(), true
	case "down", "j":
		m.moveBrainCursor(1)
		return m, m.maybeFetchBrain(), true
	case "J", "pgdown", "ctrl+d":
		m.readerScroll += 8
		return m, nil, true
	case "K", "pgup", "ctrl+u":
		m.readerScroll = max(m.readerScroll-8, 0)
		return m, nil, true
	case "left":
		m.brainCollapseFolder()
		return m, nil, true
	case "right", "l":
		m.brainExpandFolder()
		return m, nil, true
	case "tab":
		if m.searchActive() {
			m.searchAllSpaces = !m.searchAllSpaces
			scope := m.currentSpace()
			if m.searchAllSpaces {
				scope = ""
			}
			m.searchLoading = true
			return m, m.recallCmd(m.searchQuery, scope), true
		}
		return m, nil, false
	case "r":
		if m.searchActive() || m.brainHistory {
			return m, nil, false
		}
		m.brainRuledOutOnly = !m.brainRuledOutOnly
		m.treeCursor, m.readerScroll = 0, 0
		m.sealVault()
		return m, nil, true
	case "h":
		if m.searchActive() {
			return m, nil, true
		}
		if !m.brainHistory {
			m.brainHistory = true
			m.historyCursor = 0
			m.historyPath, m.historyPathIsDir = "", false
			if row, ok := m.selectedTreeRow(); ok && !row.IsDoors && !row.IsFacts && row.Path != "" {
				m.historyPath, m.historyPathIsDir = row.Path, row.IsDir
			}
		} else {
			m.brainHistory = false
		}
		m.readerScroll = 0
		m.sealVault()
		return m, m.maybeFetchBrain(), true
	case "f":
		if m.brainHistory {
			if m.historyPath != "" {
				m.historyPath, m.historyPathIsDir = "", false
			} else if row, ok := m.selectedTreeRow(); ok && !row.IsDoors && !row.IsFacts && row.Path != "" {
				m.historyPath, m.historyPathIsDir = row.Path, row.IsDir
			}
			m.historyCursor = 0
			m.readerScroll = 0
			return m, m.maybeFetchBrain(), true
		}
		return m, nil, false
	case "backspace", "x":
		if len(m.snap.Escalations) > 0 && keyStr == "x" {
			return m, nil, false
		}
		next, cmd := m.promptForgetSelected()
		return next, cmd, true
	case "enter", "space", " ":
		return m.brainEnter()
	case "esc":
		switch {
		case m.revealKey != "":
			m.sealVault()
		case m.searchActive():
			m.clearSearch()
		case m.brainHistory:
			m.brainHistory = false
			m.readerScroll = 0
		default:
			return m, nil, false
		}
		m.escArmed = false
		return m, m.maybeFetchBrain(), true
	}
	return m, nil, false
}

func (m *Model) clearSearch() {
	m.searchQuery, m.searchErr = "", ""
	m.searchResults = nil
	m.searchLoading = false
	m.searchCursor = 0
	m.readerScroll = 0
}

func (m *Model) moveBrainCursor(delta int) {
	m.sealVault()
	m.readerScroll = 0
	switch {
	case m.searchActive():
		if n := len(m.searchResults); n > 0 {
			m.searchCursor = clampInt(m.searchCursor+delta, 0, n-1)
		}
	case m.brainHistory:
		if edits := m.visibleHistoryEdits(); len(edits) > 0 {
			m.historyCursor = clampInt(m.historyCursor+delta, 0, len(edits)-1)
		}
	default:
		if n := len(m.brainRows()); n > 0 {
			m.treeCursor = clampInt(m.treeCursor+delta, 0, n-1)
		}
	}
}

func (m *Model) brainCollapseFolder() {
	m.sealVault()
	if m.brainHistory || m.searchActive() {
		return
	}
	row, ok := m.selectedTreeRow()
	if !ok {
		return
	}
	space := m.currentSpace()
	if row.IsDir && row.Open {
		m.openDirs[fileKey(space, row.Path)] = false
		return
	}
	if row.Depth > 0 {
		parent := row.Path[:max(strings.LastIndex(row.Path, "/"), 0)]
		for i, r := range m.brainRows() {
			if r.IsDir && r.Path == parent {
				m.treeCursor = i
				return
			}
		}
	}
}

func (m *Model) brainExpandFolder() {
	if row, ok := m.selectedTreeRow(); ok && !m.brainHistory && !m.searchActive() && row.IsDir && !row.Open {
		m.openDirs[fileKey(m.currentSpace(), row.Path)] = true
	}
}

func (m Model) brainEnter() (tea.Model, tea.Cmd, bool) {
	if m.searchActive() {
		m.openSearchResult()
		return m, m.maybeFetchBrain(), true
	}
	if m.brainHistory {
		return m, m.maybeFetchBrain(), true
	}
	row, ok := m.selectedTreeRow()
	if !ok {
		return m, nil, true
	}
	space := m.currentSpace()
	switch {
	case row.IsDir:
		m.openDirs[fileKey(space, row.Path)] = !row.Open
		return m, nil, true
	case row.File.Level >= 80 && !row.IsNoteOnly:
		key := fileKey(space, row.Path)
		if m.revealKey == key {
			m.sealVault()
			return m, nil, true
		}
		m.revealKey, m.revealText = key, ""
		return m, m.fetchSpaceFileCmd(space, row.File, true), true
	default:
		return m, nil, true
	}
}

func (m *Model) openSearchResult() {
	if len(m.searchResults) == 0 {
		return
	}
	hit := m.searchResults[clampInt(m.searchCursor, 0, len(m.searchResults)-1)]
	if hit.Space != "" {
		m.selectSpace(hit.Space)
	}
	m.clearSearch()
	m.brainHistory = false
	m.treeCursor = 0
	target := baseNotePath(hit.Path)
	if target == "" {
		return
	}
	parts := strings.Split(target, "/")
	for i := 1; i < len(parts); i++ {
		m.openDirs[fileKey(m.currentSpace(), strings.Join(parts[:i], "/"))] = true
	}
	for i, r := range m.brainRows() {
		if !r.IsDir && r.Path == target {
			m.treeCursor = i
			return
		}
	}
	m.pendingFocusPath = target
}
