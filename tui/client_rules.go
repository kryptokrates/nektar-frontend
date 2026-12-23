package tui

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

// TestRule dry-runs a shell command or Mangle query against live system or project-space Rules.
func (d *HTTPDataSource) TestRule(ctx context.Context, space, input string) (RuleTestResult, error) {
	clean := strings.TrimSpace(input)
	if clean == "" {
		return RuleTestResult{}, errors.New("enter a command or query to test")
	}
	targetSpace := strings.TrimSpace(space)
	isQueryAtom := looksLikeQueryAtom(clean)

	// Project-space predicate queries or direct Mangle atoms adjudicate straight against :18420.
	if isQueryAtom || (targetSpace != "" && targetSpace != "safety" && targetSpace != "governance" && strings.Contains(clean, "(") && strings.HasSuffix(clean, ")")) {
		shard := firstNonEmpty(targetSpace, "safety")
		t0 := time.Now()
		var out struct {
			Verdict      string `json:"verdict"`
			ReceiptToken string `json:"receiptToken"`
			TruthNote    string `json:"truthNote"`
		}
		err := d.doLoopbackJSON(ctx, d.judgeTarget(), http.MethodPost, "/v1/tools/adjudicate", map[string]any{
			"shard":     shard,
			"queryAtom": clean,
		}, &out)
		if err != nil {
			return RuleTestResult{}, err
		}
		verdict := strings.ToUpper(strings.TrimSpace(out.Verdict))
		if verdict == "DENIED" {
			verdict = "BLOCKED"
		}
		return RuleTestResult{
			Input:     clean,
			Space:     shard,
			Verdict:   firstNonEmpty(verdict, "UNPROVABLE"),
			Reason:    firstNonEmpty(out.TruthNote, "Adjudicated live against space "+shard),
			Receipt:   out.ReceiptToken,
			ElapsedMs: time.Since(t0).Milliseconds(),
		}, nil
	}

	if d.cfg.TestRule != nil {
		return d.cfg.TestRule(ctx, targetSpace, clean)
	}
	return RuleTestResult{}, errors.New("live shell tester unavailable — run `nektar protect --test`")
}

func looksLikeQueryAtom(s string) bool {
	open := strings.IndexByte(s, '(')
	if open <= 0 || !strings.HasSuffix(s, ")") {
		return false
	}
	pred := s[:open]
	for _, r := range pred {
		isAlphaNum := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_'
		if !isAlphaNum {
			return false
		}
	}
	return true
}

func (d *HTTPDataSource) fetchSpaceRuleBooks(ctx context.Context, shards []string) ([]SpaceRuleBook, map[string][]FactItem) {
	var targets []string
	seen := make(map[string]bool)
	for _, raw := range shards {
		sp := strings.TrimSpace(raw)
		if sp == "" || seen[sp] {
			continue
		}
		low := strings.ToLower(sp)
		if low == "safety" || low == "governance" {
			continue
		}
		seen[sp] = true
		targets = append(targets, sp)
		if len(targets) >= 24 {
			break
		}
	}
	if len(targets) == 0 {
		return nil, nil
	}

	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 6)
	var books []SpaceRuleBook
	factsBySpace := make(map[string][]FactItem)

	for _, sp := range targets {
		wg.Add(1)
		go func(spaceName string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			var contents wireLawBookContents
			path := "/v1/lawbook/" + url.PathEscape(spaceName) + "/contents"
			if d.doLoopbackJSON(ctx, d.judgeTarget(), http.MethodGet, path, nil, &contents) != nil {
				return
			}
			book := d.buildSpaceRuleBook(ctx, spaceName, &contents)
			mu.Lock()
			if len(book.Facts) > 0 {
				factsBySpace[spaceName] = book.Facts
			}
			// Only spaces with actual Business Rules belong under Rules -> PROJECT SPACES.
			if len(book.Rules) > 0 {
				books = append(books, book)
			}
			mu.Unlock()
		}(sp)
	}
	wg.Wait()

	slices.SortFunc(books, func(a, b SpaceRuleBook) int {
		if len(a.Rules) != len(b.Rules) {
			if len(a.Rules) > len(b.Rules) {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Space, b.Space)
	})
	if len(factsBySpace) == 0 {
		factsBySpace = nil
	}
	return books, factsBySpace
}

