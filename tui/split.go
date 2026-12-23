package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
)

const (
	masterDetailMinWidth = 100
	threeColMinWidth     = 108
	twoColFinderMinWidth = 80
)

// isSplitLayout returns true when the terminal is wide enough for a calm 2-column
// hairline-separated Master-Detail layout (Home tab & narrow fallback).
func (m Model) isSplitLayout(innerWidth int) bool {
	return innerWidth >= masterDetailMinWidth
}

// isThreeColLayout returns true when the terminal is wide enough for the 3-column
// Finder/lazygit layout: Scope Sidebar │ Main List │ Live Inspector.
func (m Model) isThreeColLayout(innerWidth int) bool {
	return innerWidth >= threeColMinWidth
}

// splitWidths returns the left and right column widths for 2-column layouts.
func (m Model) splitWidths(innerWidth int) (leftW, rightW int) {
	if !m.isSplitLayout(innerWidth) {
		return innerWidth, innerWidth
	}
	const sepWidth = 3 // " │ "
	usable := max(innerWidth-sepWidth, 40)
	leftW = (usable * 58) / 100
	rightW = usable - leftW
	return leftW, rightW
}

// threeColWidths calculates clean proportions for Sidebar │ Main List │ Live Inspector.
func (m Model) threeColWidths(innerWidth int) (sideW, mainW, detailW int) {
	if m.isThreeColLayout(innerWidth) {
		const seps = 6 // two " │ " dividers
		usable := max(innerWidth-seps, 60)
		sideW = clampInt((usable*19)/100, 19, 25)
		rem := usable - sideW
		mainW = (rem * 57) / 100
		detailW = rem - mainW
		return sideW, mainW, detailW
	}
	if innerWidth >= twoColFinderMinWidth {
		const sep = 3
		usable := max(innerWidth-sep, 50)
		if m.paneFocus == focusSidebar {
			sideW = clampInt((usable*30)/100, 20, 26)
			return sideW, usable - sideW, usable - sideW
		}
		mainW = (usable * 56) / 100
		return clampInt((usable*28)/100, 18, 24), mainW, usable - mainW
	}
	return innerWidth, innerWidth, innerWidth
}

// renderMasterDetail renders a 2-column hairline-split master + live right inspector.
func (m Model) renderMasterDetail(innerWidth, maxHeight int, master, detail string) string {
	if detail == "" {
		return master
	}
	if !m.isSplitLayout(innerWidth) {
		if !m.expanded {
			return master
		}
		return master + "\n\n" + m.styles.gutterAccent.Width(innerWidth).Render(detail)
	}

	leftW, rightW := m.splitWidths(innerWidth)
	leftBlock := lipgloss.NewStyle().Width(leftW).Render(master)
	rightBlock := lipgloss.NewStyle().Width(rightW).Render(detail)
	paneH := clampPaneHeight(max(lipgloss.Height(leftBlock), lipgloss.Height(rightBlock)), maxHeight)
	return lipgloss.JoinHorizontal(lipgloss.Top, leftBlock, m.verticalDivider(paneH, false), rightBlock)
}

