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

// builtinSlashCommands is the single canonical command registry powering the `:` palette.
var builtinSlashCommands = []SlashCommand{
	{Name: "pulse", Usage: ":pulse", Description: "Live overview, today's impact, and activity feed"},
	{Name: "brain", Aliases: []string{"memory", "ask"}, Usage: ":brain", Description: "Browse Spaces, Sessions, and search Brain"},
	{Name: "rules", Aliases: []string{"shield"}, Usage: ":rules", Description: "Inspect active rules, triggers, and packs"},
	{Name: "receipts", Aliases: []string{"proofs"}, Usage: ":receipts", Description: "Inspect signed verdicts and offline Proof Cards"},
	{Name: "history", Aliases: []string{"traces", "log"}, Usage: ":history", Description: "Hash-chained traces, commits, and access log"},
	{Name: "agents", Aliases: []string{"clients"}, Usage: ":agents", Description: "View connected AI agents and hook health"},
	{Name: "settings", Aliases: []string{"config", "health"}, Usage: ":settings", Description: "Node config, backups, sync, doctor, and hubs"},
	{Name: "remember", Aliases: []string{"save", "note"}, Usage: ":remember <text>", Description: "Save a private note directly into Brain (or press n)"},
	{Name: "undo", Aliases: []string{"rewind"}, Usage: ":undo", Description: "Revert latest auto-save inside 5-min window (or press u)"},
	{Name: "verify", Aliases: []string{"check"}, Usage: ":verify [nektarr1...]", Description: "Verify selected or pasted receipt token offline"},
	{Name: "proof", Aliases: []string{"card"}, Usage: ":proof", Description: "Open latest self-verifying .proof.html Proof Card (or press p)"},
	{Name: "handoff", Usage: ":handoff", Description: "Copy compact, secret-safe agent handoff packet"},
	{Name: "protect", Aliases: []string{"arm"}, Usage: ":protect [pack]", Description: "Arm built-in rule pack (default: soul_baseline)"},
	{Name: "freeze", Usage: ":freeze [path|off]", Description: "Restrict agent edits to a path (or clear freeze)"},
	{Name: "mangle", Usage: ":mangle", Description: "Toggle plain-English vs. raw Mangle clauses (or press m)"},
	{Name: "spaces", Usage: ":spaces", Description: "Jump to Spaces sub-view in Brain"},
	{Name: "sessions", Usage: ":sessions", Description: "Jump to Sessions sub-view in Brain"},
	{Name: "packs", Usage: ":packs", Description: "Jump to Rule Packs & Triggers sub-view"},
	{Name: "commits", Usage: ":commits", Description: "Jump to Space Commits in History"},
	{Name: "access", Usage: ":access", Description: "Jump to Access Log in History"},
	{Name: "sync", Usage: ":sync", Description: "Trigger immediate multi-device E2E sync"},
	{Name: "doctor", Usage: ":doctor", Description: "Run live health & agent pre-flight diagnostics (or press d)"},
	{Name: "backup", Usage: ":backup", Description: "Create encrypted WAL-safe backup now"},
	{Name: "hubs", Usage: ":hubs", Description: "Jump to Overlay Hubs in Settings"},
	{Name: "kill", Usage: ":kill", Description: "Toggle emergency Kill Switch (with confirmation)"},
	{Name: "up", Aliases: []string{"start"}, Usage: ":up", Description: "Start local background Brain & Rules engines (or press s)"},
	{Name: "tui", Aliases: []string{"inline"}, Usage: ":tui", Description: "Toggle Fullscreen Alt-Screen ↔ Inline scrollback (or press t)"},
	{Name: "refresh", Aliases: []string{"r"}, Usage: ":refresh", Description: "Force refresh all live data now (or press r)"},
	{Name: "help", Aliases: []string{"?"}, Usage: ":help", Description: "Show cockpit keyboard shortcuts (or press ?)"},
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
	// Match against the first token only so typing `:verify nektarr1...` still matches `verify`.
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
