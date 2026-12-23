package tui

import (
	"fmt"
	"slices"
	"strings"
)

const (
	ruleCatTerminal   = "Terminal & Git"
	ruleCatSecrets    = "Secrets & Files"
	ruleCatBrain      = "Brain & Chat"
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

	// 1. Check Brain / Memory anti-poisoning rules first (very specific predicates).
	if it, key, matched := matchBrainMemoryRule(lowRC, rc, scope); matched {
		return it, key, true
	}

	// 2. Check Wallet / Spend Guard jurisdiction rules (collapse 6 tier clauses into 1 clear rule).
	if strings.Contains(lowRC, "wallet_spend_guard") {
		return RuleItem{
			Badge:         "[BLOCK]",
			Category:      ruleCatSpend,
			Title:         "Leak or sell private Vault secrets",
			Why:           "Locked Vault never leaves your device",
			Scope:         scope,
			PlainSentence: "Wallet Spend Guard blocks disclosing or selling private notes and secrets.",
			RawClause:     rc,
		}, "block:wallet-spend-guard-disclosure", true
	}

	// 3. Check standard safety templates (rm -rf, git push --force, .ssh, .env, wallet.sqlite, etc.).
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
			Title:         "Untrusted chats editing Brain rules",
			Why:           "Stops prompt-injection takeover",
			Scope:         scope,
			PlainSentence: "Chats, web pages, and cron jobs cannot edit your protected Brain or agent instruction files.",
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
			Title:         "Untrusted chats exporting your Brain",
			Why:           "Stops bulk data leaks",
			Scope:         scope,
			PlainSentence: "Web pages, chat bots, and untrusted channels cannot export notes out of your Brain.",
			RawClause:     rc,
		}, "block:brain-untrusted-export", true
	case strings.Contains(lowRC, "revoked("):
		return RuleItem{
			Badge:         "[BLOCK]",
			Category:      ruleCatBrain,
			Title:         "Revoked agents touching your Brain",
			Why:           "Hard ban for blocked agents",
			Scope:         scope,
			PlainSentence: "Any revoked or banned agent is completely blocked from reading, writing, or exporting Brain data.",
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

// humanTriggerLabel translates raw gate trigger category keys into plain everyday labels.
func humanTriggerLabel(category string) string {
	switch strings.ToLower(strings.TrimSpace(category)) {
	case "lawbook_denied":
		return "Blocked by your rules"
	case "lawbook_proven":
		return "Verified safe actions"
	case "self_protection_fence":
		return "Stopped agent editing hooks/secrets"
	case "path_freeze":
		return "Stopped edit outside frozen folder"
	case "tdd_gate":
		return "Blocked edit (write tests first)"
	case "require_verify_gate":
		return "Blocked finish (tests not green)"
	case "unprovable_allowed_guardrail":
		return "Normal work allowed (Guardrail)"
	case "unprovable_blocked_strict":
		return "Unverified action blocked (Strict)"
	case "judge_unavailable":
		return "Rules engine was offline"
	case "malformed_input":
		return "Malformed tool input rejected"
	default:
		return strings.ReplaceAll(SanitizeText(category), "_", " ")
	}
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
