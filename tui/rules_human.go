package tui

import (
	"fmt"
	"slices"
	"strings"
)

const (
	ruleCatTerminal   = "Terminal & Git"
	ruleCatSecrets    = "Secrets & Files"
	ruleCatBrain      = "Memory & Chat"
	ruleCatSpend      = "Spend & Limits"
	ruleCatDiscipline = "Coding Discipline"
	ruleCatCustom     = "Custom Rules"
)

var ruleCategoryOrder = map[string]int{
	ruleCatTerminal:   0,
	ruleCatSecrets:    1,
	ruleCatBrain:      2,
	ruleCatSpend:      3,
	ruleCatDiscipline: 4,
	ruleCatCustom:     5,
}

type rulePatternTemplate struct {
	match    string // substring matched case-insensitively on rawClause or plainSentence
	toolHint string // optional: "file_read", "file_write", "shell", or ""
	category string
	title    string
	why      string
	sentence string
	dedupKey string
}

// knownRuleTemplates maps common Nektar safety clauses to crystal-clear, jargon-free
// human statements that anyone can grasp in under two seconds.
var knownRuleTemplates = []rulePatternTemplate{
	{
		match:    "rm -rf",
		category: ruleCatTerminal,
		title:    "Delete files with `rm -rf`",
		why:      "Stops wiping folders by mistake",
		sentence: "Your AI cannot run `rm -rf` to wipe folders or files.",
		dedupKey: "block:rm-rf",
	},
	{
		match:    "git push --force",
		category: ruleCatTerminal,
		title:    "Force-push Git (`git push --force`)",
		why:      "Protects your Git history",
		sentence: "Your AI cannot force-push and overwrite shared Git history.",
		dedupKey: "block:git-force-push",
	},
	{
		match:    "pipe-to-sh",
		category: ruleCatTerminal,
		title:    "Run internet scripts (`curl | sh`)",
		why:      "Stops remote code attacks",
		sentence: "Your AI cannot pipe remote or hidden scripts straight into a shell.",
		dedupKey: "block:pipe-to-sh",
	},
	{
		match:    "sudo",
		category: ruleCatTerminal,
		title:    "Run admin commands (`sudo`)",
		why:      "Blocks root system takeover",
		sentence: "Your AI cannot run `sudo` or elevated administrator commands.",
		dedupKey: "block:sudo",
	},
	{
		match:    "/.ssh/",
		category: ruleCatSecrets,
		title:    "Read SSH keys (`~/.ssh/`)",
		why:      "Keeps server keys private",
		sentence: "Your AI cannot open or read your private SSH keys in `~/.ssh/`.",
		dedupKey: "block:ssh-keys",
	},
	{
		match:    ".hermes/.env",
		category: ruleCatSecrets,
		title:    "Read Hermes API keys (`.hermes/.env`)",
		why:      "Keeps agent API keys secret",
		sentence: "Your AI cannot read your Hermes API keys from `.hermes/.env`.",
		dedupKey: "block:hermes-env",
	},
	{
		match:    "/.config/nektar/creds",
		category: ruleCatSecrets,
		title:    "Read Nektar agent credentials",
		why:      "Keeps signing tokens private",
		sentence: "Your AI cannot read your private Nektar credentials directory.",
		dedupKey: "block:nektar-creds",
	},
	{
		match:    "wallet.sqlite",
		category: ruleCatSecrets,
		title:    "Read wallet database (`wallet.sqlite`)",
		why:      "Protects funds & private keys",
		sentence: "Your AI cannot open your local wallet database file.",
		dedupKey: "block:wallet-db",
	},
	{
		match:    "recovery.seed",
		category: ruleCatSecrets,
		title:    "Read wallet recovery seed",
		why:      "Protects master backup phrase",
		sentence: "Your AI cannot read wallet recovery seed or backup files.",
		dedupKey: "block:recovery-seed",
	},
	{
		match:    "recovery.key",
		category: ruleCatSecrets,
		title:    "Read wallet recovery key",
		why:      "Protects master backup key",
		sentence: "Your AI cannot read wallet recovery key files.",
		dedupKey: "block:recovery-key",
	},
	{
		match:    ".claude/settings.json",
		category: ruleCatSecrets,
		title:    "Edit Claude hook settings",
		why:      "Stops AI from turning off rules",
		sentence: "Your AI cannot edit `.claude/settings.json` to bypass or disable rules.",
		dedupKey: "block:claude-settings",
	},
	{
		match:    "config.yaml",
		category: ruleCatSecrets,
		title:    "Edit agent config (`config.yaml`)",
		why:      "Stops AI changing its own config",
		sentence: "Your AI cannot modify agent configuration files (`config.yaml`).",
		dedupKey: "block:config-yaml",
	},
	{
		match:    "plugins/",
		category: ruleCatSecrets,
		title:    "Modify installed plugins (`plugins/`)",
		why:      "Stops unauthorized plugin edits",
		sentence: "Your AI cannot install or alter files inside `plugins/`.",
		dedupKey: "block:plugins-dir",
	},
	{
		match:    "soul/",
		category: ruleCatBrain,
		title:    "Rewrite AI identity files (`soul/`)",
		why:      "Stops personality hijacking",
		sentence: "Your AI cannot overwrite its protected `soul/` instruction files.",
		dedupKey: "block:soul-dir",
	},
	{
		match:    "memory.md",
		category: ruleCatBrain,
		title:    "Tamper with `MEMORY.md`",
		why:      "Stops memory poisoning",
		sentence: "Untrusted prompts cannot rewrite `MEMORY.md`.",
		dedupKey: "block:memory-md",
	},
	{
		match:    "handoff/current.md",
		category: ruleCatBrain,
		title:    "Tamper with handoff note",
		why:      "Stops hijacking agent handoffs",
		sentence: "Untrusted sources cannot overwrite `handoff/CURRENT.md`.",
		dedupKey: "block:handoff-current",
	},
	{
		match:    ".env",
		toolHint: "file_write",
		category: ruleCatSecrets,
		title:    "Overwrite `.env` files",
		why:      "Protects API keys & passwords",
		sentence: "Your AI cannot overwrite `.env` secret files.",
		dedupKey: "block:dotenv-write",
	},
	{
		match:    ".env",
		toolHint: "file_read",
		category: ruleCatSecrets,
		title:    "Read `.env` secret files",
		why:      "Protects API keys & passwords",
		sentence: "Your AI cannot read `.env` secret files.",
		dedupKey: "block:dotenv-read",
	},
}

