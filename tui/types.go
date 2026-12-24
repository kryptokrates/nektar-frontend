package tui

import (
	"context"
	"strings"
	"time"
)

// TabID identifies one of the three flat single-word cockpit views (1 Now · 2 Memory · 3 Rules).
type TabID int

const (
	TabNow TabID = iota
	TabBrain
	TabRules

	// TabHome is preserved as an alias for TabNow.
	TabHome = TabNow
)

type tabMeta struct {
	ID    TabID
	Key   string
	Label string
}

var dashboardTabs = []tabMeta{
	{ID: TabNow, Key: "1", Label: "Now"},
	{ID: TabBrain, Key: "2", Label: "Memory"},
	{ID: TabRules, Key: "3", Label: "Rules"},
}

// ParseTabName maps a CLI --tab or command name (including legacy names) to one of the 3 flat views.
func ParseTabName(raw string) TabID {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "brain", "memory", "notes", "spaces", "2":
		return TabBrain
	case "rules", "rule", "shield", "packs", "3":
		return TabRules
	default:
		return TabNow
	}
}

// RuleMode represents the active rule enforcement posture.
// Shift+Tab toggles strictly Guardrail <-> Strict; Freeze and Offline are explicit ':' commands.
type RuleMode string

const (
	ModeGuardrail RuleMode = "Guardrail"
	ModeStrict    RuleMode = "Strict"
	ModeFreeze    RuleMode = "Freeze"
	ModeOffline   RuleMode = "Offline"
)

// NextRuleMode toggles strictly between Guardrail and Strict on Shift+Tab so users never
// accidentally freeze edits or toggle network connectivity while cycling modes.
func NextRuleMode(cur RuleMode) RuleMode {
	if cur == ModeStrict {
		return ModeGuardrail
	}
	return ModeStrict
}

// Config configures the interactive TUI with safe zero-value defaults.
type Config struct {
	Version          string
	Network          string
	DataDir          string
	CWD              string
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
	LoadGateDecisions  func() []GateDecision
	DetectArmedClients func() []string
	LoadDiscipline     func() DisciplineInfo
	IsOffline          func() bool
	SetMode            func(ctx context.Context, mode RuleMode, arg string) (string, error)
	ApplyPack          func(ctx context.Context, packID string) (string, error)
	OpenProofCard      func(ctx context.Context) (string, error)
	CopyPRProof        func(ctx context.Context, space string) (string, error)
	CopyHandoff        func(ctx context.Context) (string, error)
	CopyHandoffSpace   func(ctx context.Context, space string) (string, error)
	ExportMarkdown     func(ctx context.Context, space, outDir string) (string, error)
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
	Doors          []DoorHandleItem
	RulesSpace     string
	Rules          []RuleItem
	SpaceRuleBooks []SpaceRuleBook
	SpaceFacts     map[string][]FactItem
	PolicyRoot     string
	RulesRoot      string
	Triggers       []TriggerStat
	GateDecisions  []GateDecision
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
	Metrics        MetricsSnapshot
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
	LawBooks    []string
}

// BrainEngineInfo holds live status of the :18422 Memory daemon.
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

// DoorHandleItem is one secret-free Secret Door placeholder ({{NAME}} -> bsecret://) from GET /v1/doors/{space}.
type DoorHandleItem struct {
	Name      string   `json:"name"`
	Space     string   `json:"space,omitempty"`
	URI       string   `json:"uri"`
	Kind      string   `json:"kind,omitempty"`
	Scope     []string `json:"scope,omitempty"`
	GrantMode string   `json:"grantMode,omitempty"`
	Stale     bool     `json:"stale"`
	Why       string   `json:"why,omitempty"`
}

// SharePreviewRow describes one item in the Shared vs. Private redaction preview.
type SharePreviewRow struct {
	Kind   string `json:"kind"`
	Label  string `json:"label"`
	Detail string `json:"detail,omitempty"`
}

