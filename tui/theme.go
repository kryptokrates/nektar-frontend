package tui

import (
	"context"
	"encoding/base64"
	"fmt"
	"image/color"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
)

// Brand palette mirrored from site/site.css and site/logo.svg.
var (
	colorSurface   = lipgloss.Color("#221e1d")
	colorSurface2  = lipgloss.Color("#2b2624")
	colorBorder    = lipgloss.Color("#3f3734")
	colorInk       = lipgloss.Color("#f6f1e7")
	colorInk2      = lipgloss.Color("#d8cfc2")
	colorMuted     = lipgloss.Color("#a3998d")
	colorSubtle    = lipgloss.Color("#7e756b")
	colorAmber     = lipgloss.Color("#f7991b")
	colorAmberHi   = lipgloss.Color("#ffa938")
	colorAmberGlow = lipgloss.Color("#ffc966")
	colorAmberDim  = lipgloss.Color("#8f5309")
	colorOK        = lipgloss.Color("#4ade80")
	colorBad       = lipgloss.Color("#f87171")
	colorInfo      = lipgloss.Color("#60a5fa")
	colorVault     = lipgloss.Color("#e879f9")
)

// themeStyles implements the borderless Claude-Code aesthetic: hairline rules, whitespace,
// crisp typographic hierarchy, and zero rounded-box cages.
type themeStyles struct {
	brandTitle   lipgloss.Style
	badgeOK      lipgloss.Style
	badgeWarn    lipgloss.Style
	badgeBad     lipgloss.Style
	badgeInfo    lipgloss.Style
	badgeMuted   lipgloss.Style
	badgeVault   lipgloss.Style
	tabActive    lipgloss.Style
	tabInactive  lipgloss.Style
	hairline     lipgloss.Style
	gutterAccent lipgloss.Style
	sectionTitle lipgloss.Style
	label        lipgloss.Style
	value        lipgloss.Style
	valueStrong  lipgloss.Style
	muted        lipgloss.Style
	subtle       lipgloss.Style
	rowSelected  lipgloss.Style
	rowNormal    lipgloss.Style
	statusBar    lipgloss.Style
	promptGlyph  lipgloss.Style
	keyHint      lipgloss.Style
	toastOK      lipgloss.Style
	toastErr     lipgloss.Style
	helpPanel    lipgloss.Style
}

func newThemeStyles() themeStyles {
	return themeStyles{
		brandTitle: lipgloss.NewStyle().
			Foreground(colorAmber).
			Bold(true),
		badgeOK: lipgloss.NewStyle().
			Foreground(colorOK).
			Bold(true),
		badgeWarn: lipgloss.NewStyle().
			Foreground(colorAmberHi).
			Bold(true),
		badgeBad: lipgloss.NewStyle().
			Foreground(colorBad).
			Bold(true),
		badgeInfo: lipgloss.NewStyle().
			Foreground(colorInfo).
			Bold(true),
		badgeMuted: lipgloss.NewStyle().
			Foreground(colorMuted),
		badgeVault: lipgloss.NewStyle().
			Foreground(colorVault).
			Bold(true),
		tabActive: lipgloss.NewStyle().
			Foreground(colorAmberGlow).
			Bold(true).
			Underline(true),
		tabInactive: lipgloss.NewStyle().
			Foreground(colorMuted),
		hairline: lipgloss.NewStyle().
			Foreground(colorBorder),
		gutterAccent: lipgloss.NewStyle().
			Border(lipgloss.Border{Left: "┃"}, false, false, false, true).
			BorderForeground(colorAmber).
			PaddingLeft(1),
		sectionTitle: lipgloss.NewStyle().
			Foreground(colorInk).
			Bold(true),
		label: lipgloss.NewStyle().
			Foreground(colorMuted),
		value: lipgloss.NewStyle().
			Foreground(colorInk2),
		valueStrong: lipgloss.NewStyle().
			Foreground(colorInk).
			Bold(true),
		muted: lipgloss.NewStyle().
			Foreground(colorMuted),
		subtle: lipgloss.NewStyle().
			Foreground(colorSubtle),
		rowSelected: lipgloss.NewStyle().
			Background(colorSurface2).
			Foreground(colorAmberGlow).
			Bold(true),
		rowNormal: lipgloss.NewStyle().
			Foreground(colorInk2),
		statusBar: lipgloss.NewStyle().
			Background(colorSurface).
			Foreground(colorMuted).
			Padding(0, 1),
		promptGlyph: lipgloss.NewStyle().
			Foreground(colorAmber).
			Bold(true),
		keyHint: lipgloss.NewStyle().
			Foreground(colorAmber).
			Bold(true),
		toastOK: lipgloss.NewStyle().
			Foreground(colorOK).
			Bold(true),
		toastErr: lipgloss.NewStyle().
			Foreground(colorBad).
			Bold(true),
		helpPanel: lipgloss.NewStyle().
			Border(lipgloss.Border{Left: "┃"}, false, false, false, true).
			BorderForeground(colorAmber).
			Background(colorSurface).
			Foreground(colorInk).
			Padding(1, 2),
	}
}

