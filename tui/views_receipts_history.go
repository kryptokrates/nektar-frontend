package tui

import (
	"fmt"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
)

func (m Model) renderReceiptsTab(width, height int) string {
	innerW := max(width-4, 52)
	verified := m.verifiedSessions()

	sub0 := m.styles.muted.Render(fmt.Sprintf("○ Verdicts & Tokens (%d)", len(m.snap.Receipts)))
	sub1 := m.styles.muted.Render(fmt.Sprintf("○ Proof Cards (%d)", len(verified)))
	if m.receiptsSubView == 0 {
		sub0 = m.styles.badgeWarn.Render(fmt.Sprintf("● Verdicts & Tokens (%d)", len(m.snap.Receipts)))
	} else {
		sub1 = m.styles.badgeWarn.Render(fmt.Sprintf("● Proof Cards (%d)", len(verified)))
	}
	left := sub0 + "  " + sub1
	right := m.styles.subtle.Render("p proof · y copy · Enter detail · v view")
	gap := max(innerW-lipgloss.Width(left)-lipgloss.Width(right), 2)
	top := left + strings.Repeat(" ", gap) + right

	listH := max(height-3, 5)
	var body string
	if m.receiptsSubView == 1 {
		body = m.renderVerifiedProofSessions(verified, innerW, listH)
	} else {
		body = m.renderReceiptsList(innerW, listH)
	}
	return lipgloss.NewStyle().Padding(0, 2).Render(top + "\n\n" + body)
}

func (m Model) renderReceiptsList(width, maxHeight int) string {
	leftW, rightW := m.splitWidths(width)
	lines := []string{m.styles.sectionTitle.Render(fmt.Sprintf("Signed Receipts & Verdicts (%d)", len(m.snap.Receipts)))}
	if len(m.snap.Receipts) == 0 {
		lines = append(lines,
			m.styles.muted.Render("  No signed receipts recorded yet."),
			m.styles.value.Render("  Press ")+m.styles.keyHint.Render("/")+m.styles.value.Render(" and paste any ")+m.styles.keyHint.Render("nektarr1…")+m.styles.value.Render(" token to verify offline, or run `nektar demo -open`."),
		)
		return strings.Join(lines, "\n")
	}

	cur := clampInt(m.cursors[TabReceipts], 0, len(m.snap.Receipts)-1)
	maxRows := max(maxHeight-2, 3)
	if !m.isSplitLayout(width) && m.expanded {
		maxRows = max(maxRows-6, 2)
	}
	start := max(cur-maxRows+1, 0)
	end := min(start+maxRows, len(m.snap.Receipts))

	for i := start; i < end; i++ {
		r := m.snap.Receipts[i]
		ts := "—"
		if r.TimestampMS > 0 {
			ts = time.UnixMilli(r.TimestampMS).Format("15:04:05")
		}
		row := fmt.Sprintf("%s %s %-10s %s",
			m.styles.subtle.Render(ts),
			m.renderVerdictBadge(r.Verdict),
			truncateEllipsis(r.Space, 10),
			truncateEllipsis(firstNonEmpty(r.Summary, r.ID), max(leftW-38, 12)),
		)
		if i == cur {
			lines = append(lines, m.styles.rowSelected.Render("▸ "+row))
		} else {
			lines = append(lines, m.styles.rowNormal.Render("  "+row))
		}
	}

	r := m.snap.Receipts[cur]
	detailLines := []string{
		m.styles.sectionTitle.Render("Receipt · "+truncateEllipsis(r.ID, 22)) + "  " + m.renderVerdictBadge(r.Verdict),
		m.styles.label.Render("Space   ") + m.styles.value.Render(fmt.Sprintf("%s #%d", SanitizeText(r.Space), r.Seq)),
		m.styles.label.Render("Summary ") + m.styles.valueStrong.Render(truncateEllipsis(r.Summary, max(rightW-10, 16))),
	}
	if r.Token != "" {
		detailLines = append(detailLines, m.styles.label.Render("Token   ")+m.styles.keyHint.Render(truncateEllipsis(r.Token, max(rightW-10, 18))))
	}
	if r.PostStateRoot != "" {
		detailLines = append(detailLines, m.styles.label.Render("Root    ")+m.styles.muted.Render(truncateEllipsis(r.PostStateRoot, max(rightW-10, 18))))
	}
	if r.AnchorTxID != "" {
		detailLines = append(detailLines, m.styles.label.Render("Anchor  ")+m.styles.badgeOK.Render(truncateEllipsis(r.AnchorTxID, max(rightW-10, 18))))
	}
	detailLines = append(detailLines, "", m.styles.subtle.Render("Press y to copy full receipt · p for Proof Card"))
	return m.renderMasterDetail(width, maxHeight, strings.Join(lines, "\n"), strings.Join(detailLines, "\n"))
}

