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
	{Name: "home", Aliases: []string{"pulse", "overview"}, Usage: ":home", Description: "Live overview, attention checks, and activity feed"},
	{Name: "brain", Aliases: []string{"memory", "ask"}, Usage: ":brain", Description: "Browse your Spaces like a repo: files, who changed what, search"},
	{Name: "rules", Aliases: []string{"shield"}, Usage: ":rules", Description: "System rules (all agents) & per-Space business rules"},
	{Name: "receipts", Aliases: []string{"proofs", "history"}, Usage: ":receipts", Description: "Signed verdicts, offline verification & unified Activity Log"},
	{Name: "wallet", Aliases: []string{"earnings", "payments"}, Usage: ":wallet", Description: "Balance, real earnings, spend & funding address (when active)"},
	{Name: "activity", Aliases: []string{"traces", "commits", "access", "log"}, Usage: ":activity", Description: "Jump to unified Activity Log in Receipts"},
	{Name: "agents", Aliases: []string{"clients", "settings"}, Usage: ":agents", Description: "AI agents, Health (Doctor), sync, backups, and hubs"},
	{Name: "test", Aliases: []string{"dryrun", "sim"}, Usage: ":test <cmd|query>", Description: "Dry-run a command or query against live Rules (or press t)"},
	{Name: "remember", Aliases: []string{"save", "note"}, Usage: ":remember <text>", Description: "Save a private note directly into Brain (or press n)"},
	{Name: "undo", Aliases: []string{"rewind"}, Usage: ":undo", Description: "Revert latest auto-save inside 5-min window (or press u)"},
	{Name: "verify", Aliases: []string{"check"}, Usage: ":verify [nektarr1...]", Description: "Verify selected or pasted receipt token offline"},
	{Name: "proof", Aliases: []string{"export", "html"}, Usage: ":proof", Description: "Export & open latest shareable HTML receipt (or press p)"},
	{Name: "handoff", Usage: ":handoff", Description: "Copy compact, secret-safe agent handoff packet"},
	{Name: "protect", Aliases: []string{"arm"}, Usage: ":protect [pack]", Description: "Arm built-in rule pack (default: soul_baseline)"},
	{Name: "freeze", Usage: ":freeze [path|off]", Description: "Restrict agent edits to a path (or clear freeze)"},
	{Name: "mangle", Usage: ":mangle", Description: "Toggle plain-English vs. raw Mangle clauses (or press m)"},
	{Name: "spaces", Aliases: []string{"files", "sessions"}, Usage: ":spaces", Description: "Show the files of the selected Space in Brain"},
	{Name: "changes", Aliases: []string{"edits"}, Usage: ":changes", Description: "Show who changed what in the selected Space (or press h)"},
	{Name: "packs", Usage: ":packs", Description: "Jump to 1-Click Packs & Stats in Rules"},
	{Name: "sync", Usage: ":sync", Description: "Trigger immediate multi-device E2E sync"},
	{Name: "doctor", Aliases: []string{"health"}, Usage: ":doctor", Description: "Run live health & agent pre-flight diagnostics (or press d)"},
	{Name: "backup", Usage: ":backup", Description: "Create encrypted WAL-safe backup now"},
	{Name: "hubs", Usage: ":hubs", Description: "Jump to Overlay Hubs in Agents"},
	{Name: "kill", Usage: ":kill", Description: "Toggle emergency Kill Switch (with confirmation)"},
	{Name: "up", Aliases: []string{"start"}, Usage: ":up", Description: "Start local background Brain & Rules engines (or press s)"},
	{Name: "tui", Aliases: []string{"inline"}, Usage: ":tui", Description: "Toggle Fullscreen Alt-Screen ↔ Inline scrollback (or press i)"},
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
