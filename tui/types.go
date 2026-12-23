package tui

import (
	"context"
	"strings"
	"time"
)

// TabID identifies one of the five single-word cockpit views.
type TabID int

const (
	TabHome TabID = iota
	TabBrain
	TabRules
	TabReceipts
	TabWallet
	TabAgents
)

type tabMeta struct {
	ID    TabID
	Key   string
	Label string
}

var dashboardTabs = []tabMeta{
	{ID: TabHome, Key: "1", Label: "Home"},
	{ID: TabBrain, Key: "2", Label: "Brain"},
	{ID: TabRules, Key: "3", Label: "Rules"},
	{ID: TabReceipts, Key: "4", Label: "Receipts"},
	{ID: TabWallet, Key: "5", Label: "Wallet"},
	{ID: TabAgents, Key: "6", Label: "Agents"},
}

// ParseTabName maps a CLI --tab or command name (including legacy names) to a TabID.
func ParseTabName(raw string) TabID {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "brain", "memory", "2":
		return TabBrain
	case "rules", "rule", "shield", "3":
		return TabRules
	case "receipts", "receipt", "proofs", "proof", "history", "traces", "log", "commits", "activity", "4":
		return TabReceipts
	case "wallet", "earn", "earnings", "payments":
		return TabWallet
	case "agents", "clients", "settings", "health", "sync", "doctor", "config", "5", "6", "7":
		return TabAgents
	default:
		return TabHome
	}
}

// RuleMode represents the live operating mode cycled with Shift+Tab.
type RuleMode string

const (
	ModeGuardrail RuleMode = "Guardrail"
	ModeStrict    RuleMode = "Strict"
	ModeFreeze    RuleMode = "Freeze"
	ModeOffline   RuleMode = "Offline"
)

var modeCycleOrder = []RuleMode{
	ModeGuardrail,
	ModeStrict,
	ModeFreeze,
	ModeOffline,
}

// NextRuleMode advances Shift+Tab cyclically through the 4 modes.
func NextRuleMode(cur RuleMode) RuleMode {
	for i, m := range modeCycleOrder {
		if m == cur {
			return modeCycleOrder[(i+1)%len(modeCycleOrder)]
		}
	}
	return ModeGuardrail
}

// Config configures the interactive TUI with safe zero-value defaults.
type Config struct {
	Version          string
	Network          string
	DataDir          string
	JudgeURL         string
	JudgeToken       string
	MemoryURL        string
	MemoryToken      string
	InitialTab       TabID
	SkipIntro        bool
	InlineMode       bool
	DisableSSE       bool
	AutoStartEngines bool
	RefreshInterval  time.Duration

	// Optional local host callbacks injected by nektar so tui stays decoupled.
	LoadTriggers       func() []TriggerStat
	DetectArmedClients func() []string
	LoadDiscipline     func() DisciplineInfo
	IsOffline          func() bool
	SetMode            func(ctx context.Context, mode RuleMode, arg string) (string, error)
	OpenProofCard      func(ctx context.Context) (string, error)
	CopyHandoff        func(ctx context.Context) (string, error)
	StartEngines       func(ctx context.Context) (string, error)
	ConnectAgent       func(ctx context.Context, agentID string) (string, error)
	TestRule           func(ctx context.Context, space, input string) (RuleTestResult, error)
}

// Snapshot is an immutable point-in-time aggregate of both local daemons + local state.
type Snapshot struct {
	FetchedAt      time.Time
	Network        string
	ActiveMode     RuleMode
	RulesEngine    RulesEngineInfo
	BrainEngine    BrainEngineInfo
	Impact         ImpactStats
	Hygiene        HygieneStats
	UndoQueue      []UndoItem
	Spaces         []SpaceItem
	Sessions       []SessionItem
	RulesSpace     string
	Rules          []RuleItem            // System-wide rules applying to all AI agents (kept as Rules for compat)
	SpaceRuleBooks []SpaceRuleBook       // Project/business Law Books that define at least 1 Space rule
	SpaceFacts     map[string][]FactItem // Structured ground facts per Space (shown in Brain -> Spaces detail view)
	PolicyRoot     string
	RulesRoot      string
	Triggers       []TriggerStat
	Packs          []PackItem
	Discipline     DisciplineInfo
	Escalations    []EscalationItem
	Receipts       []ReceiptItem
	Traces         []TraceItem
	Commits        []CommitItem
	AccessLog      []AccessLogItem
	VaultAudit     []VaultAuditItem
	Agents         []AgentItem
	ArmedRules     []string
	Doctor         DoctorSnapshot
	Sync           SyncSnapshot
	Backup         BackupSnapshot
	Hubs           []HubItem
	Metrics        MetricsSnapshot
	Wallet         WalletSnapshot
}