func (d *HTTPDataSource) buildSpaceRuleBook(ctx context.Context, spaceName string, contents *wireLawBookContents) SpaceRuleBook {
	var spaceExpl []wireRuleExplanation
	var unexplained []string
	for _, r := range contents.Rules {
		if len(r.Explained) > 0 {
			spaceExpl = append(spaceExpl, r.Explained...)
		} else {
			unexplained = append(unexplained, r.Clauses...)
		}
	}
	if len(unexplained) > 0 {
		spaceExpl = append(spaceExpl, d.explainClausesRemoteOrFallback(ctx, unexplained)...)
	}

	scope := "Project · " + spaceName
	var rules []RuleItem
	var keys []string
	for _, ex := range spaceExpl {
		if item, key, ok := humanizeRuleExplanation(ex, scope); ok {
			rules = append(rules, item)
			keys = append(keys, key)
		}
	}

	var facts []FactItem
	seenAtoms := make(map[string]bool)
	for _, f := range contents.Facts {
		zone := AccessZoneName(f.Tier, "", f.Tier == 0)
		for _, atom := range f.Atoms {
			cleanAtom := strings.TrimSpace(atom)
			if cleanAtom == "" || seenAtoms[cleanAtom] {
				continue
			}
			if fact, ok := humanizeFactAtom(cleanAtom, f.Annotation, f.Domain, zone); ok {
				seenAtoms[cleanAtom] = true
				facts = append(facts, fact)
			}
		}
	}

	return SpaceRuleBook{
		Space:      spaceName,
		PolicyRoot: contents.Summary.PolicyRoot,
		RulesRoot:  contents.Summary.RulesRoot,
		Rules:      sortAndDedupeRules(rules, keys),
		Facts:      facts,
	}
}

func (d *HTTPDataSource) buildRuleItems(ctx context.Context, contents *wireLawBookContents, disc DisciplineInfo) []RuleItem {
	var rawItems []RuleItem
	var keys []string

	policyExpl := contents.ExplainedPolicyRules
	if len(policyExpl) == 0 && len(contents.PolicyRules) > 0 {
		policyExpl = d.explainClausesRemoteOrFallback(ctx, contents.PolicyRules)
	}
	for _, ex := range policyExpl {
		if item, key, ok := humanizeRuleExplanation(ex, "Base Safety (Public)"); ok {
			rawItems = append(rawItems, item)
			keys = append(keys, key)
		}
	}

	var spaceExpl []wireRuleExplanation
	var unexplainedSpace []string
	for _, r := range contents.Rules {
		if len(r.Explained) > 0 {
			spaceExpl = append(spaceExpl, r.Explained...)
		} else {
			unexplainedSpace = append(unexplainedSpace, r.Clauses...)
		}
	}
	if len(unexplainedSpace) > 0 {
		spaceExpl = append(spaceExpl, d.explainClausesRemoteOrFallback(ctx, unexplainedSpace)...)
	}
	for _, ex := range spaceExpl {
		if item, key, ok := humanizeRuleExplanation(ex, "System Rules"); ok {
			rawItems = append(rawItems, item)
			keys = append(keys, key)
		}
	}

	for _, dr := range buildDisciplineOnlyRules(disc) {
		rawItems = append(rawItems, dr)
		keys = append(keys, "gate:"+strings.ToLower(dr.Title))
	}
	return sortAndDedupeRules(rawItems, keys)
}

func (d *HTTPDataSource) explainClausesRemoteOrFallback(ctx context.Context, clauses []string) []wireRuleExplanation {
	if len(clauses) == 0 {
		return nil
	}
	if d.cfg.JudgeURL != "" {
		var wrap struct {
			OK           bool                  `json:"ok"`
			Explanations []wireRuleExplanation `json:"explanations"`
		}
		body := map[string]any{"rules": clauses, "lang": "en"}
		if d.doLoopbackJSON(ctx, d.judgeTarget(), http.MethodPost, "/v1/rules/explain", body, &wrap) == nil && len(wrap.Explanations) > 0 {
			return wrap.Explanations
		}
	}
	out := make([]wireRuleExplanation, 0, len(clauses))
	for _, c := range clauses {
		trimmed := strings.TrimSpace(c)
		if trimmed == "" {
			continue
		}
		kind := "helper"
		low := strings.ToLower(trimmed)
		switch {
		case strings.HasPrefix(low, "forbid_") || strings.HasPrefix(low, "deny_") || strings.HasPrefix(low, "block_"):
			kind = "prohibition"
		case strings.HasPrefix(low, "allow_") || strings.HasPrefix(low, "can_") || strings.HasPrefix(low, "permit_"):
			kind = "permission"
		}
		out = append(out, wireRuleExplanation{
			RawClause:     trimmed,
			Kind:          kind,
			PlainSentence: trimmed,
		})
	}
	return out
}