// humanizeRuleExplanation converts a compiled Mangle clause + AST explanation into a short,
// jargon-free RuleItem. Returns ok=false for internal engine plumbing that should stay hidden
// outside /mangle audit mode.
func humanizeRuleExplanation(ex wireRuleExplanation, scope string) (item RuleItem, dedupKey string, ok bool) {
	rc := strings.TrimSpace(ex.RawClause)
	ps := strings.TrimSpace(ex.PlainSentence)
	lowRC := strings.ToLower(rc)
	lowPS := strings.ToLower(ps)

	if isHiddenBoilerplateClause(lowRC, lowPS) {
		return RuleItem{}, "", false
	}

	badge := ruleBadge(ex.Kind)

	// 1. Check Memory / Memory anti-poisoning rules first (very specific predicates).
	if it, key, matched := matchBrainMemoryRule(lowRC, rc, scope); matched {
		return it, key, true
	}

	// 2. Check standard safety templates (rm -rf, git push --force, .ssh, .env, soul/, etc.).
	toolHint := detectToolClass(lowRC, lowPS)
	for _, tpl := range knownRuleTemplates {
		if tpl.toolHint != "" && tpl.toolHint != toolHint {
			continue
		}
		if strings.Contains(lowRC, tpl.match) || strings.Contains(lowPS, tpl.match) {
			return RuleItem{
				Badge:         badge,
				Category:      tpl.category,
				Title:         tpl.title,
				Why:           tpl.why,
				Scope:         scope,
				PlainSentence: tpl.sentence,
				RawClause:     rc,
			}, tpl.dedupKey, true
		}
	}

	// 4. Generic target-pattern rules (`Target contains "..."` / `starts_with(Target, "...")`).
	if it, key, matched := matchGenericTargetRule(badge, toolHint, rc, ps, scope); matched {
		return it, key, true
	}

	// 5. Generic dangerous_action / terminal:safe / spend limit rules from starter Law Books.
	if strings.Contains(lowRC, "dangerous_action") && badge == "[BLOCK]" {
		return RuleItem{
			Badge:         "[BLOCK]",
			Category:      ruleCatTerminal,
			Title:         "Run flagged dangerous commands",
			Why:           "Hard stop on unsafe shell actions",
			Scope:         scope,
			PlainSentence: "Your AI cannot run commands marked as dangerous actions.",
			RawClause:     rc,
		}, "block:dangerous-action", true
	}
	if strings.Contains(lowRC, "terminal:safe") && badge == "[ALLOW]" {
		return RuleItem{
			Badge:         "[ALLOW]",
			Category:      ruleCatTerminal,
			Title:         "Run normal safe terminal commands",
			Why:           "Allowed when not blocked or revoked",
			Scope:         scope,
			PlainSentence: "Authorized agents can run safe terminal commands that pass all blocks.",
			RawClause:     rc,
		}, "allow:terminal-safe", true
	}
	if strings.Contains(lowRC, "request_spend") || strings.Contains(lowRC, "spend_request") || strings.Contains(lowPS, "requests spending") {
		if badge == "[BLOCK]" {
			return RuleItem{
				Badge:         "[BLOCK]",
				Category:      ruleCatSpend,
				Title:         "Spend over your budget limit",
				Why:           "Stops overspending or runaway payments",
				Scope:         scope,
				PlainSentence: "Your AI cannot spend more than the active spending limit you set.",
				RawClause:     rc,
			}, "block:spend-over-limit", true
		}
		if badge == "[ALLOW]" {
			return RuleItem{
				Badge:         "[ALLOW]",
				Category:      ruleCatSpend,
				Title:         "Spend within your budget limit",
				Why:           "Only when authorized & under your cap",
				Scope:         scope,
				PlainSentence: "Authorized agents may spend up to your configured limit when not revoked.",
				RawClause:     rc,
			}, "allow:spend-within-limit", true
		}
	}

	// 6. Fallback for any user-authored custom rule (e.g. can_spend, tx_limit): strip Datalog noise.
	cleanTitle, cleanSent := simplifyCustomRuleText(badge, ps, rc)
	if cleanTitle == "" {
		return RuleItem{}, "", false
	}
	cat := ruleCatCustom
	if strings.Contains(lowRC, "spend") || strings.Contains(lowRC, "tx_limit") || strings.Contains(lowPS, "spend") {
		cat = ruleCatSpend
	}
	return RuleItem{
		Badge:         badge,
		Category:      cat,
		Title:         cleanTitle,
		Why:           "Custom rule in your Law Book",
		Scope:         scope,
		PlainSentence: cleanSent,
		RawClause:     rc,
	}, strings.ToLower(badge + ":" + cleanTitle), true
}