// PaymentRecord mirrors one row from nektar-core's settled `payments` ledger (GET /v1/wallet/payments).
type PaymentRecord struct {
	ID        int64  `json:"id"`
	Direction string `json:"direction"` // in | out
	Sats      uint64 `json:"sats"`
	Space     string `json:"space"`
	OfferID   string `json:"offerId"`
	TxID      string `json:"txid"`
	Kind      string `json:"kind"` // answer | pool | anchor_fee
	CreatedAt int64  `json:"createdAt"`
}

// SpaceEarnings summarizes real settled incoming satoshis per Space.
type SpaceEarnings struct {
	Space   string `json:"space"`
	Answers int    `json:"answers"`
	Sats    uint64 `json:"sats"`
}

// PaymentSummary aggregates lifetime, today, and 7-day average daily spend totals.
type PaymentSummary struct {
	TotalIn          uint64          `json:"totalIn"`
	TotalOut         uint64          `json:"totalOut"`
	TodayIn          uint64          `json:"todayIn"`
	TodayOut         uint64          `json:"todayOut"`
	RecentDailySpend uint64          `json:"recentDailySpend"`
	CountIn          int             `json:"countIn"`
	CountOut         int             `json:"countOut"`
	BySpace          []SpaceEarnings `json:"bySpace"`
}

// SellingSpaceItem joins one active paid offer with settled earnings from `payments`.
type SellingSpaceItem struct {
	OfferID   string `json:"offerId"`
	Space     string `json:"space"`
	PriceSats uint64 `json:"priceSats"`
	Answers   int    `json:"answers"`
	Sats      uint64 `json:"sats"`
	Active    bool   `json:"active"`
	HubURL    string `json:"hubUrl"`
}

// WalletSnapshot holds real BSV wallet balance + settled payments ledger (sats only).
type WalletSnapshot struct {
	Available     bool
	Active        bool
	FundAddress   string
	SpendableSats uint64
	UnprovenSats  uint64
	TotalSats     uint64
	UTXOs         int
	LowAlertSats  uint64
	Summary       PaymentSummary
	Payments      []PaymentRecord
	Selling       []SellingSpaceItem
}

// RulesEngineInfo holds live status of the :18420 Rules daemon.
type RulesEngineInfo struct {
	Online      bool
	URL         string
	PID         int
	Version     string
	Network     string
	IdentityPub string
	PolicyHash  string
	OfflineMode bool
	KillSwitch  bool
	BalanceSats uint64
	UTXOCount   int
	LawBooks    []string
	SPVHeight   uint64
}

// BrainEngineInfo holds live status of the :18422 Brain daemon.
type BrainEngineInfo struct {
	Online       bool
	URL          string
	Version      string
	Network      string
	SessionCount int
}

// ImpactStats mirrors nektar-memory /v1/stats/impact.
type ImpactStats struct {
	TotalSessions       int    `json:"totalSessions"`
	VerifiedTotal       int    `json:"verifiedTotal"`
	VerifiedToday       int    `json:"verifiedToday"`
	DiscardedToday      int    `json:"discardedToday"`
	TotalReuses         int    `json:"totalReuses"`
	EstimatedSavedSteps int    `json:"estimatedSavedSteps"`
	LatestSessionID     string `json:"latestSessionId"`
	LatestTitle         string `json:"latestTitle"`
	LatestClient        string `json:"latestClient"`
	LatestSpace         string `json:"latestSpace"`
}

// HygieneStats mirrors nektar-memory /v1/hygiene/summary.
type HygieneStats struct {
	Available            bool
	SpacesCount          int      `json:"spacesCount"`
	PublicNotes          int      `json:"publicNotes"`
	WorkingMemoryNotes   int      `json:"workingMemoryNotes"`
	LockedVaultNotes     int      `json:"lockedVaultNotes"`
	SupersededNotes      int      `json:"supersededNotes"`
	DriftedNotes         int      `json:"driftedNotes"`
	AgingUnverifiedNotes int      `json:"agingUnverifiedNotes"`
	ConflictBranches     []string `json:"conflictBranches"`
	SettledAnchors       int      `json:"settledAnchors"`
	VaultAuditEvents     int      `json:"vaultAuditEvents"`
}

