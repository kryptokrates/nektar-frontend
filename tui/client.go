package tui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	defaultHTTPTimeout = 2500 * time.Millisecond
	maxJSONBodyBytes   = 2 << 20
	defaultRulesSpace  = "governance"
)

type loopbackTarget struct {
	baseURL string
	token   string
}

type wireAdjudicationTransition struct {
	ID            string `json:"id"`
	Shard         string `json:"shard"`
	Seq           uint64 `json:"seq"`
	QueryAtom     string `json:"queryAtom"`
	Verdict       string `json:"verdict"`
	PostStateRoot string `json:"postStateRoot"`
	PolicyRoot    string `json:"policyRoot"`
	AnchorTxID    string `json:"anchorTxid"`
	TimestampMS   int64  `json:"timestampMs"`
}

type wireCanonicalTransition struct {
	ID            string `json:"id"`
	Space         string `json:"space"`
	SessionID     string `json:"sessionId"`
	SessionSeq    uint64 `json:"sessionSeq"`
	Client        string `json:"client"`
	EventKind     string `json:"eventKind"`
	ToolName      string `json:"toolName"`
	PrevTraceHash string `json:"prevTraceHash"`
	InputDigest   string `json:"inputDigest"`
	OutputDigest  string `json:"outputDigest"`
	Summary       string `json:"summary"`
	TimestampMS   int64  `json:"timestampMs"`
}

type wireRuleExplanation struct {
	RawClause     string `json:"rawClause"`
	Kind          string `json:"kind"`
	PlainSentence string `json:"plainSentence"`
}

type wireLawBookFact struct {
	Seq        int64    `json:"seq"`
	Tier       int      `json:"tier"`
	Domain     string   `json:"domain"`
	Atoms      []string `json:"atoms"`
	Annotation string   `json:"annotation"`
}

type wireLawBookContents struct {
	Summary struct {
		PolicyRoot string `json:"policyRoot"`
		RulesRoot  string `json:"rulesRoot"`
	} `json:"summary"`
	PolicyRules          []string              `json:"policyRules"`
	ExplainedPolicyRules []wireRuleExplanation `json:"explainedPolicyRules"`
	Facts                []wireLawBookFact     `json:"facts"`
	Rules                []struct {
		Seq       int64                 `json:"seq"`
		Tier      int                   `json:"tier"`
		Domain    string                `json:"domain"`
		Clauses   []string              `json:"clauses"`
		Explained []wireRuleExplanation `json:"explained"`
	} `json:"rules"`
}

type wirePackSpec struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Summary string `json:"summary"`
}

// isLoopbackEndpointURL ensures the TUI never transmits tokens or requests to non-loopback hosts.
func isLoopbackEndpointURL(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u == nil {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return false
	}
	if u.User != nil {
		return false
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "" {
		return false
	}
	if host == "localhost" {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

// HTTPDataSource talks strictly over authenticated loopback HTTP to :18420 (Rules)
// and :18422 (Brain), rejecting any non-loopback endpoint URL.
type HTTPDataSource struct {
	cfg    Config
	client *http.Client
}

// NewHTTPDataSource builds a loopback-hardened data source for the TUI and CLI pipes.
func NewHTTPDataSource(cfg Config) *HTTPDataSource {
	return &HTTPDataSource{
		cfg:    cfg,
		client: &http.Client{Timeout: defaultHTTPTimeout},
	}
}

func (d *HTTPDataSource) judgeTarget() loopbackTarget {
	return loopbackTarget{baseURL: d.cfg.JudgeURL, token: d.cfg.JudgeToken}
}

func (d *HTTPDataSource) judgePublicTarget() loopbackTarget {
	return loopbackTarget{baseURL: d.cfg.JudgeURL}
}

func (d *HTTPDataSource) memoryTarget() loopbackTarget {
	return loopbackTarget{baseURL: d.cfg.MemoryURL, token: d.cfg.MemoryToken}
}

func (d *HTTPDataSource) memoryPublicTarget() loopbackTarget {
	return loopbackTarget{baseURL: d.cfg.MemoryURL}
}

func (d *HTTPDataSource) doLoopbackJSON(ctx context.Context, target loopbackTarget, method, path string, reqBody, dst any) error {
	cleanBase := strings.TrimRight(strings.TrimSpace(target.baseURL), "/")
	if cleanBase == "" || !isLoopbackEndpointURL(cleanBase) {
		return fmt.Errorf("refusing non-loopback endpoint %q", target.baseURL)
	}
	var bodyReader io.Reader
	if reqBody != nil {
		raw, err := json.Marshal(reqBody)
		if err != nil {
			return err
		}
		bodyReader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, cleanBase+path, bodyReader)
	if err != nil {
		return err
	}
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if strings.TrimSpace(target.token) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(target.token))
	}
	resp, err := d.client.Do(req) //nolint:gosec // verified loopback by isLoopbackEndpointURL above
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()

	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, maxJSONBodyBytes))
	if readErr != nil {
		return readErr
	}
	if resp.StatusCode >= 300 {
		var apiErr struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(raw, &apiErr) == nil && strings.TrimSpace(apiErr.Error) != "" {
			return errors.New(strings.TrimSpace(apiErr.Error))
		}
		return fmt.Errorf("HTTP %d from %s", resp.StatusCode, path)
	}
	if dst != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, dst); err != nil {
			return err
		}
	}
	return nil
}

