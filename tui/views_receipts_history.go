package tui

import (
	"fmt"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
)

func (m Model) renderProofsTab(width, height int) string {
	innerW := max(width-4, 52)
	sideW, mainW, detailW := m.threeColWidths(innerW)

	verified := m.verifiedSessions()
	top := m.renderProofsStatusBar(innerW, len(verified))
	bodyH := max(height-3, 5)

	entries := []sidebarEntry{
		{Header: "PROOFS & AUDIT"},
		{Label: "Receipts", Count: fmt.Sprintf("%d", len(m.snap.Receipts))},
		{Label: "Proof Cards", Count: fmt.Sprintf("%d", len(verified))},
		{Label: "Traces", Count: fmt.Sprintf("%d", len(m.snap.Traces))},
		{Label: "Commits", Count: fmt.Sprintf("%d", len(m.snap.Commits))},
		{Label: "Access Log", Count: fmt.Sprintf("%d", len(m.snap.AccessLog))},
	}
	sidebar := m.renderSidebarColumn(sideW, bodyH, entries, m.proofsSec, m.paneFocus == focusSidebar)

	var main, detail string
	switch m.proofsSec {
	case 1:
		main, detail = m.renderProofCardsPane(verified, mainW, detailW, bodyH)
	case 2:
		main, detail = m.renderProofTracesPane(mainW, detailW, bodyH)
	case 3:
		main, detail = m.renderProofCommitsPane(mainW, detailW, bodyH)
	case 4:
		main, detail = m.renderProofAccessLogPane(mainW, detailW, bodyH)
	default:
		main, detail = m.renderProofReceiptsPane(mainW, detailW, bodyH)
	}

	return lipgloss.NewStyle().Padding(0, 2).Render(top + "\n\n" + m.renderFinderLayout(innerW, bodyH, sidebar, main, detail))
}

func (m Model) renderProofsStatusBar(width, verifiedCount int) string {
	left := m.styles.sectionTitle.Render("Proofs") +
		m.styles.muted.Render(fmt.Sprintf("  %d receipts · %d proof cards · %d traces", len(m.snap.Receipts), verifiedCount, len(m.snap.Traces)))
	right := m.styles.subtle.Render("←→ pane · p proof card · / verify · y copy")
	if lipgloss.Width(left)+lipgloss.Width(right)+2 <= width {
		gap := max(width-lipgloss.Width(left)-lipgloss.Width(right), 2)
		return left + strings.Repeat(" ", gap) + right
	}
	return left
}