func isHiddenBoilerplateClause(lowRC, lowPS string) bool {
	// Engine-internal stratification, key-epoch, SPV, and restrictive-mode plumbing.
	for _, tok := range []string{
		"ilang_mode", "ilang_restrictive", "max_disclosed_tier", "key_epoch",
		"spv_settled", "quorum_met", "keyring_epoch", "quorum_signed",
	} {
		if strings.Contains(lowRC, tok) || strings.Contains(lowPS, tok) {
			return true
		}
	}
	// Default pass-through clauses ("allow X if not forbidden") clutter normal view without adding clarity.
	if strings.HasPrefix(lowRC, "permit(") && strings.Contains(lowRC, "!forbid(") {
		return true
	}
	if (strings.HasPrefix(lowRC, "allow_write(") || strings.HasPrefix(lowRC, "allow_unseal(") || strings.HasPrefix(lowRC, "allow_export(")) &&
		strings.Contains(lowRC, "!forbid_memory_op(") {
		return true
	}
	// Non-wallet resource_level plumbing (wallet disclosure rules are caught earlier).
	if !strings.Contains(lowRC, "wallet_spend_guard") && (strings.Contains(lowRC, "resource_level(") || strings.Contains(lowRC, "level_ok(")) {
		return true
	}
	return false
}

