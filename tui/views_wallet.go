package tui

import (
	"fmt"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
)

const walletLowMinSats uint64 = 5000

// walletTabVisible hides the Wallet tab in free mode (0 balance, 0 payments, nothing for sale, no opt-in alert).
func (m Model) walletTabVisible() bool {
	w := m.snap.Wallet
	return w.Active ||
		w.SpendableSats > 0 ||
		w.TotalSats > 0 ||
		w.Summary.CountIn > 0 ||
		w.Summary.CountOut > 0 ||
		len(w.Selling) > 0 ||
		w.LowAlertSats > 0
}

func (m Model) visibleTabs() []tabMeta {
	if m.walletTabVisible() {
		return dashboardTabs
	}
	out := make([]tabMeta, 0, len(dashboardTabs)-1)
	for _, t := range dashboardTabs {
		if t.ID == TabWallet {
			continue
		}
		out = append(out, t)
	}
	return out
}

// walletLowAlert triggers ONLY after real wallet activity (or explicit --low-alert opt-in).
// Free mode never triggers it.
func (m Model) walletLowAlert() (homeAlert, bool) {
	w := m.snap.Wallet
	if !w.Available {
		return homeAlert{}, false
	}
	hasActivity := w.Summary.CountOut > 0 || w.Summary.CountIn > 0
	if !hasActivity && w.LowAlertSats == 0 {
		return homeAlert{}, false
	}
	threshold := w.LowAlertSats
	if threshold == 0 {
		threshold = max(walletLowMinSats, 7*w.Summary.RecentDailySpend)
	}
	if w.SpendableSats >= threshold {
		return homeAlert{}, false
	}
	return homeAlert{
		Key:         "wallet_low",
		Fingerprint: fmt.Sprintf("%d:%d", w.SpendableSats/100, threshold),
		Kind:        "wallet",
		Title:       fmt.Sprintf("Wallet low — %s left (alert under %s)", formatSats(w.SpendableSats), formatSats(threshold)),
		Detail:      "Press Enter to open Wallet (f shows funding address).",
	}, true
}

func formatSats(n uint64) string {
	s := fmt.Sprintf("%d", n)
	if len(s) <= 3 {
		return s + " sats"
	}
	var out strings.Builder
	rem := len(s) % 3
	if rem > 0 {
		out.WriteString(s[:rem])
		if len(s) > rem {
			out.WriteByte(',')
		}
	}
	for i := rem; i < len(s); i += 3 {
		out.WriteString(s[i : i+3])
		if i+3 < len(s) {
			out.WriteByte(',')
		}
	}
	return out.String() + " sats"
}

func (m Model) walletListLen() int {
	switch m.walletSec {
	case 1:
		return max(len(m.snap.Wallet.Selling), len(m.snap.Wallet.Summary.BySpace))
	case 2:
		return len(m.filteredPayments(PaymentDirOut))
	case 3:
		return len(m.snap.Wallet.Payments)
	default:
		return 0
	}
}

const (
	PaymentDirIn  = "in"
	PaymentDirOut = "out"
)

func (m Model) filteredPayments(dir string) []PaymentRecord {
	var out []PaymentRecord
	for _, p := range m.snap.Wallet.Payments {
		if p.Direction == dir {
			out = append(out, p)
		}
	}
	return out
}

