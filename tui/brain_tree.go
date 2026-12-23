package tui

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// Brain tab = one GitHub-style repo browser:
//   Spaces (sidebar) │ Files (or History) of the selected Space │ File reader (or Edit diff).
// Search lives in a bar at the bottom (`/`) and temporarily replaces the middle column.

type treeRow struct {
	Depth   int
	Name    string
	Path    string
	IsDir   bool
	Open    bool
	IsFacts bool
	Count   int
	File    SpaceFile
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
	m.treeErr = make(map[string]string)
	m.fileCache = make(map[string]string)
	m.fileErr = make(map[string]string)
	m.diffCache = make(map[string]string)
	if m.openDirs == nil {
		m.openDirs = make(map[string]bool)
	}
	m.treeLoading, m.fileLoading, m.diffLoading = "", "", ""
	m.sealVault()
}

func (m *Model) sealVault() {
	m.revealKey = ""
	m.revealText = ""
}

func fileKey(space, path string) string { return space + "\x00" + path }

func (m Model) selectedSpace() (SpaceItem, bool) {
	if len(m.snap.Spaces) == 0 {
		return SpaceItem{}, false
	}
	return m.snap.Spaces[clampInt(m.cursors[TabBrain], 0, len(m.snap.Spaces)-1)], true
}

func (m Model) selectedSpaceName() string {
	if sp, ok := m.selectedSpace(); ok {
		return sp.Name
	}
	return ""
}

func (m Model) currentTree() (SpaceTree, bool) {
	t, ok := m.spaceTrees[m.selectedSpaceName()]
	return t, ok
}

func (m Model) searchActive() bool {
	return m.searchQuery != "" || m.searchLoading || m.searchErr != ""
}

func (m Model) dirIsOpen(space, dir string, totalFiles int) bool {
	if v, ok := m.openDirs[fileKey(space, dir)]; ok {
		return v
	}
	return totalFiles <= autoOpenFolderLimit
}

// treeRows flattens the selected Space's files into visible Finder rows (folders first).
func (m Model) treeRows() []treeRow {
	space := m.selectedSpaceName()
	tree, ok := m.spaceTrees[space]
	var rows []treeRow
	if facts := m.factsForSpace(space); len(facts) > 0 {
		rows = append(rows, treeRow{Name: "Facts", IsFacts: true, Count: len(facts)})
	}
	if !ok {
		return rows
	}
	root := &dirNode{dirs: map[string]*dirNode{}}
	for _, f := range tree.Files {
		parts := strings.Split(strings.Trim(f.Path, "/"), "/")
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
			rows = append(rows, treeRow{Depth: depth, Name: shortFileName(f.Path), Path: f.Path, File: f})
		}
	}
	walk(root, 0)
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
	rows := m.treeRows()
	if len(rows) == 0 {
		return treeRow{}, false
	}
	return rows[clampInt(m.treeCursor, 0, len(rows)-1)], true
}