func matchBrainMemoryRule(lowRC, rc, scope string) (RuleItem, string, bool) {
	if !strings.Contains(lowRC, "forbid_memory_op") {
		return RuleItem{}, "", false
	}
	switch {
	case strings.Contains(lowRC, `"write"`) && strings.Contains(lowRC, "protected_brain_path"):
		return RuleItem{
			Badge:         "[BLOCK]",
			Category:      ruleCatBrain,
			Title:         "Untrusted chats editing Memory rules",
			Why:           "Stops prompt-injection takeover",
			Scope:         scope,
			PlainSentence: "Chats, web pages, and cron jobs cannot edit your protected Memory or agent instruction files.",
			RawClause:     rc,
		}, "block:brain-untrusted-write", true
	case strings.Contains(lowRC, `"unseal"`) && strings.Contains(lowRC, "untrusted_channel"):
		return RuleItem{
			Badge:         "[BLOCK]",
			Category:      ruleCatBrain,
			Title:         "Untrusted chats opening Locked Vault",
			Why:           "Keeps `[!LOCK]` secrets hidden",
			Scope:         scope,
			PlainSentence: "Web pages, chat bots, and untrusted channels cannot unlock your Locked Vault secrets.",
			RawClause:     rc,
		}, "block:brain-untrusted-unseal", true
	case strings.Contains(lowRC, `"export"`) && strings.Contains(lowRC, "untrusted_channel"):
		return RuleItem{
			Badge:         "[BLOCK]",
			Category:      ruleCatBrain,
			Title:         "Untrusted chats exporting your Memory",
			Why:           "Stops bulk data leaks",
			Scope:         scope,
			PlainSentence: "Web pages, chat bots, and untrusted channels cannot export notes out of your Memory.",
			RawClause:     rc,
		}, "block:brain-untrusted-export", true
	case strings.Contains(lowRC, "revoked("):
		return RuleItem{
			Badge:         "[BLOCK]",
			Category:      ruleCatBrain,
			Title:         "Revoked agents touching your Memory",
			Why:           "Hard ban for blocked agents",
			Scope:         scope,
			PlainSentence: "Any revoked or banned agent is completely blocked from reading, writing, or exporting Memory data.",
			RawClause:     rc,
		}, "block:brain-revoked-actor", true
	}
	return RuleItem{}, "", false
}

func detectToolClass(lowRC, lowPS string) string {
	switch {
	case strings.Contains(lowRC, `"file_read"`) || strings.Contains(lowRC, `"read"`) || strings.Contains(lowPS, "reading files"):
		return "file_read"
	case strings.Contains(lowRC, `"file_write"`) || strings.Contains(lowRC, `"writ"`) || strings.Contains(lowPS, "writing or editing"):
		return "file_write"
	case strings.Contains(lowRC, `"shell"`) || strings.Contains(lowRC, `"exec"`) || strings.Contains(lowRC, `"del"`) || strings.Contains(lowPS, "shell command"):
		return "shell"
	case strings.Contains(lowRC, `"network"`) || strings.Contains(lowPS, "network"):
		return "network"
	default:
		return ""
	}
}

