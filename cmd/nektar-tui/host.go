package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/kryptokrates/nektar-frontend/tui"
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
	Recent []tui.GateDecision `json:"recent,omitempty"`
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
	cwd, _ := os.Getwd()

	return tui.Config{
		Version:            strings.TrimPrefix(Version, "v"),
		Network:            effNet,
		DataDir:            resolvedDir,
		CWD:                cwd,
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
		LoadGateDecisions:  loadLocalGateDecisions,
		LoadDiscipline:     func() tui.DisciplineInfo { return loadLocalDiscipline("") },
		IsOffline:          func() bool { return isLocalOfflineMode(resolvedDir) },
		SetMode: func(_ context.Context, mode tui.RuleMode, arg string) (string, error) {
			return applyLocalRuleMode(resolvedDir, mode, arg)
		},
		ApplyPack: func(ctx context.Context, packID string) (string, error) {
			cliArgs := protectArgsForPack(packID, effNet, dataDirFlag)
			if err := runNektarCLI(ctx, cliArgs...); err != nil {
				return "", err
			}
			return "Armed " + packID + " & synced IDE hooks", nil
		},
		OpenProofCard: func(ctx context.Context) (string, error) {
			if err := runNektarCLI(ctx, "proof"); err != nil {
				return "", err
			}
			return "Exported & opened latest offline .proof.html Proof Card", nil
		},
		CopyPRProof: func(ctx context.Context, space string) (string, error) {
			cliArgs := []string{"pr", "--md"}
			if strings.TrimSpace(space) != "" {
				cliArgs = append(cliArgs, "--space", strings.TrimSpace(space))
			}
			out, err := runNektarCLIOutput(ctx, cliArgs...)
			if err != nil {
				return "", err
			}
			if err := tui.CopyToClipboard(ctx, string(out)); err != nil {
				return "", err
			}
			return "Copied secret-safe PR Proof Markdown to clipboard", nil
		},
		CopyHandoff: func(ctx context.Context) (string, error) {
			if err := runNektarCLI(ctx, "handoff", "-copy"); err != nil {
				return "", err
			}
			return "Copied secret-safe handoff packet to clipboard", nil
		},
		CopyHandoffSpace: func(ctx context.Context, space string) (string, error) {
			cliArgs := []string{"handoff", "-copy"}
			if strings.TrimSpace(space) != "" {
				cliArgs = append(cliArgs, "-space", strings.TrimSpace(space))
			}
			if err := runNektarCLI(ctx, cliArgs...); err != nil {
				return "", err
			}
			return "Copied secret-safe handoff packet for " + strings.TrimSpace(space), nil
		},
		ExportMarkdown: func(ctx context.Context, space, outDir string) (string, error) {
			cliArgs := []string{"materialize", outDir, "-format", "md"}
			if strings.TrimSpace(space) != "" {
				cliArgs = append(cliArgs, "-space", strings.TrimSpace(space))
			}
			if err := runNektarCLI(ctx, cliArgs...); err != nil {
				return "", err
			}
			return "Exported plain Markdown to " + outDir, nil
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
			return "Started Memory & Rules engines", nil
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

func loadLocalGateDecisions() []tui.GateDecision {
	p := strings.TrimSpace(os.Getenv("NEKTAR_GATE_TRIGGERS_FILE"))
	if p == "" {
		p = filepath.Join(nektarBaseDir(), "gate-triggers.json")
	}
	raw, err := os.ReadFile(filepath.Clean(p)) //nolint:gosec // standard local gate-triggers.json path
	if err != nil {
		return nil
	}
	var tf localTriggerFile
	if json.Unmarshal(raw, &tf) != nil || len(tf.Recent) == 0 {
		return nil
	}
	return tf.Recent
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
		if strings.EqualFold(strings.TrimSpace(freezeArg), "off") || strings.EqualFold(strings.TrimSpace(freezeArg), "online") {
			_ = os.Remove(offlineSentinel)
			return "Online mode: free 32-byte Hub timestamping resumed", nil
		}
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

func protectArgsForPack(packID, effNet, dataDir string) []string {
	args := []string{"protect"}
	switch strings.ToLower(strings.TrimSpace(packID)) {
	case "", "soul_baseline":
	case "overnight_autopilot":
		args = append(args, "--autopilot")
	case "web_chat_shield":
		args = append(args, "--web-shield")
	default:
		args = append(args, "--pack", strings.TrimSpace(packID))
	}
	if strings.TrimSpace(effNet) != "" {
		args = append(args, "--network", strings.TrimSpace(effNet))
	}
	if strings.TrimSpace(dataDir) != "" {
		args = append(args, "--data-dir", strings.TrimSpace(dataDir))
	}
	return args
}
