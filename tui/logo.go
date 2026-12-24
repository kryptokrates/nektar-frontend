package tui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
)

// mascotGridOpen is rasterized directly from site/logo.svg (the iconic tilted amber
// honey blob with its top-right floating bubble, two round dark eyes, and wide smile)
// on a 24x24 square pixel grid rendered as 12 half-block terminal rows.
var mascotGridOpen = []string{
	".................OOO....",
	".........AAAA...OOOOO...",
	"........AAAAAAA.OOOOOO..",
	"........AAAAAAAAOOOOOO..",
	".......AAAAAAAAAAOOOO...",
	".......AAAAAAAAAAAOO....",
	"......AAAAAAAAAAAAA.....",
	"......AAAAAAAAAAAAAA....",
	".....AAAAAAAAAAAAAAAA...",
	"....AAAAEEEAAAEEEAAAAA..",
	"...AAAAAEEEAAAEEEAAAAA..",
	"...AAAAAAAAAAAAAAAAAA...",
	"..AAAAAAAAAAAAAAAAAAA...",
	"..AAAAAAAAAAAAAAAAAA....",
	"..AAAAAASSAAAASSAAA.....",
	"..AAAAAAASSSSSSSAA......",
	"...AAAAAAAASSSAAA.......",
	"...AAAAAAAAAAAAAA.......",
	"...AAAAAAAAAAAAA........",
	"....AAAAAAAAAAAA........",
	".....AAAAAAAAAA.........",
	"......AAAAAAAA..........",
	"........AAAAA...........",
	"........................",
}

// mascotGridBlink renders the friendly mid-intro blink frame on the exact same silhouette.
var mascotGridBlink = []string{
	".................OOO....",
	".........AAAA...OOOOO...",
	"........AAAAAAA.OOOOOO..",
	"........AAAAAAAAOOOOOO..",
	".......AAAAAAAAAAOOOO...",
	".......AAAAAAAAAAAOO....",
	"......AAAAAAAAAAAAA.....",
	"......AAAAAAAAAAAAAA....",
	".....AAAAAAAAAAAAAAAA...",
	"....AAAAAAAAAAAAAAAAAA..",
	"...AAAAAEEEAAAEEEAAAAA..",
	"...AAAAAAAAAAAAAAAAAA...",
	"..AAAAAAAAAAAAAAAAAAA...",
	"..AAAAAAAAAAAAAAAAAA....",
	"..AAAAAASSAAAASSAAA.....",
	"..AAAAAAASSSSSSSAA......",
	"...AAAAAAAASSSAAA.......",
	"...AAAAAAAAAAAAAA.......",
	"...AAAAAAAAAAAAA........",
	"....AAAAAAAAAAAA........",
	".....AAAAAAAAAA.........",
	"......AAAAAAAA..........",
	"........AAAAA...........",
	"........................",
}

// miniMascotGrid renders a compact 14x12 pixel (6 terminal rows) emblem matching site/logo.svg
// for 1-shot `nektar -p` pulse summaries.
var miniMascotGrid = []string{
	".........OOO..",
	"....AAAAOOOOO.",
	"....AAAAAOOOO.",
	"...AAAAAAAOO..",
	"...AAAAAAAAA..",
	"..AAAEAAAEAA..",
	"..AAAAAAAAAA..",
	".AAAAAAAAAA...",
	".AAASAAASAA...",
	"..AAASSSAA....",
	"...AAAAAA.....",
	"....AAAA......",
}

const introTotalFrames = 14

func renderHalfBlockGrid(grid []string, frame int, animated, plain bool) string {
	var out strings.Builder
	for row := 0; row+1 < len(grid); row += 2 {
		topRow := grid[row]
		botRow := grid[row+1]
		cols := min(len(topRow), len(botRow))
		for col := 0; col < cols; col++ {
			tCode := topRow[col]
			bCode := botRow[col]
			if plain {
				out.WriteString(plainHalfBlockChar(tCode, bCode))
				continue
			}
			tc := colorForPixel(tCode, col, row, frame, animated)
			bc := colorForPixel(bCode, col, row+1, frame, animated)
			out.WriteString(styledHalfBlockCell(tc, bc))
		}
		if row+2 < len(grid) {
			out.WriteByte('\n')
		}
	}
	return out.String()
}

func plainHalfBlockChar(tCode, bCode byte) string {
	tOn := tCode == 'A' || tCode == 'O'
	bOn := bCode == 'A' || bCode == 'O'
	switch {
	case tOn && bOn:
		return "█"
	case tOn:
		return "▀"
	case bOn:
		return "▄"
	default:
		return " "
	}
}