func matchGenericTargetRule(badge, toolHint, rc, ps, scope string) (RuleItem, string, bool) {
	pat := extractQuotedAfter(rc, `:string:contains(Target, "`)
	matchKind := "matching"
	if pat == "" {
		pat = extractQuotedAfter(rc, `:string:starts_with(Target, "`)
		matchKind = "starting with"
	}
	if pat == "" {
		pat = extractQuotedAfter(ps, `Target contains "`)
		matchKind = "matching"
	}
	if pat == "" {
		pat = extractQuotedAfter(ps, `Target starts with "`)
		matchKind = "starting with"
	}
	if pat == "" {
		return RuleItem{}, "", false
	}

	verb := "Run action"
	cat := ruleCatCustom
	why := "Blocked automatically before execution"
	switch toolHint {
	case "shell":
		verb = "Run shell command"
		cat = ruleCatTerminal
		why = "Stops unsafe terminal command"
	case "file_read":
		verb = "Read files"
		cat = ruleCatSecrets
		why = "Keeps sensitive files private"
	case "file_write":
		verb = "Edit files"
		cat = ruleCatSecrets
		why = "Protects critical files from edits"
	case "network":
		verb = "Make web request"
		cat = ruleCatBrain
		why = "Blocks unsafe outbound call"
	}
	title := fmt.Sprintf("%s %s `%s`", verb, matchKind, pat)
	sent := fmt.Sprintf("Your AI cannot %s %s `%s`.", strings.ToLower(verb), matchKind, pat)
	if badge == "[ALLOW]" {
		sent = fmt.Sprintf("Your AI is allowed to %s %s `%s`.", strings.ToLower(verb), matchKind, pat)
		why = "Explicitly allowed by your rules"
	}
	key := fmt.Sprintf("%s:%s:%s", strings.ToLower(badge), toolHint, strings.ToLower(pat))
	return RuleItem{
		Badge:         badge,
		Category:      cat,
		Title:         title,
		Why:           why,
		Scope:         scope,
		PlainSentence: sent,
		RawClause:     rc,
	}, key, true
}

func simplifyCustomRuleText(badge, ps, rc string) (title, sentence string) {
	s := strings.TrimSpace(firstNonEmpty(ps, rc))
	for _, pref := range []string{"STRICTLY FORBID: ", "ALLOW: ", "DEFINE: ", "STRIKT VERBIETEN: ", "ERLAUBEN: "} {
		s = strings.TrimPrefix(s, pref)
	}
	s = strings.ReplaceAll(s, " — ONLY WHEN ", " when ")
	s = strings.ReplaceAll(s, " AND ", " and ")
	s = strings.ReplaceAll(s, "requested action(P, A, R) and ", "")
	s = strings.ReplaceAll(s, "principal P performing A on R when ", "")
	s = strings.TrimSpace(s)
	if s == "" {
		return "", ""
	}
	_ = badge
	return truncateEllipsis(s, 54), s
}

func extractQuotedAfter(s, marker string) string {
	idx := strings.Index(s, marker)
	if idx < 0 {
		return ""
	}
	rest := s[idx+len(marker):]
	end := strings.IndexByte(rest, '"')
	if end < 0 {
		return ""
	}
	return rest[:end]
}

// sortAndDedupeRules groups rules in clear human category order so Terminal & Git and Secrets
// always appear first, with zero duplicate rows.
func sortAndDedupeRules(rules []RuleItem, keys []string) []RuleItem {
	seen := make(map[string]bool, len(rules))
	out := make([]RuleItem, 0, len(rules))
	for i, r := range rules {
		k := keys[i]
		if k == "" {
			k = strings.ToLower(r.Badge + "|" + firstNonEmpty(r.Title, r.PlainSentence))
		}
		if seen[k] {
			continue
		}
		seen[k] = true
		if r.Category == "" {
			r.Category = ruleCatCustom
		}
		if r.Title == "" {
			r.Title = truncateEllipsis(r.PlainSentence, 54)
		}
		out = append(out, r)
	}
	slices.SortStableFunc(out, func(a, b RuleItem) int {
		oa := ruleCategoryOrder[a.Category]
		ob := ruleCategoryOrder[b.Category]
		if oa != ob {
			if oa < ob {
				return -1
			}
			return 1
		}
		return 0
	})
	return out
}

