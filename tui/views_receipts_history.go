package tui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
)

// unifiedAuditEntry merges agent tool traces, Brain reads/writes/unseals, and Space saves
// into one chronological Activity Log so users never have to guess between 3 audit tables.
type unifiedAuditEntry struct {
	Kind        string // TOOL | BRAIN | SAVE
	TimestampMS int64
	SortSeq     int64
	Agent       string
	Space       string
	Action      string
	Summary     string
	MetaLabel1  string
	MetaVal1    string
	MetaLabel2  string
	MetaVal2    string
	Token       string
	CopyLabel   string
	CopyValue   string
}

func (m Model) buildUnifiedActivityLog() []unifiedAuditEntry {
	out := make([]unifiedAuditEntry, 0, len(m.snap.Traces)+len(m.snap.AccessLog)+len(m.snap.Commits))
	for _, tr := range m.snap.Traces {
		action := firstNonEmpty(tr.ToolName, tr.EventKind, "tool")
		out = append(out, unifiedAuditEntry{
			Kind:        "TOOL",
			TimestampMS: tr.TimestampMS,
			SortSeq:     int64(tr.SessionSeq),
			Agent:       firstNonEmpty(tr.Client, "local"),
			Space:       firstNonEmpty(tr.Space, "default"),
			Action:      action,
			Summary:     firstNonEmpty(tr.Summary, action, tr.ID),
			MetaLabel1:  "PrevHash",
			MetaVal1:    tr.PrevTraceHash,
			MetaLabel2:  "Digests ",
			MetaVal2:    "in=" + truncateEllipsis(tr.InputDigest, 10) + " · out=" + truncateEllipsis(tr.OutputDigest, 10),
			CopyLabel:   "trace digest",
			CopyValue:   firstNonEmpty(tr.OutputDigest, tr.ID),
		})
	}
	for _, a := range m.snap.AccessLog {
		op := strings.ToUpper(firstNonEmpty(a.Op, "access"))
		out = append(out, unifiedAuditEntry{
			Kind:        "BRAIN",
			TimestampMS: a.TimeUnix * 1000,
			SortSeq:     a.ID,
			Agent:       firstNonEmpty(a.Client, "local"),
			Space:       firstNonEmpty(a.Space, "default"),
			Action:      op,
			Summary:     fmt.Sprintf("%s %s in %s", op, firstNonEmpty(a.Tool, "brain"), firstNonEmpty(a.Space, "default")),
			MetaLabel1:  "Tool    ",
			MetaVal1:    firstNonEmpty(a.Tool, "brain"),
			MetaLabel2:  "Entry   ",
			MetaVal2:    fmt.Sprintf("#%d (seq %d)", a.ID, a.Seq),
			Token:       a.Receipt,
			CopyLabel:   "access receipt",
			CopyValue:   firstNonEmpty(a.Receipt, a.Client+" "+a.Op+" "+a.Space),
		})
	}
	for _, c := range m.snap.Commits {
		out = append(out, unifiedAuditEntry{
			Kind:       "SAVE",
			SortSeq:    c.Seq,
			Agent:      firstNonEmpty(c.ModelID, "local"),
			Space:      firstNonEmpty(c.Space, "default"),
			Action:     "commit",
			Summary:    firstNonEmpty(c.Message, "(saved to space)"),
			MetaLabel1: "Commit  ",
			MetaVal1:   c.CommitHash,
			MetaLabel2: "Tree    ",
			MetaVal2:   c.TreeHash,
			CopyLabel:  "commit hash",
			CopyValue:  firstNonEmpty(c.CommitHash, c.TreeHash),
		})
	}
	slices.SortStableFunc(out, func(a, b unifiedAuditEntry) int {
		if a.TimestampMS != b.TimestampMS {
			if a.TimestampMS > b.TimestampMS {
				return -1
			}
			return 1
		}
		if a.SortSeq != b.SortSeq {
			if a.SortSeq > b.SortSeq {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Kind, b.Kind)
	})
	return out
}

func (m Model) renderReceiptsTab(width, height int) string {
	innerW := max(width-4, 52)
	sideW, mainW, detailW := m.threeColWidths(innerW)

	activity := m.buildUnifiedActivityLog()
	top := m.renderReceiptsStatusBar(innerW, len(activity))
	bodyH := max(height-3, 5)

	entries := []sidebarEntry{
		{Header: "RECEIPTS"},
		{Label: "Verdicts", Count: fmt.Sprintf("%d", len(m.snap.Receipts))},
		{Label: "Activity Log", Count: fmt.Sprintf("%d", len(activity))},
	}
	sidebar := m.renderSidebarColumn(sideW, bodyH, entries, m.receiptsSec, m.paneFocus == focusSidebar)

	var main, detail string
	if m.receiptsSec == 1 {
		main, detail = m.renderUnifiedActivityPane(activity, mainW, detailW, bodyH)
	} else {
		main, detail = m.renderReceiptsVerdictsPane(mainW, detailW, bodyH)
	}

	return lipgloss.NewStyle().Padding(0, 2).Render(top + "\n\n" + m.renderFinderLayout(innerW, bodyH, sidebar, main, detail))
}

func (m Model) renderReceiptsStatusBar(width, activityCount int) string {
	left := m.styles.sectionTitle.Render("Receipts") +
		m.styles.muted.Render(fmt.Sprintf("  %d signed verdicts · %d activity events", len(m.snap.Receipts), activityCount))
	right := m.styles.subtle.Render("←→ pane · p export HTML · / verify · y copy")
	if lipgloss.Width(left)+lipgloss.Width(right)+2 <= width {
		gap := max(width-lipgloss.Width(left)-lipgloss.Width(right), 2)
		return left + strings.Repeat(" ", gap) + right
	}
	return left
}

func (m Model) renderReceiptsVerdictsPane(mainW, detailW, maxHeight int) (main, detail string) {
	lines := []string{m.styles.sectionTitle.Render(fmt.Sprintf("Signed Verdicts & Receipts (%d)", len(m.snap.Receipts)))}
	if len(m.snap.Receipts) == 0 {
		lines = append(lines,
			"",
			m.styles.muted.Render("  No signed receipts recorded yet."),
			m.styles.value.Render("  Press ")+m.styles.keyHint.Render("/")+m.styles.value.Render(" to paste any nektarr1… token to verify offline, or ")+m.styles.keyHint.Render("p")+m.styles.value.Render(" to export an HTML receipt."),
		)
		return strings.Join(lines, "\n"), m.styles.muted.Render("Every rule check (PROVEN / DENIED) and Brain save produces a signed receipt you can verify offline without trusting any server.")
	}

	cur := clampInt(m.cursors[TabReceipts], 0, len(m.snap.Receipts)-1)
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
		m.styles.label.Render("Summary ") + m.styles.valueStrong.Render(truncateEllipsis(r.Summary, max(detailW*2, 48))),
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
	detailLines = append(detailLines, "", m.styles.subtle.Render("y copy full receipt · p export shareable HTML receipt"))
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

func (m Model) renderAuditKindBadge(kind string) string {
	switch kind {
	case "TOOL":
		return m.styles.badgeWarn.Render("[TOOL] ")
	case "BRAIN":
		return m.styles.badgeInfo.Render("[BRAIN]")
	default:
		return m.styles.badgeOK.Render("[SAVE] ")
	}
}

func (m Model) renderUnifiedActivityPane(entries []unifiedAuditEntry, mainW, detailW, maxHeight int) (main, detail string) {
	lines := []string{m.styles.sectionTitle.Render(fmt.Sprintf("Activity Log (%d)", len(entries)))}
	if len(entries) == 0 {
		lines = append(lines, "", m.styles.muted.Render("  No agent activity recorded yet — tool calls, Brain reads/writes, and saves appear here automatically."))
		return strings.Join(lines, "\n"), m.styles.muted.Render("One unified tamper-evident timeline of every tool call, Brain access, and Space save.")
	}

	cur := clampInt(m.cursors[TabReceipts], 0, len(entries)-1)
	maxRows := max(maxHeight-2, 3)
	start := max(cur-maxRows+1, 0)
	end := min(start+maxRows, len(entries))

	for i := start; i < end; i++ {
		e := entries[i]
		ts := "   —    "
		if e.TimestampMS > 0 {
			ts = time.UnixMilli(e.TimestampMS).Format("15:04:05")
		}
		row := fmt.Sprintf("%s %s %-8s %s",
			m.styles.subtle.Render(ts),
			m.renderAuditKindBadge(e.Kind),
			truncateEllipsis(e.Agent, 8),
			truncateEllipsis(e.Summary, max(mainW-28, 10)),
		)
		if i == cur && m.paneFocus == focusMain {
			lines = append(lines, m.styles.rowSelected.Render("▸ "+row))
		} else if i == cur {
			lines = append(lines, m.styles.valueStrong.Render("● "+row))
		} else {
			lines = append(lines, m.styles.rowNormal.Render("  "+row))
		}
	}

	sel := entries[cur]
	detailLines := []string{
		m.renderAuditKindBadge(sel.Kind) + "  " + m.styles.sectionTitle.Render(SanitizeText(sel.Space)),
		m.styles.label.Render("Agent   ") + m.styles.value.Render(SanitizeText(sel.Agent)+" · "+SanitizeText(sel.Action)),
		m.styles.label.Render("Summary ") + m.styles.valueStrong.Render(truncateEllipsis(sel.Summary, max(detailW*2, 48))),
	}
	if sel.MetaVal1 != "" {
		detailLines = append(detailLines, m.styles.label.Render(sel.MetaLabel1+" ")+m.styles.muted.Render(truncateEllipsis(sel.MetaVal1, max(detailW-10, 16))))
	}
	if sel.MetaVal2 != "" {
		detailLines = append(detailLines, m.styles.label.Render(sel.MetaLabel2+" ")+m.styles.muted.Render(truncateEllipsis(sel.MetaVal2, max(detailW-10, 16))))
	}
	if sel.Token != "" {
		detailLines = append(detailLines, m.styles.label.Render("Receipt ")+m.styles.keyHint.Render(truncateEllipsis(sel.Token, max(detailW-10, 16))))
	}
	detailLines = append(detailLines, "", m.styles.subtle.Render("y copy full hash / receipt"))
	return strings.Join(lines, "\n"), strings.Join(detailLines, "\n")
}
