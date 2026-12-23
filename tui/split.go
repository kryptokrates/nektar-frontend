package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
)

const masterDetailMinWidth = 100

// isSplitLayout returns true when the terminal is wide enough for a calm 60/40
// hairline-separated Master-Detail layout (gh dash / lazygit style).
func (m Model) isSplitLayout(innerWidth int) bool {
	return innerWidth >= masterDetailMinWidth
}

// splitWidths returns the left (master list) and right (live inspector) column widths.
// When narrow (<100 cols), both equal innerWidth for clean single-column rendering.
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

// renderMasterDetail renders a 60/40 hairline-split master + live right inspector on
// wide terminals, or falls back to single-column + inline Enter drawer on narrow terminals.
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

	paneH := max(lipgloss.Height(leftBlock), lipgloss.Height(rightBlock))
	if maxHeight > 0 && paneH > maxHeight {
		paneH = maxHeight
	}
	paneH = max(paneH, 1)

	sepGlyph := " │ "
	if noColorEnabled() {
		sepGlyph = " | "
	}
	sepLines := make([]string, paneH)
	renderedSep := m.styles.hairline.Render(sepGlyph)
	for i := range sepLines {
		sepLines[i] = renderedSep
	}
	divider := strings.Join(sepLines, "\n")

	return lipgloss.JoinHorizontal(lipgloss.Top, leftBlock, divider, rightBlock)
}
