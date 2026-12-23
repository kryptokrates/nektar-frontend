package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/kryptokrates/nektar-tui/tui"
)

type localDaemonInfo struct {
	URL       string `json:"url"`
	Network   string `json:"network"`
	DataDir   string `json:"dataDir"`
	AuthToken string `json:"authToken"`
	Token     string `json:"token"`
}

type localDisciplineConfig struct {
	RequireVerify bool     `json:"requireVerify"`
	TDD           bool     `json:"tdd"`
	FreezePaths   []string `json:"freezePaths,omitempty"`
	UpdatedAt     int64    `json:"updatedAt,omitempty"`
}

type localTriggerFile struct {
	Counters map[string]struct {
		Category   string `json:"category"`
		Allowed    int64  `json:"allowed"`
		Blocked    int64  `json:"blocked"`
		LastAtUnix int64  `json:"lastAtUnix"`
	} `json:"counters"`
}

func buildHostConfig(dataDirFlag, netFlag, tabName string, noAnim, inlineMode bool, refresh time.Duration) tui.Config {
	effNet := resolveEffectiveNetwork(netFlag, dataDirFlag)
	resolvedDir := resolveDataDir(dataDirFlag, effNet)
	judgeURL := defaultJudgeURL(effNet)
	judgeTok := ""

	if info, ok := readLocalDaemonInfo(resolvedDir); ok {
		if info.URL != "" && isLoopbackURL(info.URL) {
			judgeURL = info.URL
		}
		if info.Network != "" {
			effNet = normalizeNetwork(info.Network)
		}
		judgeTok = resolveOperatorToken(resolvedDir, info)
	} else {
		judgeTok = resolveOperatorToken(resolvedDir, localDaemonInfo{})
	}

	memURL := resolveMemoryURL(effNet)
	memTok := readCompanionBearerToken(effNet)

	return tui.Config{
		Version:            strings.TrimPrefix(Version, "v"),
		Network:            effNet,
		DataDir:            resolvedDir,
		JudgeURL:           judgeURL,
		JudgeToken:         judgeTok,
		MemoryURL:          memURL,
		MemoryToken:        memTok,
		InitialTab:         tui.ParseTabName(tabName),
		SkipIntro:          noAnim,
		InlineMode:         inlineMode,
		AutoStartEngines:   true,
		RefreshInterval:    refresh,
		DetectArmedClients: func() []string { return detectLocalArmedClients("") },
		LoadTriggers:       loadLocalTriggers,
		LoadDiscipline:     func() tui.DisciplineInfo { return loadLocalDiscipline("") },
		IsOffline:          func() bool { return isLocalOfflineMode(resolvedDir) },
		SetMode: func(_ context.Context, mode tui.RuleMode, arg string) (string, error) {
			return applyLocalRuleMode(resolvedDir, mode, arg)
		},
		OpenProofCard: func(ctx context.Context) (string, error) {
			if err := runNektarCLI(ctx, "proof"); err != nil {
				return "", err
			}
			return "Exported & opened latest shareable HTML receipt", nil
		},
		CopyHandoff: func(ctx context.Context) (string, error) {
			if err := runNektarCLI(ctx, "handoff", "-copy"); err != nil {
				return "", err
			}
			return "Copied secret-safe handoff packet to clipboard", nil
		},
		StartEngines: func(ctx context.Context) (string, error) {
			cliArgs := []string{"up", "--quiet"}
			if effNet != "" {
				cliArgs = append(cliArgs, "--network", effNet)
			}
			if strings.TrimSpace(dataDirFlag) != "" {
				cliArgs = append(cliArgs, "--data-dir", strings.TrimSpace(dataDirFlag))
			}
			if err := runNektarCLI(ctx, cliArgs...); err != nil {
				return "", err
			}
			return "Started Brain & Rules engines", nil
		},
		ConnectAgent: func(ctx context.Context, agentID string) (string, error) {
			cliArgs := []string{"setup"}
			if strings.TrimSpace(agentID) != "" {
				cliArgs = append(cliArgs, strings.TrimSpace(agentID))
			}
			if err := runNektarCLI(ctx, cliArgs...); err != nil {
				return "", err
			}
			if strings.TrimSpace(agentID) != "" {
				return "Connected & protected " + strings.TrimSpace(agentID), nil
			}
			return "Connected & protected detected AI agents", nil
		},
		TestRule: func(ctx context.Context, space, input string) (tui.RuleTestResult, error) {
			return runNektarRuleTestCLI(ctx, effNet, dataDirFlag, space, input)
		},
	}
}

