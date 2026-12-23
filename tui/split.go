package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
)

// narrowSplitThreshold is the outer terminal width (88 cols; innerWidth = width - 4 = 84)
// below which narrow IDE split terminals (Cursor/VS Code) automatically expand the
// selected item's detail inline beneath the list — requiring zero 'o' toggle.
const (
	narrowSplitThreshold = 88
	innerSplitMinWidth   = narrowSplitThreshold - 4
)

func (m Model) isSplitLayout(innerWidth int) bool {
	return innerWidth >= innerSplitMinWidth
}

func (m Model) splitWidthsPct(innerWidth, leftPct int) (leftW, rightW int) {
	if !m.isSplitLayout(innerWidth) {
		return innerWidth, innerWidth
	}
	const sepWidth = 3 // " │ "
	usable := max(innerWidth-sepWidth, 40)
	pct := clampInt(leftPct, 30, 70)
	leftW = (usable * pct) / 100
	rightW = usable - leftW
	return leftW, rightW
}

// renderTwoPane renders a flat 2-column hairline Master-Detail view at >=88 outer cols,
// and auto-expands the selected item's detail inline below 88 cols with zero toggles.
func (m Model) renderTwoPane(innerWidth, maxHeight, leftPct int, master, detail string) string {
	if strings.TrimSpace(detail) == "" {
		return capLines(master, maxHeight)
	}
	if !m.isSplitLayout(innerWidth) {
		if maxHeight <= 8 {
			return capLines(master+"\n\n"+m.styles.gutterAccent.Width(max(innerWidth-2, 20)).Render(detail), maxHeight)
		}
		detailLines := strings.Split(detail, "\n")
		detailBudget := clampInt(len(detailLines)+1, 4, max(maxHeight*45/100, 5))
		masterBudget := max(maxHeight-detailBudget-1, 4)
		top := capLines(master, masterBudget)
		bot := m.styles.gutterAccent.Width(max(innerWidth-2, 20)).Render(capLines(detail, detailBudget))
		return top + "\n\n" + bot
	}

	leftW, rightW := m.splitWidthsPct(innerWidth, leftPct)
	leftBlock := lipgloss.NewStyle().Width(leftW).Render(capLines(master, maxHeight))
	rightBlock := lipgloss.NewStyle().Width(rightW).Render(capLines(detail, maxHeight))
	paneH := clampPaneHeight(max(lipgloss.Height(leftBlock), lipgloss.Height(rightBlock)), maxHeight)
	return lipgloss.JoinHorizontal(lipgloss.Top, leftBlock, m.verticalDivider(paneH), rightBlock)
}

func (m Model) verticalDivider(height int) string {
	glyph := " │ "
	if noColorEnabled() {
		glyph = " | "
	}
	rendered := m.styles.hairline.Render(glyph)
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
