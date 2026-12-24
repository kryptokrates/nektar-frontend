package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/kryptokrates/nektar-frontend/tui"
)

func detectLocalArmedClients(homeOverride string) []string {
	home := strings.TrimSpace(homeOverride)
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	if home == "" {
		return nil
	}
	agyPath := filepath.Join(home, ".gemini", "config", "hooks.json")
	if _, err := os.Stat(agyPath); err != nil {
		agyPath = filepath.Join(home, ".gemini", "antigravity", "hooks.json")
	}
	hermesPath := filepath.Join(home, ".hermes", "nektar.json")
	if runtime.GOOS == "windows" {
		if la := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); la != "" {
			cand := filepath.Join(la, "hermes", "nektar.json")
			if _, err := os.Stat(cand); err == nil {
				hermesPath = cand
			}
		}
	}

	type target struct {
		label      string
		configPath string
		isHermes   bool
	}
	targets := []target{
		{label: "Claude Code", configPath: filepath.Join(home, ".claude", "settings.json")},
		{label: "Cursor", configPath: filepath.Join(home, ".cursor", "hooks.json")},
		{label: "Codex CLI", configPath: filepath.Join(home, ".codex", "hooks.json")},
		{label: "Gemini CLI", configPath: filepath.Join(home, ".gemini", "settings.json")},
		{label: "Antigravity", configPath: agyPath},
		{label: "Hermes Agent", configPath: hermesPath, isHermes: true},
	}

	var armed []string
	for _, tgt := range targets {
		raw, err := os.ReadFile(filepath.Clean(tgt.configPath)) //nolint:gosec // standard user IDE hook config path
		if err != nil {
			continue
		}
		if tgt.isHermes {
			if isHermesArmed(raw) {
				armed = append(armed, tgt.label)
			}
			continue
		}
		if containsGateHookCommand(string(raw)) {
			armed = append(armed, tgt.label)
		}
	}

	openClawCount := 0
	for _, dirName := range []string{"OpenClaw", "OpenBot"} {
		if entries, err := os.ReadDir(filepath.Join(home, dirName, "Agents")); err == nil {
			for _, e := range entries {
				if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
					continue
				}
				raw, err := os.ReadFile(filepath.Join(home, dirName, "Agents", e.Name(), ".claude", "settings.json")) //nolint:gosec // standard user agent config
				if err == nil && containsGateHookCommand(string(raw)) {
					openClawCount++
				}
			}
		}
	}
	if openClawCount == 1 {
		armed = append(armed, "OpenClaw")
	} else if openClawCount > 1 {
		armed = append(armed, fmt.Sprintf("OpenClaw (%d agents)", openClawCount))
	}
	return armed
}

func isHermesArmed(raw []byte) bool {
	var doc map[string]any
	if json.Unmarshal(raw, &doc) != nil {
		return false
	}
	if disarmed, ok := doc["gate_disarmed"].(bool); ok && disarmed {
		return false
	}
	switch v := doc["gate_armed"].(type) {
	case bool:
		return v
	case string:
		s := strings.ToLower(strings.TrimSpace(v))
		return s == "true" || s == "1" || s == "yes"
	default:
		return false
	}
}

func containsGateHookCommand(raw string) bool {
	low := strings.ToLower(raw)
	return strings.Contains(low, "nektar gate ") ||
		strings.Contains(low, "nektar.exe gate ") ||
		strings.Contains(low, `nektar\" gate `) ||
		strings.Contains(low, `nektar.exe\" gate `)
}