func (m Model) renderVerdictBadge(verdict string) string {
	switch strings.ToUpper(strings.TrimSpace(verdict)) {
	case "PROVEN":
		return m.styles.badgeOK.Render("[PROVEN]    ")
	case "DENIED":
		return m.styles.badgeBad.Render("[DENIED]    ")
	case "UNPROVABLE":
		return m.styles.badgeWarn.Render("[UNPROVABLE]")
	default:
		return m.styles.badgeInfo.Render("[RECORDED]  ")
	}
}

func (m Model) renderVerifiedProofSessions(verified []SessionItem, width, maxHeight int) string {
	lines := []string{m.styles.sectionTitle.Render(fmt.Sprintf("Proof Cards (%d)", len(verified)))}
	if len(verified) == 0 {
		lines = append(lines, m.styles.muted.Render("  No verified work sessions ready yet — run `nektar share -open` or `nektar demo -open`."))
		return strings.Join(lines, "\n")
	}
	cur := clampInt(m.cursors[TabReceipts], 0, len(verified)-1)
	maxRows := max(maxHeight-3, 3)
	for i := 0; i < min(len(verified), maxRows); i++ {
		s := verified[i]
		row := fmt.Sprintf("%-12s  %-14s  %s",
			truncateEllipsis(firstNonEmpty(s.Client, "agent"), 12),
			truncateEllipsis(firstNonEmpty(s.Space, "default"), 14),
			truncateEllipsis(firstNonEmpty(s.PromptGoal, s.OutcomeSummary, s.SessionID), max(width-36, 16)),
		)
		if i == cur {
			lines = append(lines, m.styles.rowSelected.Render("▸ "+row))
		} else {
			lines = append(lines, m.styles.rowNormal.Render("  "+row))
		}
	}
	lines = append(lines, "", m.styles.subtle.Render("  Press p to open latest self-verifying .proof.html Proof Card"))
	return strings.Join(lines, "\n")
}

func (m Model) renderHistoryTab(width, height int) string {
	innerW := max(width-4, 52)
	labels := []string{
		fmt.Sprintf("Traces (%d)", len(m.snap.Traces)),
		fmt.Sprintf("Commits (%d)", len(m.snap.Commits)),
		fmt.Sprintf("Access (%d)", len(m.snap.AccessLog)),
	}
	pills := make([]string, 0, len(labels))
	for i, lbl := range labels {
		if i == m.historySubView {
			pills = append(pills, m.styles.badgeWarn.Render("● "+lbl))
		} else {
			pills = append(pills, m.styles.muted.Render("○ "+lbl))
		}
	}
	left := strings.Join(pills, "  ")
	right := m.styles.subtle.Render("v switch · Enter hashes · y copy")
	gap := max(innerW-lipgloss.Width(left)-lipgloss.Width(right), 2)
	top := left + strings.Repeat(" ", gap) + right

	listH := max(height-3, 5)
	var body string
	switch m.historySubView {
	case 1:
		body = m.renderHistoryCommits(innerW, listH)
	case 2:
		body = m.renderHistoryAccessLog(innerW, listH)
	default:
		body = m.renderHistoryTraces(innerW, listH)
	}
	return lipgloss.NewStyle().Padding(0, 2).Render(top + "\n\n" + body)
}

func (m Model) renderHistoryTraces(width, maxHeight int) string {
	leftW, rightW := m.splitWidths(width)
	lines := []string{m.styles.sectionTitle.Render(fmt.Sprintf("Hash-Chained Traces (%d)", len(m.snap.Traces)))}
	if len(m.snap.Traces) == 0 {
		lines = append(lines, m.styles.muted.Render("  No trace transitions yet — connected agent hooks append here automatically."))
		return strings.Join(lines, "\n")
	}

	cur := clampInt(m.cursors[TabHistory], 0, len(m.snap.Traces)-1)
	maxRows := max(maxHeight-2, 3)
	if !m.isSplitLayout(width) && m.expanded {
		maxRows = max(maxRows-6, 2)
	}
	start := max(cur-maxRows+1, 0)
	end := min(start+maxRows, len(m.snap.Traces))

	for i := start; i < end; i++ {
		tr := m.snap.Traces[i]
		ts := "—"
		if tr.TimestampMS > 0 {
			ts = time.UnixMilli(tr.TimestampMS).Format("15:04:05")
		}
		row := fmt.Sprintf("%s %-10s %-10s %s",
			m.styles.subtle.Render(ts),
			truncateEllipsis(firstNonEmpty(tr.Client, "local"), 10),
			truncateEllipsis(firstNonEmpty(tr.ToolName, tr.EventKind), 10),
			truncateEllipsis(firstNonEmpty(tr.Summary, tr.ID), max(leftW-34, 12)),
		)
		if i == cur {
			lines = append(lines, m.styles.rowSelected.Render("▸ "+row))
		} else {
			lines = append(lines, m.styles.rowNormal.Render("  "+row))
		}
	}

	tr := m.snap.Traces[cur]
	detail := strings.Join([]string{
		m.styles.sectionTitle.Render(fmt.Sprintf("Trace #%d · %s", tr.SessionSeq, SanitizeText(tr.Space))),
		m.styles.label.Render("Agent    ") + m.styles.value.Render(firstNonEmpty(SanitizeText(tr.Client), "local")+" · "+firstNonEmpty(SanitizeText(tr.EventKind), "event")),
		m.styles.label.Render("Summary  ") + m.styles.valueStrong.Render(truncateEllipsis(firstNonEmpty(tr.Summary, tr.EventKind), max(rightW-12, 16))),
		m.styles.label.Render("PrevHash ") + m.styles.muted.Render(truncateEllipsis(tr.PrevTraceHash, max(rightW-12, 16))),
		m.styles.label.Render("Digests  ") + m.styles.muted.Render("in="+truncateEllipsis(tr.InputDigest, 12)+" · out="+truncateEllipsis(tr.OutputDigest, 12)),
	}, "\n")
	return m.renderMasterDetail(width, maxHeight, strings.Join(lines, "\n"), detail)
}

