package tui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestSellSpaceRequiresPublicNotesAndConfirms(t *testing.T) {
	ds := &mockDataSource{
		snap: Snapshot{
			BrainEngine: BrainEngineInfo{Online: true},
			RulesEngine: RulesEngineInfo{Online: true},
			Spaces: []SpaceItem{
				{Name: "private-only"},
				{Name: "mixed/faq"},
				{Name: "already-selling"},
			},
			Wallet: WalletSnapshot{
				Available: true,
				Active:    true,
				Selling: []SellingSpaceItem{
					{Space: "already-selling", OfferID: "already-selling", HubURL: "https://hub.example", PriceSats: 15, Active: true},
				},
			},
		},
	}

	m := NewModel(context.Background(), Config{SkipIntro: true, InitialTab: TabBrain}, ds)
	m.snap = ds.snap
	m.loaded = true
	m.spaceTrees["private-only"] = SpaceTree{
		Space: "private-only",
		Files: []SpaceFile{
			{Path: "work.md", Level: 25},
			{Path: "secret.md", Level: 80, LockedSeq: 1},
		},
	}
	m.spaceTrees["mixed/faq"] = SpaceTree{
		Space: "mixed/faq",
		Files: []SpaceFile{
			{Path: "pub1.md", Level: 0},
			{Path: "pub2.md", Level: 0},
			{Path: "work.md", Level: 25},
			{Path: "secret.md", Level: 80, LockedSeq: 2},
		},
	}
	m.spaceTrees["already-selling"] = SpaceTree{
		Space: "already-selling",
		Files: []SpaceFile{{Path: "pub.md", Level: 0}},
	}

	// 1. Space with 0 Public notes -> clear error toast, SellSpace NOT called.
	m.cursors[TabBrain] = 0
	next, cmd := m.Update(tea.KeyPressMsg{Code: '$', Text: "$"})
	m = next.(Model)
	if cmd != nil {
		t.Fatalf("expected no command when 0 Public notes")
	}
	if m.toastText != noPublicNotesMsg || !m.toastIsErr {
		t.Fatalf("unexpected toast for private-only space: %q err=%v", m.toastText, m.toastIsErr)
	}
	if m.inputMode != inputNone || ds.soldSpace != "" {
		t.Fatalf("must not open sell prompt or sell private-only space")
	}

	// 2. Mixed Space -> prompt shows Public count only (2, excluding Working Memory & Locked Vault),
	// Enter accepts default 10 sats -> confirmation mentions 2 Public notes & 10 sats -> 'y' calls SellSpace.
	m.cursors[TabBrain] = 1
	next, _ = m.Update(tea.KeyPressMsg{Code: '$', Text: "$"})
	m = next.(Model)
	if m.inputMode != inputSellPrice || m.sellPricePubCount != 2 || m.sellPriceSpace != "mixed/faq" {
		t.Fatalf("expected inputSellPrice for 2 public notes, got mode=%d count=%d space=%q", m.inputMode, m.sellPricePubCount, m.sellPriceSpace)
	}
	overlay := m.renderInputOverlayLine(120)
	if !strings.Contains(overlay, "2 Public notes") || !strings.Contains(overlay, "default 10") {
		t.Fatalf("unexpected sell price overlay: %q", overlay)
	}
	// Accept default 10 sats on empty Enter.
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if m.confirmSell == nil || m.confirmSell.PriceSats != 10 || m.confirmSell.PublicCount != 2 {
		t.Fatalf("expected pendingSell(2, 10), got %+v", m.confirmSell)
	}
	confirmView := m.renderSellConfirmation()
	if !strings.Contains(confirmView, "Sell answers from 2 Public notes in mixed/faq for 10 sats each?") {
		t.Fatalf("unexpected confirmation copy: %q", confirmView)
	}
	next, cmd = m.Update(tea.KeyPressMsg{Code: 'y', Text: "y"})
	m = next.(Model)
	if cmd == nil {
		t.Fatalf("expected sell command after confirming 'y'")
	}
	msg := cmd()
	if _, ok := msg.(actionDoneMsg); !ok {
		t.Fatalf("expected actionDoneMsg, got %T", msg)
	}
	if ds.soldSpace != "mixed/faq" || ds.soldPrice != 10 {
		t.Fatalf("expected SellSpace(mixed/faq, 10), got space=%q price=%d", ds.soldSpace, ds.soldPrice)
	}

	// 3. Already-selling Space -> confirms stop and calls StopSellingSpace on 'y'.
	m.cursors[TabBrain] = 2
	next, _ = m.Update(tea.KeyPressMsg{Code: '$', Text: "$"})
	m = next.(Model)
	if m.confirmSellStop == nil || m.confirmSellStop.OfferID != "already-selling" {
		t.Fatalf("expected confirmSellStop, got %+v", m.confirmSellStop)
	}
	next, cmd = m.Update(tea.KeyPressMsg{Code: 'y', Text: "y"})
	m = next.(Model)
	if cmd == nil {
		t.Fatalf("expected stop-selling command")
	}
	_ = cmd()
	if ds.stoppedOffer != "already-selling" {
		t.Fatalf("expected StopSellingSpace(already-selling), got %q", ds.stoppedOffer)
	}

	// 4. Custom price via typing digits works as well.
	m.cursors[TabBrain] = 1
	next, _ = m.Update(tea.KeyPressMsg{Code: '$', Text: "$"})
	m = next.(Model)
	m.prompt = "25"
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if m.confirmSell == nil || m.confirmSell.PriceSats != 25 {
		t.Fatalf("expected custom price 25, got %+v", m.confirmSell)
	}
}

func TestHTTPDataSourceSellSpaceRoundTrip(t *testing.T) {
	var published []map[string]any
	syncPublicCount := 0

	memSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/sync-public") {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"space":       "mixed/faq",
				"shard":       "mixed-faq",
				"publicCount": syncPublicCount,
				"synced":      syncPublicCount,
			})
			return
		}
		http.NotFound(w, r)
	}))
	defer memSrv.Close()

	judgeSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/v1/offers/publish" {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			published = append(published, body)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
			return
		}
		http.NotFound(w, r)
	}))
	defer judgeSrv.Close()

	ds := NewHTTPDataSource(Config{
		MemoryURL: memSrv.URL,
		JudgeURL:  judgeSrv.URL,
	})

	// 0 Public notes -> MUST NOT call /v1/offers/publish.
	if _, err := ds.SellSpace(context.Background(), "mixed/faq", 10); err == nil {
		t.Fatalf("expected error when sync-public returns 0 Public notes")
	}
	if len(published) != 0 {
		t.Fatalf("must not publish offer when 0 Public notes, got %+v", published)
	}

	// 2 Public notes -> MUST publish strictly with maxPublicTier=0 and tunnel=true.
	syncPublicCount = 2
	msg, err := ds.SellSpace(context.Background(), "mixed/faq", 15)
	if err != nil {
		t.Fatalf("SellSpace failed: %v", err)
	}
	if !strings.Contains(msg, "2 Public notes") || !strings.Contains(msg, "15 sats/answer") {
		t.Fatalf("unexpected message: %q", msg)
	}
	if len(published) != 1 {
		t.Fatalf("expected 1 publish call, got %d", len(published))
	}
	got := published[0]
	if got["shard"] != "mixed-faq" || got["maxPublicTier"] != float64(0) || got["verdictPriceSats"] != float64(15) || got["tunnel"] != true {
		t.Fatalf("unexpected publish payload: %+v", got)
	}
}