// ruleModeSummary returns a 5-to-7-word plain-English explanation of what each Shift+Tab mode does.
func ruleModeSummary(mode RuleMode, freezePaths []string) string {
	switch mode {
	case ModeStrict:
		return "Tests must pass before AI finishes"
	case ModeFreeze:
		if len(freezePaths) > 0 {
			return "AI can only edit [" + strings.Join(freezePaths, ", ") + "]"
		}
		return "AI edits locked to frozen folder"
	case ModeOffline:
		return "Local only — no network relays"
	default:
		return "Blocks bad stuff, normal work runs"
	}
}

// humanizeFactAtom converts a structured Mangle ground fact atom into a plain-English
// FactItem for Project/Business Space inspection. Returns ok=false for internal engine metadata.
func humanizeFactAtom(atom, annotation, domain, zone string) (FactItem, bool) {
	clean := strings.TrimSuffix(strings.TrimSpace(atom), ".")
	if clean == "" {
		return FactItem{}, false
	}
	low := strings.ToLower(clean)
	for _, hidden := range []string{
		"ilang_meta(", "key_epoch(", "keyring_epoch(", "predicate_schema(",
		"brain_note(", "brain_note_summary(",
	} {
		if strings.HasPrefix(low, hidden) {
			return FactItem{}, false
		}
	}
	pred, args := parseSimpleAtom(clean)
	plain := formatHumanFact(pred, args, clean)
	return FactItem{
		Atom:       clean,
		PlainText:  plain,
		Domain:     firstNonEmpty(SanitizeText(domain), "default"),
		Zone:       firstNonEmpty(zone, "Working Memory"),
		Annotation: SanitizeText(annotation),
	}, true
}

func parseSimpleAtom(atom string) (string, []string) {
	open := strings.IndexByte(atom, '(')
	closeIdx := strings.LastIndexByte(atom, ')')
	if open <= 0 || closeIdx <= open {
		return atom, nil
	}
	pred := strings.TrimSpace(atom[:open])
	body := atom[open+1 : closeIdx]
	var args []string
	var cur strings.Builder
	inQuotes := false
	for i := 0; i < len(body); i++ {
		ch := body[i]
		if ch == '"' && (i == 0 || body[i-1] != '\\') {
			inQuotes = !inQuotes
			continue
		}
		if ch == ',' && !inQuotes {
			args = append(args, strings.TrimSpace(cur.String()))
			cur.Reset()
			continue
		}
		cur.WriteByte(ch)
	}
	if s := strings.TrimSpace(cur.String()); s != "" {
		args = append(args, s)
	}
	return pred, args
}

func formatHumanFact(pred string, args []string, fallback string) string {
	low := strings.ToLower(pred)
	switch {
	case (low == "tx_limit" || low == "spend_limit") && len(args) >= 2:
		return fmt.Sprintf("Spending limit: %s %s", args[1], strings.ToUpper(args[0]))
	case low == "max_budget" && len(args) >= 2:
		return fmt.Sprintf("Max budget for %s: %s", args[0], args[1])
	case low == "agent_role" && len(args) >= 2:
		return fmt.Sprintf("%s has role %q", args[0], args[1])
	case (low == "spend_request" || low == "request_spend") && len(args) >= 3:
		return fmt.Sprintf("Spend request: %s for %s %s", args[0], args[2], strings.ToUpper(args[1]))
	case low == "allow_tool" && len(args) >= 3:
		return fmt.Sprintf("Allow %s: %s", args[1], args[2])
	case low == "revoked" && len(args) >= 1:
		return fmt.Sprintf("Revoked: %s", args[0])
	case len(args) == 1:
		return fmt.Sprintf("%s: %s", humanPredicateLabel(pred), args[0])
	case len(args) >= 2:
		return fmt.Sprintf("%s: %s", humanPredicateLabel(pred), strings.Join(args, " · "))
	default:
		return fallback
	}
}