// SharePreview mirrors nektar-memory POST /v1/share/preview (DryRun=true).
type SharePreview struct {
	SourceSpace       string            `json:"sourceSpace"`
	Title             string            `json:"title"`
	ReceiptToken      string            `json:"receiptToken,omitempty"`
	TruthNote         string            `json:"truthNote,omitempty"`
	SecretsScrubbed   int               `json:"secretsScrubbed"`
	LockedBlocksKept  int               `json:"lockedBlocksKept"`
	PrivateNotesKept  int               `json:"privateNotesKept"`
	Shared            []SharePreviewRow `json:"shared"`
	KeptPrivate       []SharePreviewRow `json:"keptPrivate"`
	SanitizedMarkdown string            `json:"sanitizedMarkdown,omitempty"`
}

// SpaceItem represents a Memory Space from /v1/spaces.
type SpaceItem struct {
	Name           string `json:"repo"`
	Branch         string `json:"branch"`
	State          string `json:"state"`
	CommitCount    int    `json:"commitCount"`
	FileCount      int    `json:"fileCount"`
	FragmentCount  int    `json:"fragmentCount"`
	NoteCount      int    `json:"noteCount"`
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

// RecallNote represents a single note from POST /v1/recall or GET /v1/spaces/{space}/notes.
type RecallNote struct {
	Space     string `json:"shard"`
	Seq       int64  `json:"seq"`
	HDP       string `json:"hdp,omitempty"`
	Path      string `json:"path"`
	Text      string `json:"text"`
	Level     int    `json:"level"`
	Class     string `json:"class"`
	Public    bool   `json:"public"`
	Freshness string `json:"freshness,omitempty"`
	Basis     string `json:"basis,omitempty"`
	UpdatedAt int64  `json:"updatedAt,omitempty"`
}

// IsDrifted reports whether a note was flagged stale or code-drifted by the <2ms freshness check.
func (n RecallNote) IsDrifted() bool {
	f := strings.ToLower(strings.TrimSpace(n.Freshness))
	if f == "drifted" || f == "stale" {
		return true
	}
	return strings.HasPrefix(strings.TrimSpace(n.Text), "[⚠ CODE-DRIFTED:")
}

// IsUnverified reports whether a note is an uncorroborated agent note subject to 14-day decay.
func (n RecallNote) IsUnverified() bool {
	f := strings.ToLower(strings.TrimSpace(n.Freshness))
	b := strings.ToLower(strings.TrimSpace(n.Basis))
	return strings.Contains(f, "unverified") || b == "agent_unverified"
}

// DriftReason extracts the inline [⚠ CODE-DRIFTED: ...] explanation if present.
func (n RecallNote) DriftReason() string {
	s := SanitizeText(n.Text)
	if strings.HasPrefix(s, "[⚠ CODE-DRIFTED:") {
		if end := strings.IndexByte(s, ']'); end > 0 {
			return strings.TrimSpace(strings.TrimPrefix(s[:end], "[⚠ CODE-DRIFTED:"))
		}
	}
	if n.IsDrifted() {
		return "Cited source file changed since this note was saved."
	}
	return ""
}

// SpaceFile is one file in a Space's tree (GET /v1/spaces/{space}/tree).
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
	Action     string   `json:"action"`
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
	stamp        int64
}

// SpaceDiffEntry is one changed file between two Space commits.
type SpaceDiffEntry struct {
	Status   string `json:"status"`
	Path     string `json:"path"`
	DiffText string `json:"diffText"`
}

// VaultAuditItem is one secret-free Locked Vault / Secret Door audit event (GET /v1/vault/audit).
type VaultAuditItem struct {
	ID       int64  `json:"id"`
	TimeUnix int64  `json:"ts"`
	Event    string `json:"event"`
	Space    string `json:"space"`
	Target   string `json:"target"`
}

// RuleItem represents one compiled rule translated into plain English plus optional raw Mangle.
type RuleItem struct {
	Badge         string
	Category      string
	Title         string
	Why           string
	Scope         string
	PlainSentence string
	RawClause     string
}

// FactItem represents one structured ground fact stored in a project or business Space.
type FactItem struct {
	Atom       string
	PlainText  string
	Domain     string
	Zone       string
	Annotation string
}

// SpaceRuleBook holds project-specific rules and ground facts for one Law Book Space.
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
	Verdict   string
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