func styledHalfBlockCell(tc, bc any) string {
	tColor, hasTop := tc.(interface{ RGBA() (uint32, uint32, uint32, uint32) })
	bColor, hasBot := bc.(interface{ RGBA() (uint32, uint32, uint32, uint32) })
	switch {
	case !hasTop && !hasBot:
		return " "
	case hasTop && !hasBot:
		return lipgloss.NewStyle().Foreground(tColor).Render("▀")
	case !hasTop && hasBot:
		return lipgloss.NewStyle().Foreground(bColor).Render("▄")
	default:
		return lipgloss.NewStyle().Foreground(tColor).Background(bColor).Render("▀")
	}
}

// RenderMascot returns the Nektar mascot matching site/logo.svg for a given animation frame.
func RenderMascot(frame int, animated bool) string {
	grid := mascotGridOpen
	if animated && (frame == 7 || frame == 8) {
		grid = mascotGridBlink
	}
	return renderHalfBlockGrid(grid, frame, animated, noColorEnabled())
}

// RenderMiniMascot returns a compact 6-line Nektar emblem matching site/logo.svg.
func RenderMiniMascot() string {
	return renderHalfBlockGrid(miniMascotGrid, 6, false, noColorEnabled())
}

// RenderPulseBanner pairs the compact Nektar mascot with the right-hand status text
// for 1-shot pulse summaries (plain ASCII fallback when NO_COLOR is set).
func RenderPulseBanner(version, engineState string) string {
	plain := noColorEnabled()
	emblem := RenderMiniMascot()
	title := fmt.Sprintf("nektar v%s", version)
	tagline := "Memory · Rules · Receipts"
	if !plain {
		title = lipgloss.NewStyle().Foreground(colorAmber).Bold(true).Render(title)
		tagline = lipgloss.NewStyle().Foreground(colorMuted).Render(tagline)
		engineState = lipgloss.NewStyle().Foreground(colorInk2).Render(engineState)
	}
	right := strings.Join([]string{
		"",
		title,
		tagline,
		engineState,
	}, "\n")
	return lipgloss.JoinHorizontal(lipgloss.Top, emblem, "  ", right)
}

// headerEmber returns a calm pulsing indicator dot for the persistent top dashboard bar.
func headerEmber(tick int, alive bool) string {
	if noColorEnabled() {
		if alive {
			return "*"
		}
		return "o"
	}
	if !alive {
		return lipgloss.NewStyle().Foreground(colorSubtle).Render("○")
	}
	glyphs := []string{"●", "◉", "●", "◎"}
	colors := []lipgloss.Style{
		lipgloss.NewStyle().Foreground(colorAmber),
		lipgloss.NewStyle().Foreground(colorAmberGlow),
		lipgloss.NewStyle().Foreground(colorAmberHi),
		lipgloss.NewStyle().Foreground(colorAmber),
	}
	idx := tick % len(glyphs)
	return colors[idx].Render(glyphs[idx])
}

// renderIntroScreen draws the centered animated Nektar startup splash while background
// health & telemetry requests load in parallel.
func (m Model) renderIntroScreen() string {
	mascot := RenderMascot(m.introFrame, true)

	word := "n e k t a r"
	revealCount := clampInt((m.introFrame+1)*2, 2, len(word))
	wordStyled := lipgloss.NewStyle().Foreground(colorAmberHi).Bold(true).Render(word[:revealCount])
	verStyled := m.styles.muted.Render("v" + SanitizeText(m.cfg.Version))
	tagline := m.styles.value.Render("One Memory for all your AI agents")
	subline := m.styles.muted.Render("Protected by Rules · Proven by Receipts")

	probeLine := m.styles.subtle.Render("connecting…")
	if m.loaded {
		rulesBadge := m.styles.badgeMuted.Render("Rules idle")
		if m.snap.RulesEngine.Online {
			rulesBadge = m.styles.badgeOK.Render("● Rules " + shortHost(m.snap.RulesEngine.URL))
		}
		brainBadge := m.styles.badgeMuted.Render("Memory idle")
		if m.snap.BrainEngine.Online {
			brainBadge = m.styles.badgeOK.Render("● Memory " + shortHost(m.snap.BrainEngine.URL))
		}
		probeLine = rulesBadge + m.styles.subtle.Render("  ·  ") + brainBadge
	}

	barWidth := 24
	filled := clampInt((m.introFrame+1)*barWidth/introTotalFrames, 1, barWidth)
	bar := lipgloss.NewStyle().Foreground(colorAmber).Render(strings.Repeat("━", filled)) +
		lipgloss.NewStyle().Foreground(colorBorder).Render(strings.Repeat("─", barWidth-filled))

	skipHint := m.styles.subtle.Render("press any key to skip")

	block := lipgloss.JoinVertical(
		lipgloss.Center,
		mascot,
		"",
		wordStyled+"  "+verStyled,
		tagline,
		subline,
		"",
		bar,
		probeLine,
		"",
		skipHint,
	)

	w := max(m.width, 60)
	h := max(m.height, 24)
	return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, block)
}

func shortHost(rawURL string) string {
	s := strings.TrimPrefix(rawURL, "http://")
	s = strings.TrimPrefix(s, "https://")
	return strings.TrimRight(s, "/")
}