func (m Model) renderWalletTab(width, height int) string {
	innerW := max(width-4, 52)
	sideW, mainW, detailW := m.threeColWidths(innerW)
	w := m.snap.Wallet
	top := m.styles.sectionTitle.Render("Wallet")
	if w.Available {
		top += "  " + m.styles.valueStrong.Render(formatSats(w.SpendableSats))
		if w.UnprovenSats > 0 {
			top += m.styles.subtle.Render("  ·  " + formatSats(w.UnprovenSats) + " confirming")
		}
	}
	right := m.styles.subtle.Render("f fund address · ←→ pane · read-only")
	if m.walletSec == 1 && len(w.Selling) > 0 {
		right = m.styles.subtle.Render("$ stop selling · f fund address · ←→ pane · read-only")
	}
	if lipgloss.Width(top)+lipgloss.Width(right)+2 <= innerW {
		top += strings.Repeat(" ", max(innerW-lipgloss.Width(top)-lipgloss.Width(right), 2)) + right
	}

	bodyH := max(height-3, 5)
	entries := []sidebarEntry{
		{Header: "WALLET"},
		{Label: "Overview"},
		{Label: "Earned", Count: fmt.Sprintf("%d", w.Summary.CountIn)},
		{Label: "Spent", Count: fmt.Sprintf("%d", w.Summary.CountOut)},
		{Label: "Payments", Count: fmt.Sprintf("%d", len(w.Payments))},
	}
	sidebar := m.renderSidebarColumn(sideW, bodyH, entries, m.walletSec, m.paneFocus == focusSidebar)

	var main, detail string
	switch m.walletSec {
	case 1:
		main, detail = m.renderWalletEarned(mainW, detailW, bodyH)
	case 2:
		main, detail = m.renderWalletPayments(mainW, detailW, bodyH, "Spent", m.filteredPayments(PaymentDirOut))
	case 3:
		main, detail = m.renderWalletPayments(mainW, detailW, bodyH, "Payments", w.Payments)
	default:
		main, detail = m.renderWalletOverview(mainW, detailW)
	}
	return lipgloss.NewStyle().Padding(0, 2).Render(top + "\n\n" + m.renderFinderLayout(innerW, bodyH, sidebar, main, detail))
}

func (m Model) renderWalletOverview(mainW, detailW int) (main, detail string) {
	w := m.snap.Wallet
	earnedLine := m.styles.muted.Render("No payments yet")
	if w.Summary.CountIn > 0 {
		earnedLine = m.styles.badgeOK.Render(formatSats(w.Summary.TodayIn)+" today") +
			m.styles.muted.Render(" · "+formatSats(w.Summary.TotalIn)+" total")
	}
	spentLine := m.styles.muted.Render("No payments yet")
	if w.Summary.CountOut > 0 {
		spentLine = m.styles.value.Render(formatSats(w.Summary.TodayOut)+" today") +
			m.styles.muted.Render(" · "+formatSats(w.Summary.TotalOut)+" total")
	}
	lines := []string{
		m.styles.sectionTitle.Render("Overview"),
		"",
		m.styles.label.Render("Balance   ") + m.styles.valueStrong.Render(formatSats(w.SpendableSats)),
	}
	if w.UnprovenSats > 0 {
		lines = append(lines, m.styles.label.Render("Pending   ")+m.styles.muted.Render(formatSats(w.UnprovenSats)+" awaiting confirmation"))
	}
	lines = append(lines,
		m.styles.label.Render("Earned    ")+earnedLine,
		m.styles.label.Render("Spent     ")+spentLine,
		m.styles.label.Render("Selling   ")+m.styles.value.Render(plural(len(w.Selling), "Space")),
	)
	if w.Summary.RecentDailySpend > 0 {
		lines = append(lines, m.styles.label.Render("Avg/day   ")+m.styles.muted.Render(formatSats(w.Summary.RecentDailySpend)))
	}
	lines = append(lines,
		"",
		m.styles.subtle.Render("Sending & sweeping stay in the CLI (`nektar system wallet`) so no money leaves from a keypress."),
	)
	detailLines := m.renderFundAddressBlock(detailW)
	_ = mainW
	return strings.Join(lines, "\n"), strings.Join(detailLines, "\n")
}

func (m Model) renderFundAddressBlock(width int) []string {
	w := m.snap.Wallet
	if !m.showFundAddr {
		return []string{
			m.styles.sectionTitle.Render("Funding"),
			"",
			m.styles.muted.Render("Press ") + m.styles.keyHint.Render("f") + m.styles.muted.Render(" to show your funding address."),
			m.styles.subtle.Render("Read-only in cockpit · sats only."),
		}
	}
	addr := firstNonEmpty(SanitizeText(w.FundAddress), "(address unavailable)")
	return []string{
		m.styles.sectionTitle.Render("Funding Address"),
		"",
		m.styles.valueStrong.Render(truncateEllipsis(addr, max(width-2, 20))),
		"",
		m.styles.keyHint.Render("y") + m.styles.muted.Render(" copy address  ·  ") + m.styles.keyHint.Render("f") + m.styles.muted.Render(" hide"),
	}
}