func isStdoutTTY() bool {
	if os.Getenv("NEKTAR_FORCE_TTY") == "1" {
		return true
	}
	if os.Getenv("NEKTAR_NO_TTY") == "1" {
		return false
	}
	fi, err := os.Stdout.Stat()
	if err != nil {
		return false
	}
	return (fi.Mode() & os.ModeCharDevice) != 0
}

func normalizeNetwork(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "main", "mainnet":
		return "main"
	case "test", "testnet":
		return "testnet"
	case "regtest":
		return "regtest"
	case "memory":
		return "memory"
	default:
		return ""
	}
}

func subdirForNetwork(netName string) string {
	switch normalizeNetwork(netName) {
	case "testnet":
		return "test"
	case "regtest":
		return "regtest"
	default:
		return "main"
	}
}

func nektarBaseDir() string {
	if h := strings.TrimSpace(os.Getenv("NEKTAR_HOME")); h != "" {
		return h
	}
	home, _ := os.UserHomeDir()
	if home == "" {
		return ".nektar"
	}
	return filepath.Join(home, ".nektar")
}

func resolveEffectiveNetwork(flagNet, dataDirOverride string) string {
	if n := normalizeNetwork(flagNet); n != "" {
		return n
	}
	if n := normalizeNetwork(os.Getenv("NEKTAR_NETWORK")); n != "" {
		return n
	}
	if strings.TrimSpace(dataDirOverride) == "" && strings.TrimSpace(os.Getenv("NEKTAR_DATA_DIR")) == "" {
		if raw, err := os.ReadFile(filepath.Join(nektarBaseDir(), "active-profile.json")); err == nil { //nolint:gosec // standard local profile path
			var prof struct {
				Network string `json:"network"`
			}
			if json.Unmarshal(raw, &prof) == nil {
				if n := normalizeNetwork(prof.Network); n != "" {
					return n
				}
			}
		}
	}
	return "main"
}

func resolveDataDir(dataDirFlag, effNet string) string {
	if d := strings.TrimSpace(dataDirFlag); d != "" {
		return d
	}
	if d := strings.TrimSpace(os.Getenv("NEKTAR_DATA_DIR")); d != "" {
		return d
	}
	return filepath.Join(nektarBaseDir(), subdirForNetwork(effNet))
}

func defaultJudgeURL(netName string) string {
	switch normalizeNetwork(netName) {
	case "testnet":
		return "http://127.0.0.1:18430"
	case "regtest":
		return "http://127.0.0.1:18440"
	default:
		return "http://127.0.0.1:18420"
	}
}

func resolveMemoryURL(netName string) string {
	if custom := strings.TrimSpace(os.Getenv("NEKTAR_MEMORY_URL")); custom != "" && isLoopbackURL(custom) {
		return strings.TrimRight(custom, "/")
	}
	if normalizeNetwork(netName) == "testnet" {
		return "http://127.0.0.1:18432"
	}
	return "http://127.0.0.1:18422"
}

func readLocalDaemonInfo(dataDir string) (localDaemonInfo, bool) {
	if strings.TrimSpace(dataDir) == "" {
		return localDaemonInfo{}, false
	}
	raw, err := os.ReadFile(filepath.Join(filepath.Clean(dataDir), "daemon.json")) //nolint:gosec // standard local daemon.json
	if err != nil {
		return localDaemonInfo{}, false
	}
	var info localDaemonInfo
	if json.Unmarshal(raw, &info) != nil || strings.TrimSpace(info.URL) == "" {
		return localDaemonInfo{}, false
	}
	return info, true
}

