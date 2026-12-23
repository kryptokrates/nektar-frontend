package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

func TestConditionalWalletTabEarningsAndLowAlert(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	if ParseTabName("wallet") != TabWallet {
		t.Fatal("ParseTabName(wallet) must map to TabWallet")
	}

	// 1. Free mode: 0 balance, 0 payments, 0 selling, 0 opt-in -> 5 tabs only, NO Wallet low alert!
	freeSnap := sampleSnapshot()
	freeSnap.Wallet = WalletSnapshot{Available: true}
	ds := &mockDataSource{snap: freeSnap}
	m := NewModel(context.Background(), Config{Version: "1.3.0", SkipIntro: true}, ds)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 130, Height: 34})
	m = next.(Model)
	next, _ = m.Update(snapshotMsg{snap: freeSnap})
	m = next.(Model)

	if len(m.visibleTabs()) != 5 {
		t.Fatalf("expected 5 tabs in free mode, got %d", len(m.visibleTabs()))
	}
	if strings.Contains(SanitizeText(m.View().Content), "Wallet") {
		t.Fatalf("free-mode Home tab strip must hide Wallet:\n%s", SanitizeText(m.View().Content))
	}
	for _, a := range m.visibleAlerts() {
		if a.Kind == "wallet" {
			t.Fatalf("free mode must NEVER trigger Wallet low alert: %+v", a)
		}
	}
	// Pressing 5 in free mode jumps to Agents (not hidden Wallet), and Agents -> Health shows free-mode line.
	next, _ = m.Update(tea.KeyPressMsg{Code: '5', Text: "5"})
	m = next.(Model)
	if m.activeTab != TabAgents {
		t.Fatalf("expected key 5 in free mode to open Agents, got %v", m.activeTab)
	}
	m.agentsSec = 1
	if !strings.Contains(SanitizeText(m.View().Content), "Wallet: off (free mode)") {
		t.Fatalf("Agents -> Health should show Wallet: off (free mode):\n%s", SanitizeText(m.View().Content))
	}

	// 2. Active wallet with real payments and balance under 7d/5000 sat floor -> 6 tabs + Earned today + Wallet low alert!
	actSnap := sampleSnapshot()
	actSnap.Wallet = WalletSnapshot{
		Available:     true,
		Active:        true,
		FundAddress:   "1FundTestAddressExample",
		SpendableSats: 1200,
		Summary: PaymentSummary{
			TotalIn:          1240,
			TodayIn:          1240,
			TotalOut:         300,
			RecentDailySpend: 100,
			CountIn:          2,
			CountOut:         1,
			BySpace:          []SpaceEarnings{{Space: "faq", Answers: 2, Sats: 1240}},
		},
		Payments: []PaymentRecord{
			{ID: 2, Direction: PaymentDirIn, Sats: 1240, Space: "faq", TxID: "txin1", Kind: "answer", CreatedAt: time.Now().Unix()},
			{ID: 1, Direction: PaymentDirOut, Sats: 300, Space: "dev", TxID: "txout1", Kind: "anchor_fee", CreatedAt: time.Now().Unix()},
		},
		Selling: []SellingSpaceItem{
			{OfferID: "off-1", Space: "faq", PriceSats: 620, Answers: 2, Sats: 1240, Active: true},
		},
	}
	m.snap = actSnap
	if len(m.visibleTabs()) != 6 {
		t.Fatalf("expected 6 tabs when wallet is active, got %d", len(m.visibleTabs()))
	}
	m.switchTab(TabHome)
	homeView := SanitizeText(m.View().Content)
	for _, want := range []string{"Wallet", "1,240 sats today", "Wallet low"} {
		if !strings.Contains(homeView, want) {
			t.Errorf("active-wallet Home view missing %q:\n%s", want, homeView)
		}
	}
	if strings.Contains(homeView, "EUR") || strings.Contains(homeView, "€") {
		t.Fatalf("v1 Wallet/Home must stay sats-only (no EUR):\n%s", homeView)
	}

	// Press 5 -> Wallet, f reveals funding address, Earned lists Space for sale.
	next, _ = m.Update(tea.KeyPressMsg{Code: '5', Text: "5"})
	m = next.(Model)
	if m.activeTab != TabWallet {
		t.Fatalf("expected key 5 with active wallet to open Wallet, got %v", m.activeTab)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: 'f', Text: "f"})
	m = next.(Model)
	wView := SanitizeText(m.View().Content)
	for _, want := range []string{"1,200 sats", "1,240 sats today", "1FundTestAddressExample", "Overview", "Earned", "Spent", "Payments"} {
		if !strings.Contains(wView, want) {
			t.Errorf("Wallet view missing %q:\n%s", want, wView)
		}
	}
	m.walletSec = 1
	eView := SanitizeText(m.View().Content)
	if !strings.Contains(eView, "faq") || !strings.Contains(eView, "620 sat/ans") || !strings.Contains(eView, "2 sold") {
		t.Fatalf("Wallet -> Earned missing selling space row:\n%s", eView)
	}
}