// UndoItem represents a pending auto-save inside the 5-minute pre-anchor grace window.
type UndoItem struct {
	ID           string `json:"id"`
	Space        string `json:"space"`
	Seq          int64  `json:"seq"`
	Kind         string `json:"kind"`
	Preview      string `json:"preview"`
	RemainingSec int    `json:"remainingSec"`
}

// SpaceItem represents a Brain Space from /v1/spaces.
type SpaceItem struct {
	Name           string `json:"repo"`
	Branch         string `json:"branch"`
	State          string `json:"state"`
	CommitCount    int    `json:"commitCount"`
	FileCount      int    `json:"fileCount"`
	FragmentCount  int    `json:"fragmentCount"`
	SettledAnchors int    `json:"settledAnchors"`
	UpdatedAt      int64  `json:"updatedAt"`
	LatestMessage  string `json:"latestMessage"`
}

// SessionItem represents a captured coding agent work session from /v1/sessions.
type SessionItem struct {
	SessionID         string   `json:"sessionId"`
	Client            string   `json:"client"`
	Space             string   `json:"space"`
	PromptGoal        string   `json:"promptGoal"`
	OutcomeSummary    string   `json:"outcomeSummary"`
	FilesModified     []string `json:"filesModified"`
	VerificationRuns  []string `json:"verificationRuns"`
	DiscardedAttempts []string `json:"discardedAttempts"`
	ToolCount         int      `json:"toolCount"`
}

// RecallNote represents a single search match from POST /v1/recall.
type RecallNote struct {
	Space  string `json:"shard"`
	Seq    int64  `json:"seq"`
	Path   string `json:"path"`
	Text   string `json:"text"`
	Level  int    `json:"level"`
	Class  string `json:"class"`
	Public bool   `json:"public"`
}

// SpaceFile is one file in a Space's GitHub-style tree (GET /v1/spaces/{space}/tree).
type SpaceFile struct {
	Path        string `json:"path"`
	Level       int    `json:"level"`
	Size        int64  `json:"size"`
	Sections    int    `json:"sections"`
	Edits       int    `json:"edits"`
	UpdatedAt   int64  `json:"updatedAt"`
	LastAuthor  string `json:"lastAuthor"`
	LastMessage string `json:"lastMessage"`
	LockedSeq   int64  `json:"lockedSeq"`
	LockedParts int    `json:"lockedParts"`
}

// Zone returns the plain-English Access Zone of the file.
func (f SpaceFile) Zone() string {
	return AccessZoneName(f.Level, "", f.Level == 0)
}

// SpaceEdit is one human-level change in a Space (who changed which files, when).
type SpaceEdit struct {
	CommitHash string   `json:"commitHash"`
	FromCommit string   `json:"fromCommit"`
	Seq        int64    `json:"seq"`
	Timestamp  int64    `json:"timestamp"`
	Author     string   `json:"author"`
	Message    string   `json:"message"`
	Action     string   `json:"action"` // added | edited | removed | verified | sealed
	Paths      []string `json:"paths"`
	Commits    int      `json:"commits"`
}

// SpaceTree is a Space's current files plus its recent edit history.
type SpaceTree struct {
	Space        string      `json:"space"`
	Branch       string      `json:"branch"`
	HeadCommit   string      `json:"headCommit"`
	Files        []SpaceFile `json:"files"`
	Edits        []SpaceEdit `json:"edits"`
	TotalCommits int         `json:"totalCommits"`
	Truncated    bool        `json:"truncated"`
	stamp        int64       // Space UpdatedAt when fetched (cache invalidation)
}

// SpaceDiffEntry is one changed file between two Space commits.
type SpaceDiffEntry struct {
	Status   string `json:"status"`
	Path     string `json:"path"`
	DiffText string `json:"diffText"`
}

// TodoItem is one open todo from a Space's todos.md (yours) or an agent ::PROGRESS `next:` item.
type TodoItem struct {
	ID     string `json:"id"`
	Space  string `json:"space"`
	Text   string `json:"text"`
	Source string `json:"source"` // you | agent
	Origin string `json:"origin"` // todos | handoff
	Done   bool   `json:"done"`
}