func (s themeStyles) renderHairline(width int) string {
	n := max(width, 20)
	if noColorEnabled() {
		return strings.Repeat("-", n)
	}
	return s.hairline.Render(strings.Repeat("─", n))
}

func noColorEnabled() bool {
	if strings.TrimSpace(os.Getenv("NO_COLOR")) != "" {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(os.Getenv("TERM")), "dumb")
}

// SanitizeText is the single terminal-output chokepoint stripping ANSI CSI/OSC escape
// sequences and unsafe C0/C1 control characters from untrusted memory notes, titles,
// agent labels, and SSE events so poisoned content cannot inject terminal sequences.
func SanitizeText(raw string) string {
	return strings.TrimSpace(SanitizeInput(raw))
}

// SanitizeInput strips ANSI CSI/OSC escapes, control chars, and Unicode bidi overrides
// while preserving ordinary whitespace (used for live interactive prompt keystrokes).
func SanitizeInput(raw string) string {
	if raw == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(raw))
	i := 0
	for i < len(raw) {
		ch := raw[i]
		if ch == 0x1b {
			i = skipEscapeSequence(raw, i)
			continue
		}
		if ch == '\r' || ch == '\n' || ch == '\t' {
			b.WriteByte(' ')
			i++
			continue
		}
		if ch < 0x20 || ch == 0x7f {
			i++
			continue
		}
		r, size := decodeRuneAt(raw, i)
		if isUnsafeRune(r) {
			i += size
			continue
		}
		b.WriteString(raw[i : i+size])
		i += size
	}
	return b.String()
}

// FriendlyEngineError turns raw Go dial/timeout errors into calm, actionable copy
// instead of dumping `dial tcp 127.0.0.1:18422: connectex: ...` into the cockpit.
func FriendlyEngineError(err error, service string) string {
	if err == nil {
		return ""
	}
	raw := SanitizeText(err.Error())
	low := strings.ToLower(raw)
	isConnErr := strings.Contains(low, "connection refused") ||
		strings.Contains(low, "connectex") ||
		strings.Contains(low, "actively refused") ||
		strings.Contains(low, "verweigerte") ||
		strings.Contains(low, "no connection could be made")
	if isConnErr {
		switch strings.ToLower(strings.TrimSpace(service)) {
		case "brain":
			return "Brain (:18422) is stopped — press s to start local engines"
		case "rules":
			return "Rules (:18420) is stopped — press s to start local engines"
		default:
			return "Local Nektar engines are stopped — press s to start"
		}
	}
	if strings.Contains(low, "context deadline exceeded") || strings.Contains(low, "i/o timeout") {
		if service != "" {
			return fmt.Sprintf("%s timed out — press r to retry or s to start engines", service)
		}
		return "Local engine timed out — press r to retry"
	}
	return raw
}

func skipEscapeSequence(s string, start int) int {
	n := len(s)
	i := start + 1
	if i >= n {
		return n
	}
	switch s[i] {
	case '[':
		i++
		for i < n {
			if s[i] >= 0x40 && s[i] <= 0x7e {
				return i + 1
			}
			i++
		}
		return n
	case ']':
		i++
		for i < n {
			if s[i] == 0x07 {
				return i + 1
			}
			if s[i] == 0x1b && i+1 < n && s[i+1] == '\\' {
				return i + 2
			}
			i++
		}
		return n
	default:
		return i + 1
	}
}

func decodeRuneAt(s string, i int) (rune, int) {
	r, size := utf8.DecodeRuneInString(s[i:])
	if size <= 0 {
		return 0, 1
	}
	return r, size
}

func isUnsafeRune(r rune) bool {
	if r >= 0x80 && r <= 0x9f {
		return true
	}
	switch r {
	case 0x202a, 0x202b, 0x202c, 0x202d, 0x202e, 0x2066, 0x2067, 0x2068, 0x2069:
		return true
	default:
		return false
	}
}