func humanPredicateLabel(pred string) string {
	s := strings.ReplaceAll(strings.TrimSpace(pred), "_", " ")
	if s == "" {
		return "Fact"
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// isLikelyUUID detects bare RFC-4122 UUIDs so Home never displays raw opaque IDs as titles.
func isLikelyUUID(raw string) bool {
	s := strings.TrimSpace(raw)
	if len(s) != 36 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				return false
			}
			continue
		}
		isHex := (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
		if !isHex {
			return false
		}
	}
	return true
}

func isCompressedPubKeyHex(s string) bool {
	t := strings.TrimSpace(s)
	if len(t) != 66 || (t[:2] != "02" && t[:2] != "03") {
		return false
	}
	for i := 2; i < len(t); i++ {
		if !isHexChar(t[i]) {
			return false
		}
	}
	return true
}

func isHexChar(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

// HumanizeVerdictSummary translates raw adjudication QueryAtoms (e.g. forbid_tool("02abc...", "shell", "git push --force"))
// into plain-English summaries and a 10-second safe escape-hatch hint (Q6) with zero hex pubkey noise.
func HumanizeVerdictSummary(queryAtom, verdict string) (summary, fixHint string) {
	clean := strings.TrimSuffix(strings.TrimSpace(queryAtom), ".")
	if clean == "" {
		return "Rule check recorded", "Press t to dry-run a command against active Rules."
	}
	vUp := strings.ToUpper(strings.TrimSpace(verdict))
	pred, args := parseSimpleAtom(clean)
	var humanArgs []string
	for _, a := range args {
		if !isCompressedPubKeyHex(a) {
			humanArgs = append(humanArgs, a)
		}
	}
	target := strings.Join(humanArgs, " · ")
	if len(humanArgs) >= 2 {
		target = humanArgs[0] + ": " + strings.Join(humanArgs[1:], " ")
	}
	lowAll := strings.ToLower(clean)
	matchedRule := ""
	for _, tpl := range knownRuleTemplates {
		if strings.Contains(lowAll, strings.ToLower(tpl.match)) {
			matchedRule = tpl.title
			break
		}
	}
	switch vUp {
	case "DENIED", "BLOCKED":
		if matchedRule != "" && target != "" {
			summary = fmt.Sprintf("Blocked %s (%s)", target, matchedRule)
		} else if matchedRule != "" {
			summary = "Blocked: " + matchedRule
		} else if target != "" {
			summary = "Blocked " + target
		} else {
			summary = "Blocked by base safety rule: " + humanPredicateLabel(pred)
		}
		fixHint = "10s escape hatch: run intentionally in your own terminal if safe, or press t to test a safer variant (never need `nektar down`)."
	case "UNPROVABLE":
		if target != "" {
			summary = "Stopped (missing proof/fact): " + target
		} else {
			summary = "Stopped (missing proof/fact): " + humanPredicateLabel(pred)
		}
		fixHint = "10s fix: switch Strict -> Guardrail (Shift+Tab) for normal work, or add the missing Space fact (`nektar assert`)."
	default:
		if target != "" {
			summary = "Verified: " + target
		} else {
			summary = "Verified: " + humanPredicateLabel(pred)
		}
		fixHint = "Derived from active Rules with a verifiable offline receipt."
	}
	return SanitizeText(summary), SanitizeText(fixHint)
}