// VaultAuditItem is one secret-free Locked Vault audit event (GET /v1/vault/audit).
type VaultAuditItem struct {
	ID       int64  `json:"id"`
	TimeUnix int64  `json:"ts"`
	Event    string `json:"event"`
	Space    string `json:"space"`
	Target   string `json:"target"`
}

// RuleItem represents one compiled rule translated into effortless everyday language
// plus its raw Mangle clause for audit mode (/mangle).
type RuleItem struct {
	Badge         string // [BLOCK], [ALLOW], [GATE], [RULE]
	Category      string // Terminal & Git | Secrets & Files | Brain & Chat | Spend & Limits | Coding Discipline | Custom Rules
	Title         string // short 4-8 word human label (e.g. "Delete files with rm -rf")
	Why           string // short plain-English reason (e.g. "Stops wiping folders")
	Scope         string // Base Safety (Public) | Space Rules | Discipline
	PlainSentence string // full plain-English sentence shown in detail view
	RawClause     string // raw Mangle clause shown in /mangle audit mode
}

// FactItem represents one structured ground fact stored in a project or business Space.
type FactItem struct {
	Atom       string
	PlainText  string
	Domain     string
	Zone       string // Public | Working Memory | Locked Vault
	Annotation string
}

// SpaceRuleBook holds business/project-specific rules and ground facts for one Law Book Space.
type SpaceRuleBook struct {
	Space      string
	PolicyRoot string
	RulesRoot  string
	Rules      []RuleItem
	Facts      []FactItem
}

// RuleTestResult captures a live dry-run check of a command or query against active Rules.
type RuleTestResult struct {
	Input     string
	Space     string
	Verdict   string // BLOCKED | ALLOWED | PROVEN | UNPROVABLE
	Reason    string
	Receipt   string
	ElapsedMs int64
}

// TriggerStat summarizes aggregate guardrail allow/deny counts by rule category.
type TriggerStat struct {
	Category   string
	Allowed    int64
	Blocked    int64
	LastAtUnix int64
}

// PackItem describes a built-in zero-Datalog safety pack.
type PackItem struct {
	ID      string
	Label   string
	Summary string
	Hint    string
}

// DisciplineInfo captures local coding-discipline gates (--require-verify, --tdd, --freeze).
type DisciplineInfo struct {
	RequireVerify bool
	TDD           bool
	FreezePaths   []string
}

// EscalationItem represents a pending operator approval request (/v1/escalations).
type EscalationItem struct {
	ID      string `json:"id"`
	Space   string `json:"space"`
	Action  string `json:"action"`
	Summary string `json:"summary"`
	Status  string `json:"status"`
}

// ReceiptItem unifies signed Rule verdicts and Brain receipt tokens for the Receipts view.
type ReceiptItem struct {
	Kind          string // verdict | receipt
	ID            string
	Space         string
	Seq           uint64
	Verdict       string // PROVEN | DENIED | UNPROVABLE | RECORDED
	Summary       string
	Token         string // literal nektarr1.* token if returned by daemon (never fabricated)
	PostStateRoot string
	PolicyRoot    string
	AnchorTxID    string
	TimestampMS   int64
}

// TraceItem represents a hash-chained agent transition record for the History view.
type TraceItem struct {
	ID            string
	Space         string
	SessionID     string
	SessionSeq    uint64
	Client        string
	EventKind     string
	ToolName      string
	Summary       string
	PrevTraceHash string
	InputDigest   string
	OutputDigest  string
	AnchorTxID    string
	TimestampMS   int64
}

// CommitItem represents a Git-DAG Space commit for the History view.
type CommitItem struct {
	Space      string `json:"repo"`
	Branch     string `json:"branch"`
	Seq        int64  `json:"seq"`
	CommitHash string `json:"commitHash"`
	TreeHash   string `json:"treeHash"`
	Message    string `json:"message"`
	ModelID    string `json:"modelId"`
}

// AccessLogItem represents one Brain read/write/unseal/export entry for the History view.
type AccessLogItem struct {
	ID       int64  `json:"id"`
	TimeUnix int64  `json:"ts"`
	Client   string `json:"client"`
	Op       string `json:"op"`
	Space    string `json:"shard"`
	Seq      int64  `json:"seq"`
	Tool     string `json:"tool"`
	Receipt  string `json:"receipt"`
}