// AccessZoneName maps internal sensitivity levels or class names to plain-English Access Zones
// per docs/specs/00-product-thesis.md §8 (never exposing wire numbers).
func AccessZoneName(level int, className string, isPublic bool) string {
	low := strings.ToLower(strings.TrimSpace(className))
	switch {
	case isPublic || low == "public" || level == 0:
		return "Public"
	case strings.Contains(low, "lock") || strings.Contains(low, "secret") || level >= 80:
		return "Locked Vault"
	default:
		return "Working Memory"
	}
}

func (s themeStyles) renderZoneBadge(zone string) string {
	switch zone {
	case "Public":
		return s.badgeOK.Render("[Public]")
	case "Locked Vault":
		return s.badgeVault.Render("[Locked Vault]")
	default:
		return s.badgeInfo.Render("[Working Memory]")
	}
}

// CopyToClipboard writes text to the OS clipboard (clip / pbcopy / wl-copy / xclip)
// and emits an OSC 52 clipboard sequence on TTY fallback.
func CopyToClipboard(ctx context.Context, text string) error {
	clean := strings.TrimSpace(text)
	if clean == "" {
		return fmt.Errorf("nothing selected to copy")
	}
	var candidates [][]string
	switch runtime.GOOS {
	case "windows":
		candidates = [][]string{{"clip"}}
	case "darwin":
		candidates = [][]string{{"pbcopy"}}
	default:
		candidates = [][]string{{"wl-copy"}, {"xclip", "-selection", "clipboard"}, {"xsel", "--clipboard", "--input"}}
	}
	for _, argv := range candidates {
		if _, err := exec.LookPath(argv[0]); err != nil {
			continue
		}
		cCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		cmd := exec.CommandContext(cCtx, argv[0], argv[1:]...) //nolint:gosec // standard OS clipboard utility
		cmd.Stdin = strings.NewReader(clean)
		err := cmd.Run()
		cancel()
		if err == nil {
			return nil
		}
	}
	// OSC 52 fallback for remote/SSH terminals (Windows Terminal, Ghostty, iTerm2, WezTerm).
	encoded := base64.StdEncoding.EncodeToString([]byte(clean))
	_, err := fmt.Fprintf(os.Stdout, "\x1b]52;c;%s\x07", encoded)
	return err
}

func truncateEllipsis(s string, maxLen int) string {
	clean := SanitizeText(s)
	if maxLen <= 0 {
		return ""
	}
	runes := []rune(clean)
	if len(runes) <= maxLen {
		return clean
	}
	if maxLen <= 1 {
		return "…"
	}
	return string(runes[:maxLen-1]) + "…"
}

func formatCountdown(sec int) string {
	if sec <= 0 {
		return "0s"
	}
	m := sec / 60
	s := sec % 60
	if m > 0 {
		return fmt.Sprintf("%dm %02ds", m, s)
	}
	return fmt.Sprintf("%ds", s)
}

func formatAgeShort(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	if d < time.Hour {
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
	if d < 48*time.Hour {
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}

func formatBytesHuman(b float64) string {
	if b <= 0 {
		return "—"
	}
	const (
		kb = 1024.0
		mb = kb * 1024.0
		gb = mb * 1024.0
	)
	switch {
	case b >= gb:
		return fmt.Sprintf("%.1f GiB", b/gb)
	case b >= mb:
		return fmt.Sprintf("%.1f MiB", b/mb)
	case b >= kb:
		return fmt.Sprintf("%.0f KiB", b/kb)
	default:
		return fmt.Sprintf("%.0f B", b)
	}
}

func formatUptime(sec float64) string {
	if sec <= 0 {
		return "—"
	}
	return formatAgeShort(time.Duration(sec) * time.Second)
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func colorForPixel(code byte, col, row, frame int, animated bool) color.Color {
	switch code {
	case 'E', 'S':
		return colorSurface
	case 'A', 'O':
		// Static rendering matches site/logo.svg exact #f7991b uniformly across blob and bubble.
		if !animated {
			return colorAmber
		}
		wave := col + row - frame*4
		switch {
		case wave >= -2 && wave <= 2:
			return colorAmberGlow
		case wave >= -5 && wave <= 5:
			return colorAmberHi
		case frame < 3 && wave > 5:
			return colorAmberDim
		default:
			return colorAmber
		}
	default:
		return nil
	}
}