func (m Model) selectedEdit() (SpaceEdit, bool) {
	tree, ok := m.currentTree()
	if !ok || len(tree.Edits) == 0 {
		return SpaceEdit{}, false
	}
	return tree.Edits[clampInt(m.historyCursor, 0, len(tree.Edits)-1)], true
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

// ---- async fetches ----

func (m *Model) maybeFetchBrain() tea.Cmd {
	if m.ds == nil || m.activeTab != TabBrain {
		return nil
	}
	sp, ok := m.selectedSpace()
	if !ok || sp.Name == "" {
		return nil
	}
	if _, cached := m.spaceTrees[sp.Name]; !cached {
		if _, failed := m.treeErr[sp.Name]; failed || m.treeLoading == sp.Name {
			return nil
		}
		m.treeLoading = sp.Name
		return m.fetchSpaceTreeCmd(sp.Name, sp.UpdatedAt)
	}
	if m.brainHistory {
		return m.maybeFetchDiff()
	}
	row, ok := m.selectedTreeRow()
	if !ok || row.IsDir || row.IsFacts || row.File.Level >= 80 {
		return nil
	}
	key := fileKey(sp.Name, row.Path)
	if _, done := m.fileCache[key]; done || m.fileLoading == key {
		return nil
	}
	if _, failed := m.fileErr[key]; failed {
		return nil
	}
	m.fileLoading = key
	return m.fetchSpaceFileCmd(sp.Name, row.File, false)
}

func (m *Model) maybeFetchDiff() tea.Cmd {
	e, ok := m.selectedEdit()
	if !ok || e.CommitHash == "" {
		return nil
	}
	key := fileKey(m.selectedSpaceName(), e.CommitHash)
	if _, done := m.diffCache[key]; done || m.diffLoading == key {
		return nil
	}
	m.diffLoading = key
	ds, ctx, space := m.ds, m.ctx, m.selectedSpaceName()
	return func() tea.Msg {
		dCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
		defer cancel()
		entries, err := ds.DiffSpace(dCtx, space, e.FromCommit, e.CommitHash)
		return spaceDiffMsg{key: key, text: formatEditDiff(entries), err: err}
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
		m.treeErr[msg.space] = FriendlyEngineError(msg.err, "Brain")
		return m, nil
	}
	tree := msg.tree
	tree.stamp = msg.stamp
	m.spaceTrees[msg.space] = tree
	delete(m.treeErr, msg.space)
	if m.pendingFocusPath != "" && msg.space == m.selectedSpaceName() {
		for i, r := range m.treeRows() {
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
		m.fileErr[msg.key] = FriendlyEngineError(msg.err, "Brain")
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
		m.diffCache[msg.key] = "Could not load changes: " + FriendlyEngineError(msg.err, "Brain")
		return m, nil
	}
	m.diffCache[msg.key] = msg.text
	return m, nil
}

func friendlyVaultError(err error) string {
	low := strings.ToLower(err.Error())
	if strings.Contains(low, "decrypt") {
		return "it was sealed with a different wallet key than the one this Brain runs on"
	}
	return FriendlyEngineError(err, "Brain")
}

// invalidateStaleSpaceTree drops the cached tree of the selected Space when it changed on disk.
func (m *Model) invalidateStaleSpaceTree() {
	sp, ok := m.selectedSpace()
	if !ok {
		return
	}
	if t, cached := m.spaceTrees[sp.Name]; cached && t.stamp != sp.UpdatedAt {
		delete(m.spaceTrees, sp.Name)
		prefix := sp.Name + "\x00"
		for k := range m.fileCache {
			if strings.HasPrefix(k, prefix) {
				delete(m.fileCache, k)
			}
		}
	}
}

func formatEditDiff(entries []SpaceDiffEntry) string {
	var b strings.Builder
	for _, e := range entries {
		if strings.Contains(e.Path, "#") {
			continue // derived section index entries duplicate the parent file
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

// handleBrainKey owns navigation inside the Brain tab; unhandled keys fall through to global keys.
func (m Model) handleBrainKey(keyStr string) (tea.Model, tea.Cmd, bool) {
	switch keyStr {
	case "up", "k":
		m.moveBrainCursor(-1)
		return m, m.maybeFetchBrain(), true
	case "down", "j":
		m.moveBrainCursor(1)
		return m, m.maybeFetchBrain(), true
	case "left":
		m.brainLeft()
		return m, m.maybeFetchBrain(), true
	case "right", "l":
		m.brainRight()
		return m, m.maybeFetchBrain(), true
	case "h":
		if m.searchActive() {
			return m, nil, true
		}
		m.brainHistory = !m.brainHistory
		m.sealVault()
		m.paneFocus = focusMain
		return m, m.maybeFetchBrain(), true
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
}

func (m *Model) moveBrainCursor(delta int) {
	m.sealVault()
	if m.paneFocus == focusSidebar {
		if n := len(m.snap.Spaces); n > 0 {
			m.cursors[TabBrain] = clampInt(m.cursors[TabBrain]+delta, 0, n-1)
		}
		m.treeCursor, m.historyCursor = 0, 0
		m.invalidateStaleSpaceTree()
		return
	}
	switch {
	case m.searchActive():
		if n := len(m.searchResults); n > 0 {
			m.searchCursor = clampInt(m.searchCursor+delta, 0, n-1)
		}
	case m.brainHistory:
		if t, ok := m.currentTree(); ok && len(t.Edits) > 0 {
			m.historyCursor = clampInt(m.historyCursor+delta, 0, len(t.Edits)-1)
		}
	default:
		if n := len(m.treeRows()); n > 0 {
			m.treeCursor = clampInt(m.treeCursor+delta, 0, n-1)
		}
	}
}

func (m *Model) brainLeft() {
	m.sealVault()
	if m.paneFocus == focusSidebar {
		return
	}
	if !m.brainHistory && !m.searchActive() {
		if row, ok := m.selectedTreeRow(); ok {
			if row.IsDir && row.Open {
				m.openDirs[fileKey(m.selectedSpaceName(), row.Path)] = false
				return
			}
			if row.Depth > 0 {
				parent := row.Path[:max(strings.LastIndex(row.Path, "/"), 0)]
				for i, r := range m.treeRows() {
					if r.IsDir && r.Path == parent {
						m.treeCursor = i
						return
					}
				}
			}
		}
	}
	m.paneFocus = focusSidebar
}

func (m *Model) brainRight() {
	if m.paneFocus == focusSidebar {
		m.paneFocus = focusMain
		return
	}
	if row, ok := m.selectedTreeRow(); ok && !m.brainHistory && !m.searchActive() && row.IsDir && !row.Open {
		m.openDirs[fileKey(m.selectedSpaceName(), row.Path)] = true
	}
}

func (m Model) brainEnter() (tea.Model, tea.Cmd, bool) {
	if m.paneFocus == focusSidebar {
		m.paneFocus = focusMain
		return m, m.maybeFetchBrain(), true
	}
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
	switch {
	case row.IsDir:
		m.openDirs[fileKey(m.selectedSpaceName(), row.Path)] = !row.Open
		return m, nil, true
	case row.File.Level >= 80:
		key := fileKey(m.selectedSpaceName(), row.Path)
		if m.revealKey == key {
			m.sealVault()
			return m, nil, true
		}
		m.revealKey, m.revealText = key, ""
		return m, m.fetchSpaceFileCmd(m.selectedSpaceName(), row.File, true), true
	default:
		m.expanded = !m.expanded
		return m, nil, true
	}
}

// openSearchResult jumps from a bottom-bar search hit to its Space and file in the tree.
func (m *Model) openSearchResult() {
	if len(m.searchResults) == 0 {
		return
	}
	hit := m.searchResults[clampInt(m.searchCursor, 0, len(m.searchResults)-1)]
	for i, sp := range m.snap.Spaces {
		if sp.Name == hit.Space {
			m.cursors[TabBrain] = i
			break
		}
	}
	m.clearSearch()
	m.brainHistory = false
	m.paneFocus = focusMain
	m.treeCursor = 0
	target := hit.Path
	if i := strings.IndexByte(target, '#'); i > 0 {
		target = target[:i]
	}
	if target == "" {
		return
	}
	parts := strings.Split(target, "/")
	for i := 1; i < len(parts); i++ {
		m.openDirs[fileKey(hit.Space, strings.Join(parts[:i], "/"))] = true
	}
	for i, r := range m.treeRows() {
		if !r.IsDir && r.Path == target {
			m.treeCursor = i
			return
		}
	}
	m.pendingFocusPath = target
}