func resolveOperatorToken(dataDir string, info localDaemonInfo) string {
	if tok := strings.TrimSpace(os.Getenv("NEKTAR_OPERATOR_TOKEN")); tok != "" {
		return tok
	}
	if strings.TrimSpace(dataDir) != "" {
		if raw, err := os.ReadFile(filepath.Join(filepath.Clean(dataDir), "operator-token")); err == nil { //nolint:gosec // standard local token path
			if s := strings.TrimSpace(string(raw)); s != "" {
				return s
			}
		}
	}
	if strings.TrimSpace(info.AuthToken) != "" {
		return strings.TrimSpace(info.AuthToken)
	}
	return strings.TrimSpace(info.Token)
}

func readCompanionBearerToken(netName string) string {
	for _, k := range []string{"NEKTAR_MEMORY_TOKEN", "NEKTAR_HTTP_TOKEN"} {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
	}
	home, _ := os.UserHomeDir()
	if home == "" {
		return ""
	}
	raw, err := os.ReadFile(filepath.Join(home, ".nektar-memory", subdirForNetwork(netName), "http-token")) //nolint:gosec // standard local companion token path
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

func isLoopbackURL(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u == nil || u.User != nil {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return false
	}
	h := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if h == "localhost" {
		return true
	}
	if ip := net.ParseIP(h); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

func loadLocalTriggers() []tui.TriggerStat {
	p := strings.TrimSpace(os.Getenv("NEKTAR_GATE_TRIGGERS_FILE"))
	if p == "" {
		p = filepath.Join(nektarBaseDir(), "gate-triggers.json")
	}
	raw, err := os.ReadFile(filepath.Clean(p)) //nolint:gosec // standard local gate-triggers.json path
	if err != nil {
		return nil
	}
	var tf localTriggerFile
	if json.Unmarshal(raw, &tf) != nil || len(tf.Counters) == 0 {
		return nil
	}
	out := make([]tui.TriggerStat, 0, len(tf.Counters))
	for _, c := range tf.Counters {
		out = append(out, tui.TriggerStat{
			Category:   c.Category,
			Allowed:    c.Allowed,
			Blocked:    c.Blocked,
			LastAtUnix: c.LastAtUnix,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Blocked != out[j].Blocked {
			return out[i].Blocked > out[j].Blocked
		}
		ti, tj := out[i].Allowed+out[i].Blocked, out[j].Allowed+out[j].Blocked
		if ti != tj {
			return ti > tj
		}
		return out[i].Category < out[j].Category
	})
	return out
}

func disciplineFilePath(homeOverride string) string {
	h := strings.TrimSpace(homeOverride)
	if h == "" {
		h, _ = os.UserHomeDir()
	}
	if h == "" {
		return ""
	}
	return filepath.Join(h, ".nektar", "discipline.json")
}

func loadLocalDiscipline(homeOverride string) tui.DisciplineInfo {
	p := disciplineFilePath(homeOverride)
	if p == "" {
		return tui.DisciplineInfo{}
	}
	raw, err := os.ReadFile(filepath.Clean(p)) //nolint:gosec // standard ~/.nektar/discipline.json path
	if err != nil {
		return tui.DisciplineInfo{}
	}
	var cfg localDisciplineConfig
	if json.Unmarshal(raw, &cfg) != nil {
		return tui.DisciplineInfo{}
	}
	return tui.DisciplineInfo{
		RequireVerify: cfg.RequireVerify,
		TDD:           cfg.TDD,
		FreezePaths:   cfg.FreezePaths,
	}
}

func saveLocalDiscipline(homeOverride string, cfg localDisciplineConfig) error {
	p := disciplineFilePath(homeOverride)
	if p == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Clean(p), append(raw, '\n'), 0o600) //nolint:gosec // standard ~/.nektar/discipline.json path
}

func isLocalOfflineMode(dataDir string) bool {
	if v := strings.ToLower(strings.TrimSpace(os.Getenv("NEKTAR_OFFLINE"))); v == "1" || v == "true" || v == "yes" {
		return true
	}
	if strings.TrimSpace(dataDir) != "" {
		if _, err := os.Stat(filepath.Join(filepath.Clean(dataDir), "OFFLINE")); err == nil {
			return true
		}
	}
	return false
}

func parseFreezePaths(raw string) []string {
	var out []string
	for part := range strings.SplitSeq(raw, ",") {
		p := strings.Trim(strings.TrimSpace(strings.ReplaceAll(part, "\\", "/")), "/")
		if p == "" {
			continue
		}
		dup := false
		for _, ex := range out {
			if strings.EqualFold(ex, p) {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, p)
		}
	}
	return out
}

func applyLocalRuleMode(dataDir string, mode tui.RuleMode, freezeArg string) (string, error) {
	offlineSentinel := filepath.Join(filepath.Clean(dataDir), "OFFLINE")
	cur := loadLocalDiscipline("")
	disc := localDisciplineConfig{
		RequireVerify: cur.RequireVerify,
		TDD:           cur.TDD,
		FreezePaths:   cur.FreezePaths,
	}

	switch mode {
	case tui.ModeGuardrail:
		_ = os.Remove(offlineSentinel)
		disc.RequireVerify = false
		disc.TDD = false
		disc.FreezePaths = nil
		disc.UpdatedAt = time.Now().Unix()
		if err := saveLocalDiscipline("", disc); err != nil {
			return "", err
		}
		return "Mode: Guardrail (baseline rules active)", nil
	case tui.ModeStrict:
		_ = os.Remove(offlineSentinel)
		disc.RequireVerify = true
		disc.TDD = true
		disc.FreezePaths = nil
		disc.UpdatedAt = time.Now().Unix()
		if err := saveLocalDiscipline("", disc); err != nil {
			return "", err
		}
		return "Mode: Strict (require-verify + Smart TDD active)", nil
	case tui.ModeFreeze:
		_ = os.Remove(offlineSentinel)
		paths := parseFreezePaths(freezeArg)
		if len(paths) == 0 {
			paths = disc.FreezePaths
		}
		if len(paths) == 0 {
			paths = []string{"."}
		}
		disc.FreezePaths = paths
		disc.UpdatedAt = time.Now().Unix()
		if err := saveLocalDiscipline("", disc); err != nil {
			return "", err
		}
		return fmt.Sprintf("Mode: Freeze [%s]", strings.Join(paths, ", ")), nil
	case tui.ModeOffline:
		if err := os.MkdirAll(filepath.Dir(offlineSentinel), 0o700); err != nil {
			return "", err
		}
		if err := os.WriteFile(offlineSentinel, []byte("1\n"), 0o600); err != nil {
			return "", err
		}
		return "Mode: Offline sentinel set (restart daemon with `nektar down && nektar up --offline` to drop relays)", nil
	default:
		return "Mode unchanged", nil
	}
}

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

	openBotCount := 0
	if entries, err := os.ReadDir(filepath.Join(home, "OpenBot", "Agents")); err == nil {
		for _, e := range entries {
			if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			raw, err := os.ReadFile(filepath.Join(home, "OpenBot", "Agents", e.Name(), ".claude", "settings.json")) //nolint:gosec // standard user agent config
			if err == nil && containsGateHookCommand(string(raw)) {
				openBotCount++
			}
		}
	}
	if openBotCount == 1 {
		armed = append(armed, "OpenBot")
	} else if openBotCount > 1 {
		armed = append(armed, fmt.Sprintf("OpenBot (%d agents)", openBotCount))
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