// AgentItem describes one detected local AI coding agent or 24/7 assistant.
type AgentItem struct {
	ID           string `json:"id"`
	Label        string `json:"label"`
	Tier         string `json:"tier"`
	Docked       bool   `json:"docked"`
	Health       string `json:"health"`
	HooksEnabled *bool  `json:"hooksEnabled"`
	LastSeenAt   int64  `json:"lastSeenAt"`
	Calls        int64  `json:"calls"`
	RulesArmed   bool   `json:"-"`
}

// DoctorSnapshot holds the live doctor traffic-light diagnosis.
type DoctorSnapshot struct {
	Available bool
	Verdict   string // green | amber | red
	Checks    []DoctorCheckItem
	NextSteps []string
}

// DoctorCheckItem is a single health check row.
type DoctorCheckItem struct {
	Name   string `json:"name"`
	Status string `json:"status"` // green | amber | red
	Detail string `json:"detail"`
}

// SyncSnapshot holds multi-device E2E sync state.
type SyncSnapshot struct {
	Available bool
	Paired    bool
	Running   bool
	Transport string
	Devices   int
	LastSync  string
}

// BackupSnapshot holds automated encrypted WAL backup state.
type BackupSnapshot struct {
	Available  bool
	Configured bool
	Dir        string
	LastAt     string
	Count      int
}

// HubItem describes a connected or discovered LightBSV Overlay Hub.
type HubItem struct {
	URL       string `json:"url"`
	Name      string `json:"name"`
	Connected bool   `json:"connected"`
	Reachable bool   `json:"reachable"`
	LatencyMs int64  `json:"latencyMs"`
	FeePreset string `json:"feePreset"`
}

// MetricsSnapshot holds local runtime telemetry from /v1/metrics/summary.
type MetricsSnapshot struct {
	Available      bool
	UptimeSeconds  float64
	Goroutines     float64
	HeapAllocBytes float64
	DiskFreeBytes  float64
	DiskFreeRatio  float64
	SPVTipHeight   float64
	ReceiptsTotal  float64
	FragmentsTotal float64
}

// ActivityEvent is a single live feed item streamed from /events or recorded by user actions.
type ActivityEvent struct {
	At      time.Time
	Kind    string // sse | action | alert
	Topic   string
	Summary string
}

// ActionResult carries the outcome of an interactive quick-action back to the TUI model.
type ActionResult struct {
	Title   string
	Detail  string
	Err     error
	Refresh bool
}

// DataSource abstracts loopback daemon I/O so TUI behavior is 100% unit-testable.
type DataSource interface {
	FetchSnapshot(ctx context.Context) (Snapshot, error)
	Recall(ctx context.Context, query, space string, limit int) ([]RecallNote, error)
	ListSpaceTree(ctx context.Context, space string) (SpaceTree, error)
	ReadSpaceFile(ctx context.Context, space string, file SpaceFile, reveal bool) (string, error)
	DiffSpace(ctx context.Context, space, fromCommit, toCommit string) ([]SpaceDiffEntry, error)
	ListTodos(ctx context.Context) ([]TodoItem, error)
	AddTodo(ctx context.Context, space, text string) (string, error)
	CompleteTodo(ctx context.Context, space, id string) (string, error)
	SellSpace(ctx context.Context, space string, priceSats uint64) (string, error)
	StopSellingSpace(ctx context.Context, offer SellingSpaceItem) (string, error)
	Remember(ctx context.Context, space, text string) (string, error)
	Undo(ctx context.Context, captureID string) (string, error)
	SyncNow(ctx context.Context) (string, error)
	RunDoctor(ctx context.Context) (DoctorSnapshot, error)
	DecideEscalation(ctx context.Context, id string, approve bool) (string, error)
	VerifyToken(ctx context.Context, token string) (string, error)
	ApplyPack(ctx context.Context, packID string) (string, error)
	BackupNow(ctx context.Context) (string, error)
	SetKillSwitch(ctx context.Context, enabled bool) (string, error)
	SetMode(ctx context.Context, mode RuleMode, arg string) (string, error)
	OpenProofCard(ctx context.Context) (string, error)
	CopyHandoff(ctx context.Context) (string, error)
	StartEngines(ctx context.Context) (string, error)
	ConnectAgent(ctx context.Context, agentID string) (string, error)
	TestRule(ctx context.Context, space, input string) (RuleTestResult, error)
	SubscribeEvents(ctx context.Context) (<-chan ActivityEvent, error)
}