// FetchSnapshot queries both local daemons in parallel and merges local guardrail/pack metadata.
func (d *HTTPDataSource) FetchSnapshot(ctx context.Context) (Snapshot, error) {
	snap := Snapshot{
		FetchedAt:   time.Now(),
		Network:     d.cfg.Network,
		RulesSpace:  defaultRulesSpace,
		RulesEngine: RulesEngineInfo{URL: d.cfg.JudgeURL, Network: d.cfg.Network},
		BrainEngine: BrainEngineInfo{URL: d.cfg.MemoryURL, Network: d.cfg.Network},
		Packs:       defaultBuiltinPacks(),
	}
	if d.cfg.LoadTriggers != nil {
		snap.Triggers = d.cfg.LoadTriggers()
	}
	if d.cfg.DetectArmedClients != nil {
		snap.ArmedRules = d.cfg.DetectArmedClients()
	}
	if d.cfg.LoadDiscipline != nil {
		snap.Discipline = d.cfg.LoadDiscipline()
	}
	if d.cfg.IsOffline != nil {
		snap.RulesEngine.OfflineMode = d.cfg.IsOffline()
	}
	snap.ActiveMode = deriveRuleMode(snap.Discipline, snap.RulesEngine.OfflineMode)

	var wg sync.WaitGroup
	var mu sync.Mutex
	runAsync := func(fn func()) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			fn()
		}()
	}

	if d.cfg.JudgeURL != "" {
		runAsync(func() { d.fetchRulesSubsystem(ctx, &mu, &snap) })
		runAsync(func() { d.fetchSettingsAndHealth(ctx, &mu, &snap) })
	}
	if d.cfg.MemoryURL != "" {
		runAsync(func() { d.fetchBrainCore(ctx, &mu, &snap) })
		runAsync(func() { d.fetchBrainSpacesAndSessions(ctx, &mu, &snap) })
		runAsync(func() { d.fetchBrainHistoryAndAgents(ctx, &mu, &snap) })
	}

	wg.Wait()
	mergeAccessReceipts(&snap)
	mergeArmedBadges(&snap)
	mergeFactSpaces(&snap)
	return snap, nil
}

func deriveRuleMode(disc DisciplineInfo, offline bool) RuleMode {
	switch {
	case offline:
		return ModeOffline
	case len(disc.FreezePaths) > 0:
		return ModeFreeze
	case disc.RequireVerify || disc.TDD:
		return ModeStrict
	default:
		return ModeGuardrail
	}
}