func (m Model) renderHistoryCommits(width, maxHeight int) string {
	leftW, rightW := m.splitWidths(width)
	lines := []string{m.styles.sectionTitle.Render(fmt.Sprintf("Space Commits (%d)", len(m.snap.Commits)))}
	if len(m.snap.Commits) == 0 {
		lines = append(lines, m.styles.muted.Render("  No commits recorded yet."))
		return strings.Join(lines, "\n")
	}

	cur := clampInt(m.cursors[TabHistory], 0, len(m.snap.Commits)-1)
	maxRows := max(maxHeight-2, 3)
	if !m.isSplitLayout(width) && m.expanded {
		maxRows = max(maxRows-5, 2)
	}
	start := max(cur-maxRows+1, 0)
	end := min(start+maxRows, len(m.snap.Commits))

	for i := start; i < end; i++ {
		c := m.snap.Commits[i]
		row := fmt.Sprintf("%-10s %-12s %s",
			m.styles.keyHint.Render(truncateEllipsis(c.CommitHash, 10)),
			truncateEllipsis(c.Space, 12),
			truncateEllipsis(firstNonEmpty(c.Message, "(commit)"), max(leftW-28, 12)),
		)
		if i == cur {
			lines = append(lines, m.styles.rowSelected.Render("▸ "+row))
		} else {
			lines = append(lines, m.styles.rowNormal.Render("  "+row))
		}
	}

	c := m.snap.Commits[cur]
	detail := strings.Join([]string{
		m.styles.sectionTitle.Render("Commit · " + truncateEllipsis(c.CommitHash, 22)),
		m.styles.label.Render("Space  ") + m.styles.value.Render(SanitizeText(c.Space)+" ("+firstNonEmpty(SanitizeText(c.Branch), "main")+")"),
		m.styles.label.Render("Tree   ") + m.styles.muted.Render(truncateEllipsis(c.TreeHash, max(rightW-10, 16))),
		m.styles.label.Render("Model  ") + m.styles.value.Render(firstNonEmpty(SanitizeText(c.ModelID), "local")),
		m.styles.label.Render("Note   ") + m.styles.valueStrong.Render(truncateEllipsis(firstNonEmpty(c.Message, "(commit)"), max(rightW-10, 16))),
	}, "\n")
	return m.renderMasterDetail(width, maxHeight, strings.Join(lines, "\n"), detail)
}

func (m Model) renderHistoryAccessLog(width, maxHeight int) string {
	lines := []string{m.styles.sectionTitle.Render(fmt.Sprintf("Access Log (%d)", len(m.snap.AccessLog)))}
	if len(m.snap.AccessLog) == 0 {
		lines = append(lines, m.styles.muted.Render("  No Brain access events recorded yet."))
		return strings.Join(lines, "\n")
	}

	cur := clampInt(m.cursors[TabHistory], 0, len(m.snap.AccessLog)-1)
	maxRows := max(maxHeight-2, 3)
	start := max(cur-maxRows+1, 0)
	end := min(start+maxRows, len(m.snap.AccessLog))

	for i := start; i < end; i++ {
		a := m.snap.AccessLog[i]
		ts := "—"
		if a.TimeUnix > 0 {
			ts = time.Unix(a.TimeUnix, 0).Format("15:04:05")
		}
		opBadge := m.styles.badgeInfo.Render(fmt.Sprintf("%-6s", strings.ToUpper(truncateEllipsis(a.Op, 6))))
		row := fmt.Sprintf("%s  %s  %-14s  %-14s  %s",
			m.styles.subtle.Render(ts),
			opBadge,
			truncateEllipsis(firstNonEmpty(a.Client, "local"), 14),
			truncateEllipsis(firstNonEmpty(a.Space, "default"), 14),
			truncateEllipsis(firstNonEmpty(a.Tool, a.Receipt), max(width-56, 14)),
		)
		if i == cur {
			lines = append(lines, m.styles.rowSelected.Render("▸ "+row))
		} else {
			lines = append(lines, m.styles.rowNormal.Render("  "+row))
		}
	}
	return strings.Join(lines, "\n")
}
