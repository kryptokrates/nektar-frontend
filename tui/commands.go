package tui

import (
	"slices"
	"strings"
)

// SlashCommand defines one discoverable entry in the on-demand `:` command palette.
type SlashCommand struct {
	Name        string
	Aliases     []string
	Usage       string
	Description string
}

// builtinSlashCommands is the single canonical command registry powering the `:` palette
// for the pure Memory & Rules 3-view cockpit (zero crypto/wallet/sell commands).
var builtinSlashCommands = []SlashCommand{
	{Name: "now", Aliases: []string{"home", "pulse", "activity"}, Usage: ":now", Description: "Live cross-agent stream, Needs You queue & Agent pulse (1)"},
	{Name: "brain", Aliases: []string{"memory", "notes", "files"}, Usage: ":brain", Description: "Scrollable Space notes, drift badges & Secret Doors (2)"},
	{Name: "rules", Aliases: []string{"shield", "packs"}, Usage: ":rules", Description: "1-click Safety Packs, active Rules & live tester (3)"},
	{Name: "space", Aliases: []string{"spaces", "switch"}, Usage: ":space [name]", Description: "Switch active project Space (or press S)"},
	{Name: "remember", Aliases: []string{"save", "note"}, Usage: ":remember <text>", Description: "Save a private note into active Space (or press n)"},
	{Name: "forget", Aliases: []string{"delete", "rm"}, Usage: ":forget", Description: "Forget selected note from active recall (or Backspace)"},
	{Name: "undo", Aliases: []string{"rewind"}, Usage: ":undo", Description: "Revert recent auto-save inside 5-min window (or press u)"},
	{Name: "handoff", Aliases: []string{"copy"}, Usage: ":handoff", Description: "Copy secret-safe agent handoff packet for active Space (c)"},
	{Name: "proof", Aliases: []string{"share", "preview", "pr"}, Usage: ":proof", Description: "Preview Shared vs. Private & export Proof Card (or press p)"},
	{Name: "export", Aliases: []string{"materialize", "md"}, Usage: ":export [dir]", Description: "Plain-Markdown exit: export active Space to readable .md files"},
	{Name: "verify", Aliases: []string{"check"}, Usage: ":verify <nektarr1...>", Description: "Verify any nektarr1.* receipt token 100% offline (or /)"},
	{Name: "test", Aliases: []string{"dryrun", "sim"}, Usage: ":test <cmd|query>", Description: "Dry-run a command or query against Rules (or press t)"},
	{Name: "protect", Aliases: []string{"arm"}, Usage: ":protect [pack]", Description: "Arm local safety pack & sync IDE hooks"},
	{Name: "mangle", Usage: ":mangle", Description: "Toggle plain-English vs. raw Mangle clauses (or press m)"},
	{Name: "freeze", Usage: ":freeze [path]", Description: "Lock AI edits to a folder path"},
	{Name: "unfreeze", Usage: ":unfreeze", Description: "Clear active folder edit freeze"},
	{Name: "offline", Usage: ":offline", Description: "Strict local-only mode — cut all Hub network traffic"},
	{Name: "online", Usage: ":online", Description: "Resume free 32-byte Hub timestamping"},
	{Name: "doctor", Aliases: []string{"health", "agents"}, Usage: ":doctor", Description: "Open merged Memory + Rules Doctor & Sync check (or press d)"},
	{Name: "sync", Usage: ":sync", Description: "Trigger immediate E2E-encrypted device sync"},
	{Name: "backup", Usage: ":backup", Description: "Create encrypted local SQLite backup now"},
	{Name: "kill", Usage: ":kill", Description: "Toggle emergency Kill Switch (with confirmation)"},
	{Name: "up", Aliases: []string{"start"}, Usage: ":up", Description: "Start local background Memory & Rules engines (or press s)"},
	{Name: "inline", Aliases: []string{"tui"}, Usage: ":inline", Description: "Toggle Fullscreen Alt-Screen <-> Inline scrollback (i)"},
	{Name: "refresh", Aliases: []string{"r"}, Usage: ":refresh", Description: "Refresh all live data now (or press r)"},
	{Name: "help", Aliases: []string{"?"}, Usage: ":help", Description: "Show keyboard shortcuts (or press ?)"},
	{Name: "quit", Aliases: []string{"exit", "q"}, Usage: ":quit", Description: "Exit nektar (or press q)"},
}

type scoredSlashCmd struct {
	cmd   SlashCommand
	score int
}

// MatchSlashCommands returns commands ranked by prefix, substring, alias, and fuzzy subsequence match.
func MatchSlashCommands(rawPrefix string) []SlashCommand {
	q := strings.ToLower(strings.TrimSpace(strings.TrimLeft(rawPrefix, ":/")))
	if q == "" {
		return slices.Clone(builtinSlashCommands)
	}
	if head, _, ok := strings.Cut(q, " "); ok {
		q = head
	}
	var scored []scoredSlashCmd
	for _, cmd := range builtinSlashCommands {
		if sc := scoreSlashCommand(cmd, q); sc > 0 {
			scored = append(scored, scoredSlashCmd{cmd: cmd, score: sc})
		}
	}
	slices.SortStableFunc(scored, func(a, b scoredSlashCmd) int {
		if a.score != b.score {
			if a.score > b.score {
				return -1
			}
			return 1
		}
		return strings.Compare(a.cmd.Name, b.cmd.Name)
	})
	out := make([]SlashCommand, 0, len(scored))
	for _, s := range scored {
		out = append(out, s.cmd)
	}
	return out
}

func scoreSlashCommand(cmd SlashCommand, q string) int {
	name := strings.ToLower(cmd.Name)
	if name == q {
		return 100
	}
	if strings.HasPrefix(name, q) {
		return 85
	}
	for _, alias := range cmd.Aliases {
		al := strings.ToLower(alias)
		if al == q {
			return 80
		}
		if strings.HasPrefix(al, q) {
			return 70
		}
	}
	if strings.Contains(name, q) {
		return 60
	}
	if isFuzzySubsequence(name, q) {
		return 45
	}
	if strings.Contains(strings.ToLower(cmd.Description), q) {
		return 25
	}
	return 0
}

func isFuzzySubsequence(haystack, needle string) bool {
	if needle == "" {
		return true
	}
	hi := 0
	for ni := 0; ni < len(needle); ni++ {
		found := false
		for hi < len(haystack) {
			if haystack[hi] == needle[ni] {
				hi++
				found = true
				break
			}
			hi++
		}
		if !found {
			return false
		}
	}
	return true
}