func (m Model) renderProofReceiptsPane(mainW, detailW, maxHeight int) (main, detail string) {
	lines := []string{m.styles.sectionTitle.Render(fmt.Sprintf("Receipts (%d)", len(m.snap.Receipts)))}
	if len(m.snap.Receipts) == 0 {
		lines = append(lines,
			"",
			m.styles.muted.Render("  No signed receipts recorded yet."),
			m.styles.value.Render("  Press ")+m.styles.keyHint.Render("/")+m.styles.value.Render(" to paste any nektarr1… token to verify offline."),
		)
		return strings.Join(lines, "\n"), m.styles.muted.Render("Offline receipts prove a rule verdict or Brain save without trusting any server.")
	}

	cur := clampInt(m.cursors[TabProofs], 0, len(m.snap.Receipts)-1)
	maxRows := max(maxHeight-2, 3)
	start := max(cur-maxRows+1, 0)
	end := min(start+maxRows, len(m.snap.Receipts))

	for i := start; i < end; i++ {
		r := m.snap.Receipts[i]
		ts := "—"
		if r.TimestampMS > 0 {
			ts = time.UnixMilli(r.TimestampMS).Format("15:04:05")
		}
		row := fmt.Sprintf("%s %s %s",
			m.styles.subtle.Render(ts),
			m.renderVerdictBadge(r.Verdict),
			truncateEllipsis(firstNonEmpty(r.Summary, r.Space, r.ID), max(mainW-26, 10)),
		)
		if i == cur && m.paneFocus == focusMain {
			lines = append(lines, m.styles.rowSelected.Render("▸ "+row))
		} else if i == cur {
			lines = append(lines, m.styles.valueStrong.Render("● "+row))
		} else {
			lines = append(lines, m.styles.rowNormal.Render("  "+row))
		}
	}

	r := m.snap.Receipts[cur]
	detailLines := []string{
		m.styles.sectionTitle.Render("Receipt · "+truncateEllipsis(r.ID, 18)) + "  " + m.renderVerdictBadge(r.Verdict),
		m.styles.label.Render("Space   ") + m.styles.value.Render(fmt.Sprintf("%s #%d", SanitizeText(r.Space), r.Seq)),
		m.styles.label.Render("Summary ") + m.styles.valueStrong.Render(truncateEllipsis(r.Summary, max(detailW-10, 16))),
	}
	if r.Token != "" {
		detailLines = append(detailLines, m.styles.label.Render("Token   ")+m.styles.keyHint.Render(truncateEllipsis(r.Token, max(detailW-10, 16))))
	}
	if r.PostStateRoot != "" {
		detailLines = append(detailLines, m.styles.label.Render("Root    ")+m.styles.muted.Render(truncateEllipsis(r.PostStateRoot, max(detailW-10, 16))))
	}
	if r.AnchorTxID != "" {
		detailLines = append(detailLines, m.styles.label.Render("Anchor  ")+m.styles.badgeOK.Render(truncateEllipsis(r.AnchorTxID, max(detailW-10, 16))))
	}
	detailLines = append(detailLines, "", m.styles.subtle.Render("y copy full receipt · p open Proof Card"))
	return strings.Join(lines, "\n"), strings.Join(detailLines, "\n")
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

func (m Model) renderProofCardsPane(verified []SessionItem, mainW, detailW, maxHeight int) (main, detail string) {
	lines := []string{m.styles.sectionTitle.Render(fmt.Sprintf("Proof Cards (%d)", len(verified)))}
	if len(verified) == 0 {
		lines = append(lines, "", m.styles.muted.Render("  No verified work sessions ready yet — run `nektar demo -open`."))
		return strings.Join(lines, "\n"), m.styles.muted.Render("Press p to open your latest self-verifying offline .proof.html Proof Card.")
	}
	cur := clampInt(m.cursors[TabProofs], 0, len(verified)-1)
	maxRows := max(maxHeight-2, 3)
	start := max(cur-maxRows+1, 0)
	end := min(start+maxRows, len(verified))
	for i := start; i < end; i++ {
		s := verified[i]
		title := firstNonEmpty(s.PromptGoal, s.OutcomeSummary, s.Space)
		if isLikelyUUID(title) {
			title = firstNonEmpty(s.Space, "verified session")
		}
		row := fmt.Sprintf("%-8s %s",
			truncateEllipsis(firstNonEmpty(s.Client, "agent"), 8),
			truncateEllipsis(title, max(mainW-13, 12)),
		)
		if i == cur && m.paneFocus == focusMain {
			lines = append(lines, m.styles.rowSelected.Render("▸ "+row))
		} else if i == cur {
			lines = append(lines, m.styles.valueStrong.Render("● "+row))
		} else {
			lines = append(lines, m.styles.rowNormal.Render("  "+row))
		}
	}
	sel := verified[cur]
	detail = m.renderSessionDetailBody(sel, detailW) + "\n\n" +
		m.styles.keyHint.Render("p") + m.styles.muted.Render(" open offline .proof.html Proof Card")
	return strings.Join(lines, "\n"), detail
}

func (m Model) renderProofTracesPane(mainW, detailW, maxHeight int) (main, detail string) {
	lines := []string{m.styles.sectionTitle.Render(fmt.Sprintf("Hash-Chained Traces (%d)", len(m.snap.Traces)))}
	if len(m.snap.Traces) == 0 {
		lines = append(lines, "", m.styles.muted.Render("  No trace transitions yet — connected agent hooks append here automatically."))
		return strings.Join(lines, "\n"), m.styles.muted.Render("Every agent tool transition is hash-chained locally for tamper-evident auditability.")
	}
	cur := clampInt(m.cursors[TabProofs], 0, len(m.snap.Traces)-1)
	maxRows := max(maxHeight-2, 3)
	start := max(cur-maxRows+1, 0)
	end := min(start+maxRows, len(m.snap.Traces))

	for i := start; i < end; i++ {
		tr := m.snap.Traces[i]
		ts := "—"
		if tr.TimestampMS > 0 {
			ts = time.UnixMilli(tr.TimestampMS).Format("15:04:05")
		}
		row := fmt.Sprintf("%s %-8s %s",
			m.styles.subtle.Render(ts),
			truncateEllipsis(firstNonEmpty(tr.ToolName, tr.EventKind), 8),
			truncateEllipsis(firstNonEmpty(tr.Summary, tr.ID), max(mainW-22, 10)),
		)
		if i == cur && m.paneFocus == focusMain {
			lines = append(lines, m.styles.rowSelected.Render("▸ "+row))
		} else if i == cur {
			lines = append(lines, m.styles.valueStrong.Render("● "+row))
		} else {
			lines = append(lines, m.styles.rowNormal.Render("  "+row))
		}
	}
	tr := m.snap.Traces[cur]
	detail = strings.Join([]string{
		m.styles.sectionTitle.Render(fmt.Sprintf("Trace #%d · %s", tr.SessionSeq, SanitizeText(tr.Space))),
		m.styles.label.Render("Agent    ") + m.styles.value.Render(firstNonEmpty(SanitizeText(tr.Client), "local")+" · "+firstNonEmpty(SanitizeText(tr.EventKind), "event")),
		m.styles.label.Render("Summary  ") + m.styles.valueStrong.Render(truncateEllipsis(firstNonEmpty(tr.Summary, tr.EventKind), max(detailW-12, 16))),
		m.styles.label.Render("PrevHash ") + m.styles.muted.Render(truncateEllipsis(tr.PrevTraceHash, max(detailW-12, 16))),
		m.styles.label.Render("Digests  ") + m.styles.muted.Render("in="+truncateEllipsis(tr.InputDigest, 10)+" · out="+truncateEllipsis(tr.OutputDigest, 10)),
	}, "\n")
	return strings.Join(lines, "\n"), detail
}

func (m Model) renderProofCommitsPane(mainW, detailW, maxHeight int) (main, detail string) {
	lines := []string{m.styles.sectionTitle.Render(fmt.Sprintf("Space Commits (%d)", len(m.snap.Commits)))}
	if len(m.snap.Commits) == 0 {
		lines = append(lines, "", m.styles.muted.Render("  No commits recorded yet."))
		return strings.Join(lines, "\n"), m.styles.muted.Render("Brain Spaces record Git-style DAG commits for every note update.")
	}
	cur := clampInt(m.cursors[TabProofs], 0, len(m.snap.Commits)-1)
	maxRows := max(maxHeight-2, 3)
	start := max(cur-maxRows+1, 0)
	end := min(start+maxRows, len(m.snap.Commits))

	for i := start; i < end; i++ {
		c := m.snap.Commits[i]
		row := fmt.Sprintf("%-8s %-10s %s",
			m.styles.keyHint.Render(truncateEllipsis(c.CommitHash, 8)),
			truncateEllipsis(c.Space, 10),
			truncateEllipsis(firstNonEmpty(c.Message, "(commit)"), max(mainW-24, 10)),
		)
		if i == cur && m.paneFocus == focusMain {
			lines = append(lines, m.styles.rowSelected.Render("▸ "+row))
		} else if i == cur {
			lines = append(lines, m.styles.valueStrong.Render("● "+row))
		} else {
			lines = append(lines, m.styles.rowNormal.Render("  "+row))
		}
	}
	c := m.snap.Commits[cur]
	detail = strings.Join([]string{
		m.styles.sectionTitle.Render("Commit · " + truncateEllipsis(c.CommitHash, 18)),
		m.styles.label.Render("Space  ") + m.styles.value.Render(SanitizeText(c.Space)+" ("+firstNonEmpty(SanitizeText(c.Branch), "main")+")"),
		m.styles.label.Render("Tree   ") + m.styles.muted.Render(truncateEllipsis(c.TreeHash, max(detailW-10, 16))),
		m.styles.label.Render("Model  ") + m.styles.value.Render(firstNonEmpty(SanitizeText(c.ModelID), "local")),
		m.styles.label.Render("Note   ") + m.styles.valueStrong.Render(truncateEllipsis(firstNonEmpty(c.Message, "(commit)"), max(detailW-10, 16))),
	}, "\n")
	return strings.Join(lines, "\n"), detail
}

func (m Model) renderProofAccessLogPane(mainW, detailW, maxHeight int) (main, detail string) {
	lines := []string{m.styles.sectionTitle.Render(fmt.Sprintf("Access Log (%d)", len(m.snap.AccessLog)))}
	if len(m.snap.AccessLog) == 0 {
		lines = append(lines, "", m.styles.muted.Render("  No Brain access events recorded yet."))
		return strings.Join(lines, "\n"), m.styles.muted.Render("Every read, write, unseal, and export is logged locally.")
	}
	cur := clampInt(m.cursors[TabProofs], 0, len(m.snap.AccessLog)-1)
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
		row := fmt.Sprintf("%s %s %-10s %s",
			m.styles.subtle.Render(ts),
			opBadge,
			truncateEllipsis(firstNonEmpty(a.Client, "local"), 10),
			truncateEllipsis(firstNonEmpty(a.Space, "default"), max(mainW-30, 10)),
		)
		if i == cur && m.paneFocus == focusMain {
			lines = append(lines, m.styles.rowSelected.Render("▸ "+row))
		} else if i == cur {
			lines = append(lines, m.styles.valueStrong.Render("● "+row))
		} else {
			lines = append(lines, m.styles.rowNormal.Render("  "+row))
		}
	}
	a := m.snap.AccessLog[cur]
	detailLines := []string{
		m.styles.sectionTitle.Render(fmt.Sprintf("Access #%d", a.ID)),
		m.styles.label.Render("Op      ") + m.styles.badgeInfo.Render(strings.ToUpper(SanitizeText(a.Op))),
		m.styles.label.Render("Client  ") + m.styles.value.Render(firstNonEmpty(SanitizeText(a.Client), "local")),
		m.styles.label.Render("Space   ") + m.styles.value.Render(fmt.Sprintf("%s #%d", firstNonEmpty(SanitizeText(a.Space), "default"), a.Seq)),
		m.styles.label.Render("Tool    ") + m.styles.muted.Render(firstNonEmpty(SanitizeText(a.Tool), "brain")),
	}
	if a.Receipt != "" {
		detailLines = append(detailLines, m.styles.label.Render("Receipt ")+m.styles.keyHint.Render(truncateEllipsis(a.Receipt, max(detailW-10, 16))))
	}
	return strings.Join(lines, "\n"), strings.Join(detailLines, "\n")
}