func findNektarCLI() string {
	if explicit := strings.TrimSpace(os.Getenv("NEKTAR_BIN")); explicit != "" {
		if st, err := os.Stat(explicit); err == nil && !st.IsDir() {
			return explicit
		}
	}
	name := "nektar"
	if runtime.GOOS == "windows" {
		name = "nektar.exe"
	}
	var candidates []string
	if self, err := os.Executable(); err == nil && self != "" {
		candidates = append(candidates, filepath.Join(filepath.Dir(self), name))
	}
	if runtime.GOOS == "windows" {
		if la := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); la != "" {
			candidates = append(candidates, filepath.Join(la, "nektar", name))
		}
	} else if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidates = append(candidates, filepath.Join(home, ".local", "bin", name))
	}
	for _, p := range candidates {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	if lp, err := exec.LookPath(name); err == nil && lp != "" {
		return lp
	}
	return ""
}

func runNektarCLI(ctx context.Context, args ...string) error {
	_, err := runNektarCLIOutput(ctx, args...)
	return err
}

func runNektarCLIOutput(ctx context.Context, args ...string) ([]byte, error) {
	bin := findNektarCLI()
	if bin == "" {
		return nil, errors.New("`nektar` CLI not found on PATH — install Nektar from https://github.com/kryptokrates/nektar")
	}
	cmd := exec.CommandContext(ctx, bin, args...) //nolint:gosec // local co-installed nektar CLI binary
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			return out, errors.New(msg)
		}
		return out, err
	}
	return out, nil
}

func runNektarRuleTestCLI(ctx context.Context, effNet, dataDirFlag, space, input string) (tui.RuleTestResult, error) {
	args := []string{"protect", "--test", input, "--json"}
	if strings.TrimSpace(space) != "" {
		args = append(args, "--shard", strings.TrimSpace(space))
	}
	if strings.TrimSpace(effNet) != "" {
		args = append(args, "--network", strings.TrimSpace(effNet))
	}
	if strings.TrimSpace(dataDirFlag) != "" {
		args = append(args, "--data-dir", strings.TrimSpace(dataDirFlag))
	}
	out, err := runNektarCLIOutput(ctx, args...)
	if err != nil && len(out) == 0 {
		return tui.RuleTestResult{}, err
	}
	var raw struct {
		Allowed   bool   `json:"allowed"`
		Verdict   string `json:"verdict"`
		ElapsedMs int64  `json:"elapsedMs"`
		Receipt   string `json:"receipt"`
		Message   string `json:"message"`
	}
	if json.Unmarshal(out, &raw) != nil {
		if err != nil {
			return tui.RuleTestResult{}, err
		}
		return tui.RuleTestResult{Input: input, Space: space, Verdict: "ALLOWED", Reason: tui.SanitizeText(string(out))}, nil
	}
	verdict := strings.ToUpper(strings.TrimSpace(raw.Verdict))
	if !raw.Allowed && (verdict == "" || verdict == "DENIED") {
		verdict = "BLOCKED"
	} else if raw.Allowed && verdict == "" {
		verdict = "ALLOWED"
	}
	reason := strings.TrimSpace(raw.Message)
	if reason == "" {
		if raw.Allowed {
			reason = "Allowed by active Rules"
		} else {
			reason = "Blocked outside the AI before execution"
		}
	}
	return tui.RuleTestResult{
		Input:     input,
		Space:     space,
		Verdict:   verdict,
		Reason:    reason,
		Receipt:   raw.Receipt,
		ElapsedMs: raw.ElapsedMs,
	}, nil
}

func verifyViaCLIOrDaemon(ctx context.Context, ds *tui.HTTPDataSource, tok string, jsonOut bool, out io.Writer) error {
	if bin := findNektarCLI(); bin != "" {
		args := []string{"verify", tok}
		if jsonOut {
			args = append(args, "--json")
		}
		cmd := exec.CommandContext(ctx, bin, args...) //nolint:gosec // local co-installed nektar CLI binary
		cmd.Stdout = out
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err == nil {
			return nil
		}
	}
	msg, err := ds.VerifyToken(ctx, tok)
	if err != nil {
		return err
	}
	if jsonOut {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(map[string]any{"ok": true, "message": msg})
	}
	_, err = fmt.Fprintln(out, tui.SanitizeText(msg))
	return err
}
