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
// runners where stdin is an idle inherited pipe.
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
	Space    string
	Limit    int
	AsJSON   bool
	Out      io.Writer
	VerifyFn func(token string, asJSON bool) error
}

// FormatPulseSummary renders the zero-crypto Memory + Rules one-shot 'Now' glance card
// answering Q1–Q6 when `nektar -p` is invoked with empty input.
func FormatPulseSummary(version string, snap Snapshot) string {
	var engineParts []string
	if snap.BrainEngine.Online {
		engineParts = append(engineParts, "Memory")
	}
	if snap.RulesEngine.Online {
		engineParts = append(engineParts, "Rules")
	}
	mode := snap.ActiveMode
	if mode == "" {
		mode = ModeGuardrail
	}
	engineState := "idle (run `nektar setup` to connect your AI agents)"
	if len(engineParts) > 0 {
		engineState = fmt.Sprintf("running (%s · %s)", strings.Join(engineParts, " + "), mode)
		if snap.RulesEngine.OfflineMode {
			engineState += " [OFFLINE]"
		}
	}

	var b strings.Builder
	b.WriteString(RenderPulseBanner(version, engineState))
	b.WriteString("\n\n")

	if len(snap.ArmedRules) > 0 {
		fmt.Fprintf(&b, "  Agents    : %s\n", formatAgentPulseSummary(snap))
	} else {
		b.WriteString("  Agents    : none protected yet -> run `nektar setup`\n")
	}

	writePulseBrainImpact(&b, snap)
	fmt.Fprintf(&b, "  Vault     : %d Locked Vault block(s) · %d Secret Door(s) hidden from chat & exports\n",
		snap.Hygiene.LockedVaultNotes, len(snap.Doors))
	fmt.Fprintf(&b, "  Footprint : <140 ms pre-hook cap · 9 MCP tools · <=1.8 KB injected context\n")
	b.WriteString("\nCockpit : nektar (1 Now · 2 Memory · 3 Rules)  ·  Handoff: nektar handoff --copy  ·  Exit to .md: nektar materialize")
	return b.String()
}

func formatAgentPulseSummary(snap Snapshot) string {
	if len(snap.Agents) == 0 {
		return strings.Join(snap.ArmedRules, ", ")
	}
	now := time.Now()
	var parts []string
	for _, a := range snap.Agents {
		if !a.Docked && !a.RulesArmed {
			continue
		}
		lbl := firstNonEmpty(a.Label, a.ID)
		switch {
		case a.LastSeenAt > 0:
			parts = append(parts, fmt.Sprintf("%s (%s ago)", lbl, formatAgeShort(now.Sub(time.UnixMilli(a.LastSeenAt)))))
		case a.NeedsRestart():
			parts = append(parts, lbl+" (restart IDE once)")
		default:
			parts = append(parts, lbl)
		}
	}
	if len(parts) == 0 {
		return strings.Join(snap.ArmedRules, ", ")
	}
	return strings.Join(parts, " · ")
}

func writePulseBrainImpact(b *strings.Builder, snap Snapshot) {
	st := snap.Impact
	totalNotes := snap.Hygiene.PublicNotes + snap.Hygiene.WorkingMemoryNotes + snap.Hygiene.LockedVaultNotes
	if st.TotalSessions == 0 && totalNotes == 0 {
		if snap.BrainEngine.Online {
			b.WriteString("  Memory     : ready — verified fixes auto-save as your agents work\n")
		} else {
			b.WriteString("  Memory     : ready for first task -> try `nektar demo -open`\n")
		}
		return
	}
	driftSuffix := ""
	if snap.Hygiene.DriftedNotes > 0 {
		driftSuffix = fmt.Sprintf(" · %d drifted", snap.Hygiene.DriftedNotes)
	}
	fmt.Fprintf(b, "  Memory     : %d note(s) across %d Space(s)%s · %d× reused across agents\n",
		totalNotes, max(snap.Hygiene.SpacesCount, len(snap.Spaces)), driftSuffix, st.TotalReuses)
	if len(snap.UndoQueue) > 0 {
		fmt.Fprintf(b, "  Undo      : %d recent save (%s left) -> nektar undo\n",
			len(snap.UndoQueue), formatCountdown(snap.UndoQueue[0].RemainingSec))
	}
	if latest := resolveLatestSummary(snap); latest != "" {
		fmt.Fprintf(b, "  Latest    : %q -> nektar share -preview\n", truncateEllipsis(latest, 56))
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
		msg, err := ds.Remember(ctx, opts.Space, note)
		if err != nil {
			return err
		}
		if opts.AsJSON {
			return writeIndentedJSON(opts.Out, map[string]any{"ok": true, "message": msg})
		}
		_, err = fmt.Fprintln(opts.Out, SanitizeText(msg))
		return err
	}

	notes, err := ds.Recall(ctx, opts.Input, opts.Space, opts.Limit)
	if err != nil {
		return err
	}
	if opts.AsJSON {
		return writeIndentedJSON(opts.Out, map[string]any{"ok": true, "query": opts.Input, "count": len(notes), "notes": notes})
	}
	if len(notes) == 0 {
		_, err = fmt.Fprintf(opts.Out, "No Memory matches for %q.\n", SanitizeText(opts.Input))
		return err
	}
	for _, n := range notes {
		zone := AccessZoneName(n.Level, n.Class, n.Public)
		driftTag := ""
		if n.IsDrifted() {
			driftTag = " [DRIFTED]"
		}
		if _, err := fmt.Fprintf(opts.Out, "[%s]%s %s#%d: %s\n", zone, driftTag, SanitizeText(n.Space), n.Seq, SanitizeText(n.Text)); err != nil {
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
