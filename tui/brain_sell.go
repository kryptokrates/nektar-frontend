package tui

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
)

const (
	defaultSellPriceSats uint64 = 10
	noPublicNotesMsg            = "Nothing to sell yet — only Public notes can be sold. Mark notes Public first."
)

type pendingSell struct {
	Space       string
	PublicCount int
	PriceSats   uint64
}

func sanitizeSellShard(space string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(space)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' {
			b.WriteRune(r)
			lastDash = false
		} else if !lastDash && b.Len() > 0 {
			b.WriteByte('-')
			lastDash = true
		}
	}
	s := strings.Trim(b.String(), "-_")
	if s == "" {
		return "personal"
	}
	if len(s) > 48 {
		return s[:48]
	}
	return s
}

func (m Model) activeOfferForSpace(space string) (SellingSpaceItem, bool) {
	want := sanitizeSellShard(space)
	for _, s := range m.snap.Wallet.Selling {
		if !s.Active {
			continue
		}
		if strings.EqualFold(s.Space, space) || strings.EqualFold(s.Space, want) || strings.EqualFold(s.OfferID, want) {
			return s, true
		}
	}
	return SellingSpaceItem{}, false
}

func (m Model) countPublicFiles(space string) (int, bool) {
	tree, ok := m.spaceTrees[space]
	if !ok {
		return 0, false
	}
	n := 0
	for _, f := range tree.Files {
		if f.Level == 0 && f.LockedSeq == 0 {
			n++
		}
	}
	return n, true
}

func (m Model) handleSellKey() (tea.Model, tea.Cmd) {
	if m.ds == nil {
		return m, nil
	}
	if m.activeTab == TabWallet && m.walletSec == 1 && len(m.snap.Wallet.Selling) > 0 {
		sel := m.snap.Wallet.Selling[clampInt(m.cursors[TabWallet], 0, len(m.snap.Wallet.Selling)-1)]
		cp := sel
		m.confirmSellStop = &cp
		return m, nil
	}
	if m.activeTab != TabBrain {
		return m, nil
	}
	space := m.selectedSpaceName()
	if space == "" {
		return m, nil
	}
	if offer, selling := m.activeOfferForSpace(space); selling {
		cp := offer
		m.confirmSellStop = &cp
		return m, nil
	}
	pubCount, loaded := m.countPublicFiles(space)
	if !loaded {
		m.setToast("Loading files first — press $ again in a moment", false)
		return m, m.maybeFetchBrain()
	}
	if pubCount == 0 {
		m.setToast(noPublicNotesMsg, true)
		return m, nil
	}
	m.sellPriceSpace = space
	m.sellPricePubCount = pubCount
	m.openInput(inputSellPrice)
	return m, nil
}

func (m Model) submitSellPrice(raw string) (tea.Model, tea.Cmd) {
	price := defaultSellPriceSats
	if t := strings.TrimSpace(raw); t != "" {
		v, err := strconv.ParseUint(t, 10, 64)
		if err != nil || v == 0 {
			m.setToast("Enter a whole number of sats greater than 0", true)
			return m, nil
		}
		price = v
	}
	m.confirmSell = &pendingSell{
		Space:       m.sellPriceSpace,
		PublicCount: m.sellPricePubCount,
		PriceSats:   price,
	}
	return m, nil
}

func (m Model) handleSellConfirmKey(keyStr string) (tea.Model, tea.Cmd) {
	switch keyStr {
	case "y", "enter":
		if m.confirmSellStop != nil {
			offer := *m.confirmSellStop
			m.confirmSellStop = nil
			m.setToast("Stopping offer for "+firstNonEmpty(offer.Space, offer.OfferID)+"…", false)
			return m, m.runActionCmd("Offer", func(ctx context.Context) (string, error) {
				return m.ds.StopSellingSpace(ctx, offer)
			}, true)
		}
		if m.confirmSell != nil {
			p := *m.confirmSell
			m.confirmSell = nil
			m.setToast("Syncing Public notes & publishing offer…", false)
			return m, m.runActionCmd("Sell", func(ctx context.Context) (string, error) {
				return m.ds.SellSpace(ctx, p.Space, p.PriceSats)
			}, true)
		}
		return m, nil
	case "n", "esc":
		m.confirmSell = nil
		m.confirmSellStop = nil
		m.setToast("Cancelled", false)
		return m, nil
	case "ctrl+c":
		return m, tea.Quit
	default:
		return m, nil
	}
}

func (m Model) renderSellConfirmation() string {
	if m.confirmSellStop != nil {
		label := firstNonEmpty(SanitizeText(m.confirmSellStop.Space), SanitizeText(m.confirmSellStop.OfferID))
		return strings.Join([]string{
			m.styles.badgeWarn.Render("? Stop selling " + label + "?"),
			"  " + m.styles.keyHint.Render("[y]") + " " + m.styles.valueStrong.Render("Stop selling") +
				"    " + m.styles.keyHint.Render("[n]") + " " + m.styles.muted.Render("Keep selling (Esc)"),
		}, "\n")
	}
	if m.confirmSell != nil {
		p := m.confirmSell
		msg := fmt.Sprintf("Sell answers from %s in %s for %s each?",
			plural(p.PublicCount, "Public note"), SanitizeText(p.Space), formatSats(p.PriceSats))
		return strings.Join([]string{
			m.styles.badgeOK.Render("$ ") + m.styles.valueStrong.Render(msg),
			m.styles.subtle.Render("  Only Public notes leave this machine. Working Memory & Locked Vault stay local."),
			"  " + m.styles.keyHint.Render("[y]") + " " + m.styles.valueStrong.Render("Start selling") +
				"    " + m.styles.keyHint.Render("[n]") + " " + m.styles.muted.Render("Cancel (Esc)"),
		}, "\n")
	}
	return ""
}