func (d *HTTPDataSource) fetchRulesSubsystem(ctx context.Context, mu *sync.Mutex, snap *Snapshot) {
	var health struct {
		OK          bool   `json:"ok"`
		PID         int    `json:"pid"`
		Version     string `json:"version"`
		Network     string `json:"network"`
		IdentityPub string `json:"identityPub"`
	}
	if err := d.doLoopbackJSON(ctx, d.judgePublicTarget(), http.MethodGet, "/v1/health", nil, &health); err != nil || !health.OK {
		mu.Lock()
		snap.Rules = buildDisciplineOnlyRules(snap.Discipline)
		mu.Unlock()
		return
	}

	var st struct {
		Network     string   `json:"network"`
		IdentityPub string   `json:"identityPub"`
		PolicyHash  string   `json:"policyHash"`
		KillSwitch  bool     `json:"killSwitch"`
		BalanceSats uint64   `json:"balanceSats"`
		UTXOs       int      `json:"utxos"`
		Height      uint64   `json:"height"`
		Shards      []string `json:"shards"`
	}
	_ = d.doLoopbackJSON(ctx, d.judgeTarget(), http.MethodGet, "/v1/status", nil, &st)

	var subWG sync.WaitGroup
	var receipts []ReceiptItem
	var spaceBooks []SpaceRuleBook
	var spaceFacts map[string][]FactItem

	subWG.Add(4)
	go func() {
		defer subWG.Done()
		receipts = d.fetchVerdictTransitions(ctx, st.Shards)
	}()
	go func() {
		defer subWG.Done()
		d.fetchRulesAndEscalations(ctx, mu, snap)
	}()
	go func() {
		defer subWG.Done()
		spaceBooks, spaceFacts = d.fetchSpaceRuleBooks(ctx, st.Shards)
	}()
	var walletSnap WalletSnapshot
	go func() {
		defer subWG.Done()
		walletSnap = d.fetchWalletSnapshot(ctx)
	}()
	subWG.Wait()

	mu.Lock()
	defer mu.Unlock()
	snap.Wallet = walletSnap
	snap.RulesEngine.Online = true
	snap.RulesEngine.PID = health.PID
	snap.RulesEngine.Version = health.Version
	snap.RulesEngine.Network = firstNonEmpty(st.Network, health.Network, snap.Network)
	if snap.RulesEngine.Network != "" {
		snap.Network = snap.RulesEngine.Network
	}
	snap.RulesEngine.IdentityPub = firstNonEmpty(st.IdentityPub, health.IdentityPub)
	snap.RulesEngine.PolicyHash = st.PolicyHash
	snap.RulesEngine.KillSwitch = st.KillSwitch
	snap.RulesEngine.BalanceSats = st.BalanceSats
	snap.RulesEngine.UTXOCount = st.UTXOs
	snap.RulesEngine.SPVHeight = st.Height
	snap.RulesEngine.LawBooks = st.Shards
	snap.Receipts = append(snap.Receipts, receipts...)
	snap.SpaceRuleBooks = spaceBooks
	snap.SpaceFacts = spaceFacts
}

func (d *HTTPDataSource) fetchWalletSnapshot(ctx context.Context) WalletSnapshot {
	var st struct {
		FundAddress  string `json:"fundAddress"`
		BalanceSats  uint64 `json:"balanceSats"`
		UnprovenSats uint64 `json:"unprovenSats"`
		TotalSats    uint64 `json:"totalSats"`
		UTXOs        int    `json:"utxos"`
	}
	if err := d.doLoopbackJSON(ctx, d.judgeTarget(), http.MethodGet, "/v1/wallet", nil, &st); err != nil {
		return WalletSnapshot{}
	}
	var pay struct {
		ActiveWallet bool               `json:"activeWallet"`
		LowAlertSats uint64             `json:"lowAlertSats"`
		Summary      PaymentSummary     `json:"summary"`
		Payments     []PaymentRecord    `json:"payments"`
		Selling      []SellingSpaceItem `json:"selling"`
	}
	_ = d.doLoopbackJSON(ctx, d.judgeTarget(), http.MethodGet, "/v1/wallet/payments?limit=50", nil, &pay)
	return WalletSnapshot{
		Available:     true,
		Active:        pay.ActiveWallet,
		FundAddress:   st.FundAddress,
		SpendableSats: st.BalanceSats,
		UnprovenSats:  st.UnprovenSats,
		TotalSats:     st.TotalSats,
		UTXOs:         st.UTXOs,
		LowAlertSats:  pay.LowAlertSats,
		Summary:       pay.Summary,
		Payments:      pay.Payments,
		Selling:       pay.Selling,
	}
}