// GateDecision records one secret-free pre-tool Rules decision: who, what, and why.
type GateDecision struct {
	AtUnix    int64  `json:"atUnix"`
	Agent     string `json:"agent"`
	Decision  string `json:"decision"`
	Category  string `json:"category"`
	RuleSpace string `json:"ruleSpace,omitempty"`
	ToolClass string `json:"toolClass,omitempty"`
	Why       string `json:"why"`
	Receipt   string `json:"receipt,omitempty"`
}

// PackItem describes a built-in local Memory & Rules safety pack.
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

// ReceiptItem unifies signed Rule verdicts and Memory receipt tokens with plain-English summaries.
type ReceiptItem struct {
	Kind          string
	ID            string
	Space         string
	Seq           uint64
	Verdict       string
	Summary       string
	FixHint       string
	RawQuery      string
	Token         string
	PostStateRoot string
	PolicyRoot    string
	AnchorTxID    string
	TimestampMS   int64
}

// TraceItem represents a hash-chained agent transition record.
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

// CommitItem represents a Git-DAG Space commit.
type CommitItem struct {
	Space      string `json:"repo"`
	Branch     string `json:"branch"`
	Seq        int64  `json:"seq"`
	CommitHash string `json:"commitHash"`
	TreeHash   string `json:"treeHash"`
	Message    string `json:"message"`
	ModelID    string `json:"modelId"`
	Timestamp  int64  `json:"timestamp,omitempty"`
}

// AccessLogItem represents one Memory read/write/unseal/export entry.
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

// NeedsRestart reports whether a docked hook-enabled agent has never fired a hook signal yet.
func (a AgentItem) NeedsRestart() bool {
	return a.Docked && a.LastSeenAt == 0 && a.HooksEnabled != nil && *a.HooksEnabled
}

// DoctorSnapshot holds the merged :18420 + :18422 traffic-light diagnosis.
type DoctorSnapshot struct {
	Available bool
	Verdict   string
	Checks    []DoctorCheckItem
	NextSteps []string
}

// DoctorCheckItem is a single health check row.
type DoctorCheckItem struct {
	Name   string `json:"name"`
	Status string `json:"status"`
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

// MetricsSnapshot holds local runtime telemetry from /v1/metrics/summary.
type MetricsSnapshot struct {
	Available      bool
	UptimeSeconds  float64
	Goroutines     float64
	HeapAllocBytes float64
	DiskFreeBytes  float64
	DiskFreeRatio  float64
	ReceiptsTotal  float64
	FragmentsTotal float64
}

// ActivityEvent is a single live feed item streamed from /events or recorded by user actions.
type ActivityEvent struct {
	At      time.Time
	Kind    string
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
	ListSpaceNotes(ctx context.Context, space string, limit int) ([]RecallNote, error)
	ListSpaceTree(ctx context.Context, space string) (SpaceTree, error)
	ReadSpaceFile(ctx context.Context, space string, file SpaceFile, reveal bool) (string, error)
	DiffSpace(ctx context.Context, space, fromCommit, toCommit string) ([]SpaceDiffEntry, error)
	Remember(ctx context.Context, space, text string) (string, error)
	ForgetNote(ctx context.Context, space string, seq int64) (string, error)
	Undo(ctx context.Context, captureID string) (string, error)
	SyncNow(ctx context.Context) (string, error)
	RunDoctor(ctx context.Context) (DoctorSnapshot, error)
	DecideEscalation(ctx context.Context, id string, approve bool) (string, error)
	VerifyToken(ctx context.Context, token string) (string, error)
	ApplyPack(ctx context.Context, packID string) (string, error)
	BackupNow(ctx context.Context) (string, error)
	SetKillSwitch(ctx context.Context, enabled bool) (string, error)
	SetMode(ctx context.Context, mode RuleMode, arg string) (string, error)
	PreviewShare(ctx context.Context, space string) (SharePreview, error)
	OpenProofCard(ctx context.Context) (string, error)
	CopyPRProof(ctx context.Context, space string) (string, error)
	CopyHandoff(ctx context.Context, space string) (string, error)
	ExportMarkdown(ctx context.Context, space, outDir string) (string, error)
	StartEngines(ctx context.Context) (string, error)
	ConnectAgent(ctx context.Context, agentID string) (string, error)
	TestRule(ctx context.Context, space, input string) (RuleTestResult, error)
	SubscribeEvents(ctx context.Context) (<-chan ActivityEvent, error)
}