func buildDisciplineOnlyRules(disc DisciplineInfo) []RuleItem {
	var out []RuleItem
	if disc.RequireVerify {
		out = append(out, RuleItem{
			Badge:         "[GATE]",
			Category:      ruleCatDiscipline,
			Title:         "Tests must pass before AI finishes",
			Why:           "Strict mode (--require-verify)",
			Scope:         "Discipline",
			PlainSentence: "Your AI cannot finish a code edit until your build or tests pass.",
		})
	}
	if disc.TDD {
		out = append(out, RuleItem{
			Badge:         "[GATE]",
			Category:      ruleCatDiscipline,
			Title:         "Run or update tests before editing code",
			Why:           "Strict mode (--tdd)",
			Scope:         "Discipline",
			PlainSentence: "Your AI must touch or run tests before changing production code.",
		})
	}
	if len(disc.FreezePaths) > 0 {
		paths := strings.Join(disc.FreezePaths, ", ")
		out = append(out, RuleItem{
			Badge:         "[GATE]",
			Category:      ruleCatDiscipline,
			Title:         "Only edit inside [" + paths + "]",
			Why:           "Freeze mode (--freeze)",
			Scope:         "Discipline",
			PlainSentence: "Your AI is locked to editing files inside [" + paths + "] and cannot touch anything else.",
		})
	}
	return out
}

func ruleBadge(kind string) string {
	switch kind {
	case "prohibition":
		return "[BLOCK]"
	case "permission":
		return "[ALLOW]"
	default:
		return "[RULE]"
	}
}

func (d *HTTPDataSource) fetchPacks(ctx context.Context) []PackItem {
	var wrap struct {
		OK    bool           `json:"ok"`
		Packs []wirePackSpec `json:"packs"`
	}
	if err := d.doLoopbackJSON(ctx, d.judgeTarget(), http.MethodGet, "/v1/ilang/packs", nil, &wrap); err != nil || len(wrap.Packs) == 0 {
		return defaultBuiltinPacks()
	}
	hints := packCommandHints()
	out := make([]PackItem, 0, len(wrap.Packs))
	for _, p := range wrap.Packs {
		out = append(out, PackItem{
			ID:      p.ID,
			Label:   p.Label,
			Summary: p.Summary,
			Hint:    firstNonEmpty(hints[p.ID], "nektar protect --pack "+p.ID),
		})
	}
	return out
}

func packCommandHints() map[string]string {
	return map[string]string{
		"soul_baseline":       "nektar protect",
		"overnight_autopilot": "nektar protect --autopilot",
		"web_chat_shield":     "nektar protect --web-shield",
		"wallet_spend_guard":  "nektar protect --spend-limit 50eur",
		"community_md_pool":   "nektar protect --pack community_md_pool",
	}
}

func defaultBuiltinPacks() []PackItem {
	return []PackItem{
		{
			ID:      "soul_baseline",
			Label:   "Core Safety Baseline",
			Summary: "Hard stops on rm -rf, git push --force, .env overwrites, and reading SSH keys or agent secrets.",
			Hint:    "nektar protect",
		},
		{
			ID:      "overnight_autopilot",
			Label:   "Overnight Cron & Subagent Guard",
			Summary: "Guards unattended jobs & subagents: blocks sudo, curl|sh, and config/plugin edits.",
			Hint:    "nektar protect --autopilot",
		},
		{
			ID:      "web_chat_shield",
			Label:   "Browser & Messaging Shield",
			Summary: "Stops prompt injections from webpages or chat gateways from reading secrets or rewriting memory.",
			Hint:    "nektar protect --web-shield",
		},
		{
			ID:      "wallet_spend_guard",
			Label:   "Micropayment Spend Guard",
			Summary: "Enforces spending caps, co-sign quorum, and blocks direct reads of wallet or seed files.",
			Hint:    "nektar protect --spend-limit 50eur",
		},
		{
			ID:      "community_md_pool",
			Label:   "Community Skills Anti-Poisoning",
			Summary: "Anti-poisoning guardrails for shared skills & teaching pools with multi-payer quorum.",
			Hint:    "nektar protect --pack community_md_pool",
		},
	}
}