// renderFinderLayout renders the unified 3-column Finder/lazygit layout:
// - >=108 cols: Sidebar │ Main List │ Live Inspector
// - 80..107 cols: Sidebar │ Main List (when Sidebar focused) OR Main List │ Inspector (when Main focused)
// - <80 cols: Active column only (with inline Enter detail drawer on Main)
func (m Model) renderFinderLayout(innerWidth, maxHeight int, sidebar, main, detail string) string {
	sideW, mainW, detailW := m.threeColWidths(innerWidth)

	if m.isThreeColLayout(innerWidth) {
		sBlock := lipgloss.NewStyle().Width(sideW).Render(sidebar)
		mBlock := lipgloss.NewStyle().Width(mainW).Render(main)
		dBlock := lipgloss.NewStyle().Width(detailW).Render(detail)
		paneH := clampPaneHeight(max(lipgloss.Height(sBlock), max(lipgloss.Height(mBlock), lipgloss.Height(dBlock))), maxHeight)
		div1 := m.verticalDivider(paneH, m.paneFocus == focusSidebar)
		div2 := m.verticalDivider(paneH, m.paneFocus == focusMain)
		return lipgloss.JoinHorizontal(lipgloss.Top, sBlock, div1, mBlock, div2, dBlock)
	}

	if innerWidth >= twoColFinderMinWidth {
		if m.paneFocus == focusSidebar {
			sBlock := lipgloss.NewStyle().Width(sideW).Render(sidebar)
			mBlock := lipgloss.NewStyle().Width(mainW).Render(main)
			paneH := clampPaneHeight(max(lipgloss.Height(sBlock), lipgloss.Height(mBlock)), maxHeight)
			return lipgloss.JoinHorizontal(lipgloss.Top, sBlock, m.verticalDivider(paneH, true), mBlock)
		}
		mBlock := lipgloss.NewStyle().Width(mainW).Render(main)
		dBlock := lipgloss.NewStyle().Width(detailW).Render(detail)
		paneH := clampPaneHeight(max(lipgloss.Height(mBlock), lipgloss.Height(dBlock)), maxHeight)
		return lipgloss.JoinHorizontal(lipgloss.Top, mBlock, m.verticalDivider(paneH, true), dBlock)
	}

	if m.paneFocus == focusSidebar {
		return sidebar
	}
	if m.expanded && detail != "" {
		return main + "\n\n" + m.styles.gutterAccent.Width(innerWidth).Render(detail)
	}
	return main
}

func (m Model) verticalDivider(height int, active bool) string {
	glyph := " │ "
	if noColorEnabled() {
		glyph = " | "
	}
	st := m.styles.hairline
	if active {
		st = m.styles.promptGlyph
	}
	rendered := st.Render(glyph)
	lines := make([]string, max(height, 1))
	for i := range lines {
		lines[i] = rendered
	}
	return strings.Join(lines, "\n")
}

func clampPaneHeight(paneH, maxHeight int) int {
	if maxHeight > 0 && paneH > maxHeight {
		paneH = maxHeight
	}
	return max(paneH, 1)
}

// sidebarEntry represents one selectable row or group header in a tab's left Finder column.
type sidebarEntry struct {
	Header string // non-empty for non-selectable group heading (e.g. "SYSTEM", "PROJECT SPACES")
	Label  string
	Count  string // optional right-aligned or inline count badge (e.g. "18", "PASS", "!1")
	Alert  bool   // amber/red emphasis when attention needed
}

func (m Model) renderSidebarColumn(width, maxHeight int, entries []sidebarEntry, activeIdx int, focused bool) string {
	var lines []string
	selIdx := 0
	for _, e := range entries {
		if e.Header != "" {
			if len(lines) > 0 {
				lines = append(lines, "")
			}
			hdrStyle := m.styles.subtle
			if focused {
				hdrStyle = m.styles.label
			}
			lines = append(lines, hdrStyle.Render(e.Header))
			continue
		}
		isActive := selIdx == activeIdx
		selIdx++

		countPart := ""
		if e.Count != "" {
			if e.Alert {
				countPart = " " + m.styles.badgeWarn.Render(e.Count)
			} else if isActive && focused {
				countPart = " " + m.styles.badgeWarn.Render(e.Count)
			} else {
				countPart = " " + m.styles.subtle.Render(e.Count)
			}
		}
		labelBudget := max(width-lipgloss.Width(countPart)-4, 8)
		lbl := truncateEllipsis(e.Label, labelBudget)

		switch {
		case isActive && focused:
			lines = append(lines, m.styles.rowSelected.Render("▸ "+lbl)+countPart)
		case isActive:
			lines = append(lines, m.styles.valueStrong.Render("● "+lbl)+countPart)
		default:
			lines = append(lines, m.styles.muted.Render("  "+lbl)+countPart)
		}
	}
	if maxHeight > 0 && len(lines) > maxHeight {
		lines = lines[:maxHeight]
	}
	return strings.Join(lines, "\n")
}