func (d *HTTPDataSource) fetchVerdictTransitions(ctx context.Context, spaces []string) []ReceiptItem {
	targets := spaces
	if len(targets) == 0 {
		targets = []string{defaultRulesSpace}
	}
	if len(targets) > 4 {
		targets = targets[:4]
	}
	var out []ReceiptItem
	for _, sp := range targets {
		var wrap struct {
			Transitions []wireAdjudicationTransition `json:"transitions"`
		}
		path := "/v1/ledger/" + url.PathEscape(sp) + "/transitions"
		if d.doLoopbackJSON(ctx, d.judgeTarget(), http.MethodGet, path, nil, &wrap) != nil {
			continue
		}
		for _, tr := range wrap.Transitions {
			out = append(out, ReceiptItem{
				Kind:          "verdict",
				ID:            tr.ID,
				Space:         firstNonEmpty(tr.Shard, sp),
				Seq:           tr.Seq,
				Verdict:       tr.Verdict,
				Summary:       tr.QueryAtom,
				PostStateRoot: tr.PostStateRoot,
				PolicyRoot:    tr.PolicyRoot,
				AnchorTxID:    tr.AnchorTxID,
				TimestampMS:   tr.TimestampMS,
			})
		}
	}
	return out
}

func (d *HTTPDataSource) fetchRulesAndEscalations(ctx context.Context, mu *sync.Mutex, snap *Snapshot) {
	// Fetch both `safety` (`nektar protect`) and `governance` (Brain guardrails) so the user
	// sees every active protection in one unified list.
	var safetyContents, govContents wireLawBookContents
	safetyErr := d.doLoopbackJSON(ctx, d.judgeTarget(), http.MethodGet, "/v1/lawbook/safety/contents", nil, &safetyContents)
	govErr := d.doLoopbackJSON(ctx, d.judgeTarget(), http.MethodGet, "/v1/lawbook/"+url.PathEscape(defaultRulesSpace)+"/contents", nil, &govContents)

	var escWrap struct {
		Escalations []EscalationItem `json:"escalations"`
	}
	_ = d.doLoopbackJSON(ctx, d.judgeTarget(), http.MethodGet, "/v1/escalations?status=pending&limit=20", nil, &escWrap)

	packs := d.fetchPacks(ctx)

	var merged wireLawBookContents
	loadedAny := false
	if safetyErr == nil {
		loadedAny = true
		merged.Summary = safetyContents.Summary
		merged.PolicyRules = append(merged.PolicyRules, safetyContents.PolicyRules...)
		merged.ExplainedPolicyRules = append(merged.ExplainedPolicyRules, safetyContents.ExplainedPolicyRules...)
		merged.Rules = append(merged.Rules, safetyContents.Rules...)
	}
	if govErr == nil {
		loadedAny = true
		if merged.Summary.PolicyRoot == "" {
			merged.Summary = govContents.Summary
		}
		if len(merged.PolicyRules) == 0 && len(merged.ExplainedPolicyRules) == 0 {
			merged.PolicyRules = append(merged.PolicyRules, govContents.PolicyRules...)
			merged.ExplainedPolicyRules = append(merged.ExplainedPolicyRules, govContents.ExplainedPolicyRules...)
		}
		merged.Rules = append(merged.Rules, govContents.Rules...)
	}

	var rules []RuleItem
	if loadedAny {
		rules = d.buildRuleItems(ctx, &merged, snap.Discipline)
	} else {
		rules = buildDisciplineOnlyRules(snap.Discipline)
	}

	mu.Lock()
	defer mu.Unlock()
	snap.Escalations = escWrap.Escalations
	if len(packs) > 0 {
		snap.Packs = packs
	}
	if loadedAny {
		snap.PolicyRoot = merged.Summary.PolicyRoot
		snap.RulesRoot = merged.Summary.RulesRoot
	}
	snap.Rules = rules
}

func (d *HTTPDataSource) fetchSettingsAndHealth(ctx context.Context, mu *sync.Mutex, snap *Snapshot) {
	doc, _ := d.RunDoctor(ctx)
	sy := d.fetchSyncSnapshot(ctx)
	bk := d.fetchBackupSnapshot(ctx)
	hubs := d.fetchHubsSnapshot(ctx)
	met := d.fetchMetricsSnapshot(ctx)

	mu.Lock()
	defer mu.Unlock()
	snap.Doctor = doc
	snap.Sync = sy
	snap.Backup = bk
	snap.Hubs = hubs
	snap.Metrics = met
}