func (m Model) renderWalletEarned(mainW, detailW, maxHeight int) (main, detail string) {
	w := m.snap.Wallet
	lines := []string{m.styles.sectionTitle.Render("Earned")}
	if len(w.Selling) == 0 && len(w.Summary.BySpace) == 0 {
		lines = append(lines, "", m.styles.muted.Render("  No payments yet."))
		lines = append(lines, m.styles.subtle.Render("  Only real settled payments appear here."))
		return strings.Join(lines, "\n"), strings.Join(m.renderFundAddressBlock(detailW), "\n")
	}
	if len(w.Selling) > 0 {
		lines = append(lines, "", m.styles.label.Render("Spaces for sale"))
		cur := clampInt(m.cursors[TabWallet], 0, len(w.Selling)-1)
		for i, s := range w.Selling {
			state := "on"
			if !s.Active {
				state = "off"
			}
			row := fmt.Sprintf("%-18s %6d sat/ans  %3d sold  %s  [%s]",
				truncateEllipsis(SanitizeText(s.Space), 18), s.PriceSats, s.Answers, formatSats(s.Sats), state)
			row = truncateEllipsis(row, max(mainW-4, 20))
			if i == cur && m.paneFocus == focusMain {
				lines = append(lines, m.styles.rowSelected.Render("▸ "+row))
			} else {
				lines = append(lines, m.styles.rowNormal.Render("  "+row))
			}
		}
	}
	if len(w.Summary.BySpace) > 0 {
		lines = append(lines, "", m.styles.label.Render("Settled by Space"))
		for i := 0; i < min(len(w.Summary.BySpace), max(maxHeight-len(lines)-1, 3)); i++ {
			se := w.Summary.BySpace[i]
			lines = append(lines, "  "+m.styles.value.Render(fmt.Sprintf("%-20s %3d paid  %s",
				truncateEllipsis(firstNonEmpty(SanitizeText(se.Space), "(general)"), 20), se.Answers, formatSats(se.Sats))))
		}
	}
	return strings.Join(lines, "\n"), strings.Join(m.renderFundAddressBlock(detailW), "\n")
}

func (m Model) renderWalletPayments(mainW, detailW, maxHeight int, title string, items []PaymentRecord) (main, detail string) {
	lines := []string{m.styles.sectionTitle.Render(fmt.Sprintf("%s (%d)", title, len(items)))}
	if len(items) == 0 {
		lines = append(lines, "", m.styles.muted.Render("  No payments yet."))
		return strings.Join(lines, "\n"), strings.Join(m.renderFundAddressBlock(detailW), "\n")
	}
	cur := clampInt(m.cursors[TabWallet], 0, len(items)-1)
	rowsH := max(maxHeight-2, 3)
	start := max(cur-rowsH+1, 0)
	end := min(start+rowsH, len(items))
	for i := start; i < end; i++ {
		p := items[i]
		sign := m.styles.badgeOK.Render("+")
		if p.Direction == PaymentDirOut {
			sign = m.styles.muted.Render("−")
		}
		age := formatAgeShort(time.Since(time.Unix(p.CreatedAt, 0)))
		row := fmt.Sprintf("%s %-12s %-14s %-12s %4s",
			sign, truncateEllipsis(formatSats(p.Sats), 12),
			truncateEllipsis(firstNonEmpty(SanitizeText(p.Space), "-"), 14),
			truncateEllipsis(p.Kind, 12), age)
		row = truncateEllipsis(row, max(mainW-4, 20))
		if i == cur && m.paneFocus == focusMain {
			lines = append(lines, m.styles.rowSelected.Render("▸ "+row))
		} else {
			lines = append(lines, m.styles.rowNormal.Render("  "+row))
		}
	}
	sel := items[cur]
	det := []string{
		m.styles.sectionTitle.Render(formatSats(sel.Sats)),
		m.styles.label.Render("Kind   ") + m.styles.value.Render(SanitizeText(sel.Kind)),
		m.styles.label.Render("Space  ") + m.styles.value.Render(firstNonEmpty(SanitizeText(sel.Space), "-")),
		m.styles.label.Render("Time   ") + m.styles.muted.Render(time.Unix(sel.CreatedAt, 0).Format("2006-01-02 15:04")),
	}
	if sel.TxID != "" {
		det = append(det, m.styles.label.Render("TxID   ")+m.styles.subtle.Render(truncateEllipsis(sel.TxID, max(detailW-9, 14))))
	}
	if m.showFundAddr {
		det = append(det, "", strings.Join(m.renderFundAddressBlock(detailW), "\n"))
	} else {
		det = append(det, "", m.styles.subtle.Render("y copy txid · f funding address"))
	}
	return strings.Join(lines, "\n"), strings.Join(det, "\n")
}
