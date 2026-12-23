package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

// ReadOptionalPipeStdin reads piped stdin for `nektar -p` without hanging in non-TTY
// runners where stdin is an idle inherited pipe. When explicit is true (`nektar -p -`),
// it blocks until EOF; otherwise it reads regular files immediately and waits at most
// 60ms for piped data before falling back to empty string.
func ReadOptionalPipeStdin(f *os.File, explicit bool) string {
	if f == nil {
		return ""
	}
	if explicit {
		raw, _ := io.ReadAll(io.LimitReader(f, 256<<10))
		return strings.TrimSpace(string(raw))
	}
	fi, err := f.Stat()
	if err != nil || (fi.Mode()&os.ModeCharDevice) != 0 {
		return ""
	}
	if fi.Mode().IsRegular() {
		raw, _ := io.ReadAll(io.LimitReader(f, 256<<10))
		return strings.TrimSpace(string(raw))
	}
	ch := make(chan string, 1)
	go func() {
		raw, _ := io.ReadAll(io.LimitReader(f, 256<<10))
		ch <- strings.TrimSpace(string(raw))
	}()
	timer := time.NewTimer(60 * time.Millisecond)
	defer timer.Stop()
	select {
	case s := <-ch:
		return s
	case <-timer.C:
		return ""
	}
}

// PrintOptions configures non-interactive one-shot `nektar -p` execution.
type PrintOptions struct {
	Version  string
	Input    string
	Limit    int
	AsJSON   bool
	Out      io.Writer
	VerifyFn func(token string, asJSON bool) error
}

// FormatPulseSummary renders the calm, unified Brain + Rules one-shot summary
// used when `nektar -p` is invoked with empty input.
func FormatPulseSummary(version string, snap Snapshot) string {
	var engineParts []string
	if snap.BrainEngine.Online {
		engineParts = append(engineParts, "Brain "+shortHost(snap.BrainEngine.URL))
	}
	if snap.RulesEngine.Online {
		engineParts = append(engineParts, "Rules "+shortHost(snap.RulesEngine.URL))
	}
	engineState := "idle (run `nektar setup` to connect your AI agents)"
	if len(engineParts) > 0 {
		engineState = "active (" + strings.Join(engineParts, " · ") + ")"
	}

	var b strings.Builder
	b.WriteString(RenderPulseBanner(version, engineState))
	b.WriteString("\n\n")

	if len(snap.ArmedRules) > 0 {
		fmt.Fprintf(&b, "  Rules    : ARMED (%s) -> nektar rules\n", strings.Join(snap.ArmedRules, ", "))
	} else {
		b.WriteString("  Rules    : unarmed -> run `nektar protect` to block rm -rf, force-push & secret leaks\n")
	}

	writePulseBrainImpact(&b, snap)
	b.WriteString("\nInteractive: nektar  (or `nektar -p \"<query>\"` for 1-shot · `nektar status --line` for /statusline)\n")
	b.WriteString("Commands   : nektar setup · nektar up · nektar ask · nektar remember · nektar verify · nektar --help")
	return b.String()
}

func writePulseBrainImpact(b *strings.Builder, snap Snapshot) {
	st := snap.Impact
	if st.TotalSessions == 0 {
		if snap.BrainEngine.Online {
			b.WriteString("  Brain    : ready — verified fixes auto-save as your agents work\n")
		} else {
			b.WriteString("  Brain    : ready for first task -> try `nektar demo -open`\n")
		}
		return
	}
	fmt.Fprintf(b, "  Brain    : %d verified fix(es) today · %d dead-end(s) filtered (%d total)\n",
		st.VerifiedToday, st.DiscardedToday, st.VerifiedTotal)
	if st.TotalReuses > 0 {
		fmt.Fprintf(b, "  Reused   : %d× across agents (~%d steps saved)\n", st.TotalReuses, st.EstimatedSavedSteps)
	}
	if len(snap.UndoQueue) > 0 {
		fmt.Fprintf(b, "  Undo     : %d recent save (%s left) -> nektar undo\n",
			len(snap.UndoQueue), formatCountdown(snap.UndoQueue[0].RemainingSec))
	}
	if latest := resolveLatestSummary(snap); latest != "" {
		fmt.Fprintf(b, "  Latest   : %q -> nektar share -open\n", truncateEllipsis(latest, 56))
	}
	if len(snap.SpaceRuleBooks) > 0 {
		fmt.Fprintf(b, "  Spaces   : %d project rule space(s) active -> nektar --tab rules\n", len(snap.SpaceRuleBooks))
	}
}

// RunPrint executes non-interactive 1-shot print/pipe mode (`nektar -p`).
func RunPrint(ctx context.Context, ds DataSource, opts PrintOptions) error {
	if opts.Input == "" {
		snap, err := ds.FetchSnapshot(ctx)
		if err != nil {
			return err
		}
		if opts.AsJSON {
			return writeIndentedJSON(opts.Out, snap)
		}
		_, err = fmt.Fprintln(opts.Out, FormatPulseSummary(opts.Version, snap))
		return err
	}
	if strings.HasPrefix(opts.Input, "nektarr1.") && opts.VerifyFn != nil {
		return opts.VerifyFn(opts.Input, opts.AsJSON)
	}
	if note, ok := cutRememberPrefix(opts.Input); ok {
		msg, err := ds.Remember(ctx, "", note)
		if err != nil {
			return err
		}
		if opts.AsJSON {
			return writeIndentedJSON(opts.Out, map[string]any{"ok": true, "message": msg})
		}
		_, err = fmt.Fprintln(opts.Out, SanitizeText(msg))
		return err
	}

	notes, err := ds.Recall(ctx, opts.Input, "", opts.Limit)
	if err != nil {
		return err
	}
	if opts.AsJSON {
		return writeIndentedJSON(opts.Out, map[string]any{"ok": true, "query": opts.Input, "count": len(notes), "notes": notes})
	}
	if len(notes) == 0 {
		_, err = fmt.Fprintf(opts.Out, "No Brain matches for %q.\n", SanitizeText(opts.Input))
		return err
	}
	for _, n := range notes {
		zone := AccessZoneName(n.Level, n.Class, n.Public)
		if _, err := fmt.Fprintf(opts.Out, "[%s] %s#%d: %s\n", zone, SanitizeText(n.Space), n.Seq, SanitizeText(n.Text)); err != nil {
			return err
		}
	}
	return nil
}

func writeIndentedJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}