func (d *HTTPDataSource) fetchSyncSnapshot(ctx context.Context) SyncSnapshot {
	var wrap struct {
		OK      bool `json:"ok"`
		Paired  bool `json:"paired"`
		Running bool `json:"running"`
		Status  struct {
			Transport   string `json:"transport"`
			DeviceCount int    `json:"deviceCount"`
			Peers       []any  `json:"peers"`
			Devices     []any  `json:"devices"`
			LastSyncAt  int64  `json:"lastSyncAt"`
		} `json:"status"`
	}
	if d.doLoopbackJSON(ctx, d.judgeTarget(), http.MethodGet, "/v1/sync/status", nil, &wrap) != nil {
		return SyncSnapshot{}
	}
	devCnt := wrap.Status.DeviceCount
	if devCnt == 0 {
		devCnt = max(len(wrap.Status.Devices), len(wrap.Status.Peers))
	}
	lastStr := "never"
	if wrap.Status.LastSyncAt > 0 {
		lastStr = formatAgeShort(time.Since(time.Unix(wrap.Status.LastSyncAt, 0))) + " ago"
	}
	return SyncSnapshot{
		Available: true,
		Paired:    wrap.Paired,
		Running:   wrap.Running,
		Transport: firstNonEmpty(wrap.Status.Transport, "auto"),
		Devices:   devCnt,
		LastSync:  lastStr,
	}
}

func (d *HTTPDataSource) fetchBackupSnapshot(ctx context.Context) BackupSnapshot {
	var wrap struct {
		OK     bool `json:"ok"`
		Status struct {
			Configured bool   `json:"configured"`
			Dir        string `json:"dir"`
			LastAtUnix int64  `json:"lastAtUnix"`
			Count      int    `json:"count"`
		} `json:"status"`
	}
	if d.doLoopbackJSON(ctx, d.judgeTarget(), http.MethodGet, "/v1/autonomy/backup/status", nil, &wrap) != nil {
		return BackupSnapshot{}
	}
	lastAt := "never"
	if wrap.Status.LastAtUnix > 0 {
		lastAt = formatAgeShort(time.Since(time.Unix(wrap.Status.LastAtUnix, 0))) + " ago"
	}
	return BackupSnapshot{
		Available:  true,
		Configured: wrap.Status.Configured,
		Dir:        wrap.Status.Dir,
		LastAt:     lastAt,
		Count:      wrap.Status.Count,
	}
}

func (d *HTTPDataSource) fetchHubsSnapshot(ctx context.Context) []HubItem {
	var wrap struct {
		Hubs []HubItem `json:"hubs"`
	}
	_ = d.doLoopbackJSON(ctx, d.judgeTarget(), http.MethodGet, "/v1/hubs", nil, &wrap)
	return wrap.Hubs
}

func (d *HTTPDataSource) fetchMetricsSnapshot(ctx context.Context) MetricsSnapshot {
	var wrap struct {
		OK    bool `json:"ok"`
		Local struct {
			UptimeSeconds  float64 `json:"uptimeSeconds"`
			Goroutines     float64 `json:"goroutines"`
			HeapAllocBytes float64 `json:"heapAllocBytes"`
			DiskFreeBytes  float64 `json:"diskFreeBytes"`
			DiskFreeRatio  float64 `json:"diskFreeRatio"`
			SPVTipHeight   float64 `json:"spvTipHeight"`
			ReceiptsTotal  float64 `json:"receiptsTotal"`
			FragmentsTotal float64 `json:"fragmentsTotal"`
		} `json:"local"`
	}
	if d.doLoopbackJSON(ctx, d.judgeTarget(), http.MethodGet, "/v1/metrics/summary", nil, &wrap) != nil || !wrap.OK {
		return MetricsSnapshot{}
	}
	return MetricsSnapshot{
		Available:      true,
		UptimeSeconds:  wrap.Local.UptimeSeconds,
		Goroutines:     wrap.Local.Goroutines,
		HeapAllocBytes: wrap.Local.HeapAllocBytes,
		DiskFreeBytes:  wrap.Local.DiskFreeBytes,
		DiskFreeRatio:  wrap.Local.DiskFreeRatio,
		SPVTipHeight:   wrap.Local.SPVTipHeight,
		ReceiptsTotal:  wrap.Local.ReceiptsTotal,
		FragmentsTotal: wrap.Local.FragmentsTotal,
	}
}
