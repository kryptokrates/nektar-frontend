package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/kryptokrates/nektar-tui/internal/tui"
)

// Version is overridden at release build time via -ldflags "-X main.Version=vX.Y.Z".
var Version = "0.1.0"

func main() {
	if err := run(os.Args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			os.Exit(0)
		}
		fmt.Fprintf(os.Stderr, "nektar-tui: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet("nektar-tui", flag.ContinueOnError)
	fs.Usage = printUsage

	dataDir := fs.String("data-dir", "", "Nektar data directory override (default ~/.nektar/main)")
	netFlag := fs.String("network", "", "Network override (main|testnet|regtest)")
	mainnet := fs.Bool("mainnet", false, "Shorthand for --network main")
	testnet := fs.Bool("testnet", false, "Shorthand for --network testnet")
	tabFlag := fs.String("tab", "pulse", "Initial view (pulse|brain|rules|receipts|history|agents|settings)")
	noAnim := fs.Bool("no-anim", false, "Skip the animated Nektar mascot intro")
	inlineMode := fs.Bool("inline", false, "Start in inline scrollback renderer instead of fullscreen alt-screen")
	refresh := fs.Duration("refresh", 5*time.Second, "Background auto-refresh interval")

	printShort := fs.Bool("p", false, "One-shot print/pipe mode (search Brain, verify nektarr1..., or `remember ...`)")
	printLong := fs.Bool("print", false, "Alias for -p")
	asJSON := fs.Bool("json", false, "Machine-readable JSON output (with -p)")
	limit := fs.Int("limit", 10, "Maximum Brain matches to return (with -p)")
	streamJSON := fs.Bool("stream-json", false, "Stream live Brain SSE events as newline-delimited JSON")
	asLine := fs.Bool("line", false, "Print compact single-line status (for Claude Code /statusline or shell prompts)")
	showVer := fs.Bool("version", false, "Print nektar-tui version")
	showVerShort := fs.Bool("v", false, "Alias for --version")

	pos, err := parseFlexibleArgs(fs, args)
	if err != nil {
		return err
	}
	if *showVer || *showVerShort {
		fmt.Printf("nektar-tui v%s\n", strings.TrimPrefix(Version, "v"))
		return nil
	}

	effNet := resolveNetFlag(*netFlag, *mainnet, *testnet)
	cfg := buildHostConfig(*dataDir, effNet, *tabFlag, *noAnim, *inlineMode, *refresh)
	ds := tui.NewHTTPDataSource(cfg)

	if *asLine {
		ctx, cancel := context.WithTimeout(context.Background(), 1200*time.Millisecond)
		defer cancel()
		snap, err := ds.FetchSnapshot(ctx)
		if err != nil {
			return err
		}
		fmt.Println(tui.FormatStatusLine(snap))
		return nil
	}

	if *streamJSON {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return ds.StreamEventsNDJSON(ctx, os.Stdout)
	}

	if *printShort || *printLong {
		input := strings.TrimSpace(strings.Join(pos, " "))
		if input == "" {
			if fi, sErr := os.Stdin.Stat(); sErr == nil && (fi.Mode()&os.ModeCharDevice) == 0 {
				raw, _ := io.ReadAll(io.LimitReader(os.Stdin, 256<<10))
				input = strings.TrimSpace(string(raw))
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return tui.RunPrint(ctx, ds, tui.PrintOptions{
			Version: cfg.Version,
			Input:   input,
			Limit:   *limit,
			AsJSON:  *asJSON,
			Out:     os.Stdout,
			VerifyFn: func(tok string, jsonOut bool) error {
				return verifyViaCLIOrDaemon(ctx, ds, tok, jsonOut, os.Stdout)
			},
		})
	}

	if !isStdoutTTY() || strings.TrimSpace(os.Getenv("CI")) != "" {
		return errors.New("interactive terminal requires a TTY (use `nektar-tui -p`, `nektar-tui --line`, or `nektar-tui --stream-json` in scripts/CI)")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return tui.Run(ctx, cfg, ds)
}

func printUsage() {
	fmt.Printf("nektar-tui v%s — Interactive terminal workspace for Nektar (Brain & Rules)\n\n", strings.TrimPrefix(Version, "v"))
	fmt.Print(`Usage:
  nektar-tui [flags]                 Open interactive workspace (Pulse · Brain · Rules · Receipts · History · Agents · Settings)
  nektar-tui -p "<query>" [--json]   One-shot Brain search, receipt verify, remember note, or pulse summary
  nektar-tui --line                  Compact 1-line status for Claude Code /statusline or shell prompts
  nektar-tui --stream-json           Stream live Brain activity as newline-delimited JSON

Flags:
  --tab <view>       Initial view (pulse|brain|rules|receipts|history|agents|settings)
  --no-anim          Skip animated honey-droplet intro (or NEKTAR_NO_ANIM=1)
  --inline           Start in inline scrollback mode instead of fullscreen alt-screen
  --refresh <dur>    Background auto-refresh interval (default 5s)
  --mainnet          Target mainnet daemons (:18420 / :18422)
  --testnet          Target testnet daemons (:18430 / :18432)
  --network <net>    Network override (main|testnet|regtest)
  --data-dir <dir>   Data directory override
  --version, -v      Print version
`)
}

func resolveNetFlag(netFlag string, mainnet, testnet bool) string {
	if n := strings.TrimSpace(netFlag); n != "" {
		return n
	}
	if testnet {
		return "testnet"
	}
	if mainnet {
		return "main"
	}
	return ""
}

// parseFlexibleArgs lets callers mix flags before or after positional arguments (e.g. `nektar-tui -p "query" --json`).
func parseFlexibleArgs(fs *flag.FlagSet, args []string) ([]string, error) {
	var flagArgs, posArgs []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			posArgs = append(posArgs, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			flagArgs = append(flagArgs, a)
			if flagTakesValue(fs, a) && i+1 < len(args) {
				i++
				flagArgs = append(flagArgs, args[i])
			}
			continue
		}
		posArgs = append(posArgs, a)
	}
	if err := fs.Parse(flagArgs); err != nil {
		return nil, err
	}
	posArgs = append(posArgs, fs.Args()...)
	return posArgs, nil
}

func flagTakesValue(fs *flag.FlagSet, arg string) bool {
	raw := strings.TrimLeft(arg, "-")
	if raw == "h" || raw == "help" || strings.ContainsRune(raw, '=') {
		return false
	}
	f := fs.Lookup(raw)
	if f == nil {
		return false
	}
	if bf, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && bf.IsBoolFlag() {
		return false
	}
	return true
}
