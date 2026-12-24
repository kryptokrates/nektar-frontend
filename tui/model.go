package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

const (
	defaultRefreshInterval = 5 * time.Second
	introFrameInterval     = 60 * time.Millisecond
	doubleEscWindow        = 650 * time.Millisecond
	maxActivityEvents      = 30
	maxPromptHistory       = 40
)

type inputMode uint8

const (
	inputNone inputMode = iota
	inputSearch
	inputCommand
	inputRemember
	inputTestRule
)

type overlayKind uint8

const (
	overlayNone overlayKind = iota
	overlayHelp
	overlayDoctor
	overlayProofPreview
	overlayVerify
	overlaySpacePicker
)

type forgetTarget struct {
	Space string
	Seq   int64
	Label string
}

type introTickMsg time.Time
type heartbeatTickMsg time.Time
type pollTickMsg time.Time
type snapshotMsg struct {
	snap Snapshot
	err  error
}
type recallResultMsg struct {
	query string
	notes []RecallNote
	err   error
}
type spaceNotesMsg struct {
	space string
	notes []RecallNote
	err   error
}
type spaceTreeMsg struct {
	space string
	stamp int64
	tree  SpaceTree
	err   error
}
type spaceFileMsg struct {
	key    string
	text   string
	reveal bool
	err    error
}
type spaceDiffMsg struct {
	key     string
	text    string
	entries []SpaceDiffEntry
	err     error
}
type sharePreviewMsg struct {
	preview SharePreview
	err     error
}
type verifyDoneMsg struct {
	token  string
	result string
	err    error
}
type ruleTestDoneMsg struct {
	res RuleTestResult
	err error
}
type actionDoneMsg struct {
	res ActionResult
}
type sseEventMsg struct {
	ev ActivityEvent
	ok bool
}

// Model is the root Bubble Tea v2 state machine for Nektar's 3-view terminal cockpit
// (1 Now · 2 Memory · 3 Rules) — zero nested sidebars, 0ms warm start, zero crypto chrome.
type Model struct {
	ctx               context.Context
	cfg               Config
	ds                DataSource
	styles            themeStyles
	width             int
	height            int
	altScreen         bool
	skipIntro         bool
	inIntro           bool
	introFrame        int
	tickCount         int
	loaded            bool
	refreshing        bool
	autoBootAttempted bool
	autoBooting       bool
	lastErr           string

	activeTab     TabID
	activeSpace   string
	spacePinned   bool
	overlay       overlayKind
	pickerCursor  int
	pickerShowAll bool
	confirmKill   bool
	confirmForget *forgetTarget
	showRawMangle bool
	cursors       map[TabID]int

	// 2 Memory: Space notes/files + full scrollable Markdown reader + inline history.
	brainHistory      bool
	brainRuledOutOnly bool
	historyPath       string
	historyPathIsDir bool
	treeCursor       int
	historyCursor    int
	searchCursor     int
	readerScroll     int
	openDirs         map[string]bool
	spaceTrees       map[string]SpaceTree
	spaceNotes       map[string][]RecallNote
	notesLoading     string
	treeLoading      string
	treeErr          map[string]string
	fileCache        map[string]string
	fileErr          map[string]string
	fileLoading      string
	revealKey        string
	revealText       string
	diffCache        map[string]string
	diffEntries      map[string][]SpaceDiffEntry
	diffLoading      string
	pendingFocusPath string

	// Persisted dismissals for 1 Now items (key -> fingerprint).
	dismissed map[string]string

	// On-demand input bar (`/` search, `:` commands, `n` remember, `t` test rule).
	inputMode     inputMode
	prompt        string
	paletteIdx    int
	promptHistory []string
	historyIdx    int
	lastEscAt     time.Time
	escArmed      bool

	// Memory search (`/` — defaults to active Space, Tab toggles All Spaces).
	searchQuery     string
	searchAllSpaces bool
	searchResults   []RecallNote
	searchLoading   bool
	searchErr       string

	// Proof Shared-vs-Private preview (`p`) & offline verify (`/ nektarr1.*`).
	proofPreview        *SharePreview
	proofPreviewLoading bool
	proofPreviewErr     string
	verifyToken         string
	verifyResult        string
	verifyErr           string
	verifyLoading       bool

	// Live Rule Tester & 1-click Pack state (`t` / `:test` / `Enter` on pack).
	lastRuleTest       *RuleTestResult
	ruleTestLoading    bool
	packBusyID         string
	packApplied        map[string]bool
	packStatus         map[string]string
	packRuleCountPrior int

	// Live data + SSE stream.
	snap   Snapshot
	events []ActivityEvent
	sseCh  <-chan ActivityEvent

	// Transient toast notification.
	toastText   string
	toastIsErr  bool
	toastExpiry time.Time
}

// NewModel constructs the 3-view interactive cockpit with 0ms warm start by default.
func NewModel(ctx context.Context, cfg Config, ds DataSource) Model {
	if cfg.RefreshInterval <= 0 {
		cfg.RefreshInterval = defaultRefreshInterval
	}
	if strings.TrimSpace(cfg.Version) == "" {
		cfg.Version = "dev"
	}
	if strings.TrimSpace(cfg.CWD) == "" {
		if wd, err := os.Getwd(); err == nil {
			cfg.CWD = wd
		}
	}
	skipIntro := cfg.SkipIntro || strings.TrimSpace(os.Getenv("NEKTAR_NO_ANIM")) == "1"
	m := Model{
		ctx:        ctx,
		cfg:        cfg,
		ds:         ds,
		styles:     newThemeStyles(),
		width:      120,
		height:     32,
		altScreen:  !cfg.InlineMode,
		skipIntro:  skipIntro,
		inIntro:    false, // 0ms warm start; intro runs only when cold-booting stopped daemons
		activeTab:  cfg.InitialTab,
		cursors:    make(map[TabID]int),
		historyIdx: -1,
	}
	if slug := cwdRepoSlug(cfg.CWD); slug != "" {
		m.activeSpace = slug
	}
	m.resetBrainCaches()
	m.dismissed = loadDismissed(m.dismissedPath())
	return m
}

// Run launches the Bubble Tea v2 program and blocks until the user quits.
func Run(ctx context.Context, cfg Config, ds DataSource) error {
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	m := NewModel(runCtx, cfg, ds)
	if !cfg.DisableSSE && ds != nil {
		if ch, err := ds.SubscribeEvents(runCtx); err == nil {
			m.sseCh = ch
		}
	}
	p := tea.NewProgram(m, tea.WithContext(runCtx))
	_, err := p.Run()
	return err
}

// Init kicks off the initial parallel snapshot fetch, live ticks, and SSE listener with 0ms delay.
func (m Model) Init() tea.Cmd {
	cmds := []tea.Cmd{
		m.fetchSnapshotCmd(),
		heartbeatCmd(),
		pollCmd(m.cfg.RefreshInterval),
	}
	if m.inIntro {
		cmds = append(cmds, introTickCmd())
	}
	if m.sseCh != nil {
		cmds = append(cmds, waitForSSECmd(m.sseCh))
	}
	return tea.Batch(cmds...)
}

func introTickCmd() tea.Cmd {
	return tea.Tick(introFrameInterval, func(t time.Time) tea.Msg {
		return introTickMsg(t)
	})
}

func heartbeatCmd() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg {
		return heartbeatTickMsg(t)
	})
}

func pollCmd(d time.Duration) tea.Cmd {
	return tea.Tick(d, func(t time.Time) tea.Msg {
		return pollTickMsg(t)
	})
}

func waitForSSECmd(ch <-chan ActivityEvent) tea.Cmd {
	return func() tea.Msg {
		ev, ok := <-ch
		return sseEventMsg{ev: ev, ok: ok}
	}
}

func (m Model) fetchSnapshotCmd() tea.Cmd {
	ds, ctx := m.ds, m.ctx
	return func() tea.Msg {
		if ds == nil {
			return snapshotMsg{}
		}
		fCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		snap, err := ds.FetchSnapshot(fCtx)
		return snapshotMsg{snap: snap, err: err}
	}
}

func (m Model) recallCmd(query, space string) tea.Cmd {
	ds, ctx := m.ds, m.ctx
	return func() tea.Msg {
		if ds == nil {
			return recallResultMsg{query: query}
		}
		rCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		notes, err := ds.Recall(rCtx, query, space, 20)
		return recallResultMsg{query: query, notes: notes, err: err}
	}
}

func (m Model) previewShareCmd(space string) tea.Cmd {
	ds, ctx := m.ds, m.ctx
	return func() tea.Msg {
		if ds == nil {
			return sharePreviewMsg{err: context.Canceled}
		}
		pCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
		defer cancel()
		prev, err := ds.PreviewShare(pCtx, space)
		return sharePreviewMsg{preview: prev, err: err}
	}
}

func (m Model) verifyTokenCmd(tok string) tea.Cmd {
	ds, ctx := m.ds, m.ctx
	return func() tea.Msg {
		if ds == nil {
			return verifyDoneMsg{token: tok, err: context.Canceled}
		}
		vCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
		defer cancel()
		res, err := ds.VerifyToken(vCtx, tok)
		return verifyDoneMsg{token: tok, result: res, err: err}
	}
}

func (m Model) testRuleCmd(space, input string) tea.Cmd {
	ds, ctx := m.ds, m.ctx
	return func() tea.Msg {
		if ds == nil {
			return ruleTestDoneMsg{err: context.Canceled}
		}
		tCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		res, err := ds.TestRule(tCtx, space, input)
		return ruleTestDoneMsg{res: res, err: err}
	}
}

func (m Model) runActionCmd(title string, fn func(context.Context) (string, error), refresh bool) tea.Cmd {
	ctx := m.ctx
	return func() tea.Msg {
		aCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		detail, err := fn(aCtx)
		return actionDoneMsg{res: ActionResult{Title: title, Detail: detail, Err: err, Refresh: refresh}}
	}
}

// Update handles Bubble Tea messages, direct single-key gestures, and live async results.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil
	case introTickMsg:
		return m.handleIntroTick()
	case heartbeatTickMsg:
		return m.handleHeartbeatTick()
	case pollTickMsg:
		if m.refreshing {
			return m, pollCmd(m.cfg.RefreshInterval)
		}
		m.refreshing = true
		return m, tea.Batch(m.fetchSnapshotCmd(), pollCmd(m.cfg.RefreshInterval))
	case snapshotMsg:
		return m.handleSnapshot(msg)
	case recallResultMsg:
		return m.handleRecallResult(msg)
	case spaceNotesMsg:
		return m.handleSpaceNotes(msg)
	case spaceTreeMsg:
		return m.handleSpaceTree(msg)
	case spaceFileMsg:
		return m.handleSpaceFile(msg)
	case spaceDiffMsg:
		return m.handleSpaceDiff(msg)
	case sharePreviewMsg:
		return m.handleSharePreview(msg)
	case verifyDoneMsg:
		return m.handleVerifyDone(msg)
	case ruleTestDoneMsg:
		return m.handleRuleTestDone(msg)
	case actionDoneMsg:
		return m.handleActionDone(msg)
	case sseEventMsg:
		return m.handleSSEEvent(msg)
	case tea.KeyPressMsg:
		return m.handleKeyPress(msg)
	default:
		return m, nil
	}
}

func (m Model) handleIntroTick() (tea.Model, tea.Cmd) {
	if !m.inIntro {
		return m, nil
	}
	m.introFrame++
	if m.introFrame >= introTotalFrames && !m.autoBooting {
		m.inIntro = false
		return m, nil
	}
	if m.introFrame >= introTotalFrames*2 {
		m.inIntro = false
		return m, nil
	}
	return m, introTickCmd()
}

func (m Model) handleHeartbeatTick() (tea.Model, tea.Cmd) {
	m.tickCount++
	for i := range m.snap.UndoQueue {
		if m.snap.UndoQueue[i].RemainingSec > 0 {
			m.snap.UndoQueue[i].RemainingSec--
		}
	}
	if m.escArmed && time.Since(m.lastEscAt) >= doubleEscWindow {
		m.escArmed = false
	}
	if m.toastText != "" && !m.toastExpiry.IsZero() && time.Now().After(m.toastExpiry) {
		m.toastText = ""
		m.toastIsErr = false
	}
	return m, heartbeatCmd()
}

func (m Model) handleSnapshot(msg snapshotMsg) (tea.Model, tea.Cmd) {
	m.refreshing = false
	m.loaded = true
	if msg.err != nil {
		m.lastErr = FriendlyEngineError(msg.err, "")
		return m, nil
	}
	m.lastErr = ""
	m.snap = msg.snap
	m.reconcileActiveSpace()
	m.clampAllCursors()
	m.invalidateStaleSpaceTree()

	if m.cfg.AutoStartEngines && !m.autoBootAttempted && m.ds != nil &&
		(!msg.snap.BrainEngine.Online || !msg.snap.RulesEngine.Online) {
		m.autoBootAttempted = true
		m.autoBooting = true
		var cmds []tea.Cmd
		if !m.skipIntro && !msg.snap.BrainEngine.Online && !msg.snap.RulesEngine.Online {
			m.inIntro = true
			m.introFrame = 0
			cmds = append(cmds, introTickCmd())
		}
		cmds = append(cmds, m.runActionCmd("Auto-boot", m.ds.StartEngines, true))
		return m, tea.Batch(cmds...)
	}
	return m, m.maybeFetchForTab()
}

func isInternalProofSpace(name string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(name)), "proof-")
}

func (m Model) defaultVisibleSpace() string {
	for _, sp := range m.snap.Spaces {
		if !isInternalProofSpace(sp.Name) && max(sp.NoteCount, sp.FileCount) > 0 {
			return sp.Name
		}
	}
	for _, sp := range m.snap.Spaces {
		if !isInternalProofSpace(sp.Name) {
			return sp.Name
		}
	}
	if len(m.snap.Spaces) > 0 {
		return m.snap.Spaces[0].Name
	}
	return ""
}

func (m *Model) reconcileActiveSpace() {
	if len(m.snap.Spaces) == 0 {
		if m.activeSpace == "" {
			m.activeSpace = firstNonEmpty(cwdRepoSlug(m.cfg.CWD), "personal")
		}
		return
	}
	if m.spacePinned && m.activeSpace != "" {
		return
	}
	cwdSlug := cwdRepoSlug(m.cfg.CWD)
	if cwdSlug != "" {
		want := normalizeSpaceKey(cwdSlug)
		for _, sp := range m.snap.Spaces {
			if normalizeSpaceKey(sp.Name) == want {
				m.activeSpace = sp.Name
				m.spacePinned = true
				return
			}
		}
	}
	if m.activeSpace != "" && !isInternalProofSpace(m.activeSpace) {
		for _, sp := range m.snap.Spaces {
			if normalizeSpaceKey(sp.Name) == normalizeSpaceKey(m.activeSpace) {
				m.activeSpace = sp.Name
				return
			}
		}
	}
	m.activeSpace = m.defaultVisibleSpace()
}

func (m Model) currentSpace() string {
	if s := strings.TrimSpace(m.activeSpace); s != "" {
		return s
	}
	if d := m.defaultVisibleSpace(); d != "" {
		return d
	}
	return firstNonEmpty(cwdRepoSlug(m.cfg.CWD), "personal")
}

func (m Model) isCwdSpace(space string) bool {
	slug := cwdRepoSlug(m.cfg.CWD)
	if slug == "" || normalizeSpaceKey(slug) != normalizeSpaceKey(space) {
		return false
	}
	// Only label "(this repo)" when cwd actually contains a .git directory/file (never $HOME).
	_, err := os.Stat(filepath.Join(strings.TrimSpace(m.cfg.CWD), ".git"))
	return err == nil
}

func (m *Model) maybeFetchForTab() tea.Cmd {
	return m.maybeFetchBrain()
}

func (m Model) handleRecallResult(msg recallResultMsg) (tea.Model, tea.Cmd) {
	m.searchLoading = false
	m.searchQuery = msg.query
	m.searchCursor = 0
	m.readerScroll = 0
	m.activeTab = TabBrain
	if msg.err != nil {
		m.searchErr = FriendlyEngineError(msg.err, "Memory")
		m.searchResults = nil
		return m, nil
	}
	m.searchErr = ""
	m.searchResults = msg.notes
	return m, nil
}

func (m Model) handleSharePreview(msg sharePreviewMsg) (tea.Model, tea.Cmd) {
	m.proofPreviewLoading = false
	if msg.err != nil {
		m.proofPreviewErr = FriendlyEngineError(msg.err, "Memory")
		m.proofPreview = nil
		return m, nil
	}
	m.proofPreviewErr = ""
	prev := msg.preview
	m.proofPreview = &prev
	return m, nil
}

func (m Model) handleVerifyDone(msg verifyDoneMsg) (tea.Model, tea.Cmd) {
	m.verifyLoading = false
	m.verifyToken = msg.token
	if msg.err != nil {
		m.verifyErr = FriendlyEngineError(msg.err, "Rules")
		m.verifyResult = ""
		m.setToast("Verify failed: "+m.verifyErr, true)
		return m, nil
	}
	m.verifyErr = ""
	m.verifyResult = SanitizeText(msg.result)
	m.setToast(m.verifyResult, false)
	return m, nil
}

func (m Model) handleRuleTestDone(msg ruleTestDoneMsg) (tea.Model, tea.Cmd) {
	m.ruleTestLoading = false
	if msg.err != nil {
		friendly := FriendlyEngineError(msg.err, "Rules")
		m.setToast("Rule test: "+friendly, true)
		return m, nil
	}
	res := msg.res
	m.lastRuleTest = &res
	m.activeTab = TabRules
	verdict := strings.ToUpper(strings.TrimSpace(res.Verdict))
	isBlock := verdict == "BLOCKED" || verdict == "DENIED"
	summary := verdict + " · " + truncateEllipsis(res.Input, 44)
	m.setToast(summary, isBlock)
	m.pushEvent(ActivityEvent{
		At:      time.Now(),
		Kind:    "action",
		Topic:   "Rule Test",
		Summary: summary,
	})
	return m, nil
}

func (m Model) handleActionDone(msg actionDoneMsg) (tea.Model, tea.Cmd) {
	res := msg.res
	if res.Title == "Auto-boot" {
		m.autoBooting = false
		m.inIntro = false
	}
	needsClear := m.altScreen && (res.Title == "Proof" || res.Title == "Handoff" || res.Title == "Setup" || res.Title == "Up")
	var cmds []tea.Cmd
	if needsClear {
		cmds = append(cmds, tea.ClearScreen)
	}
	if strings.HasPrefix(res.Title, "Protect:") {
		packID := strings.TrimPrefix(res.Title, "Protect:")
		if m.packBusyID == packID {
			m.packBusyID = ""
		}
		if m.packStatus == nil {
			m.packStatus = make(map[string]string)
		}
		if m.packApplied == nil {
			m.packApplied = make(map[string]bool)
		}
		if res.Err != nil {
			friendly := FriendlyEngineError(res.Err, "Protect")
			m.packStatus[packID] = "✕ " + friendly
			m.setToast("Protect: "+friendly, true)
			m.pushEvent(ActivityEvent{At: time.Now(), Kind: "alert", Topic: "Protect", Summary: friendly})
			return m, tea.Batch(cmds...)
		}
		m.packApplied[packID] = true
		m.packStatus[packID] = "✓ Synced at " + time.Now().Format("15:04:05")
		detail := SanitizeText(res.Detail)
		if detail == "" {
			detail = "Armed " + packID + " & synced IDE hooks"
		}
		m.setToast(detail, false)
		m.pushEvent(ActivityEvent{At: time.Now(), Kind: "action", Topic: "Protect", Summary: detail})
		m.refreshing = true
		cmds = append(cmds, m.fetchSnapshotCmd(), m.maybeFetchForTab())
		return m, tea.Batch(cmds...)
	}
	if res.Err != nil {
		friendly := FriendlyEngineError(res.Err, res.Title)
		m.setToast(res.Title+": "+friendly, true)
		m.pushEvent(ActivityEvent{
			At:      time.Now(),
			Kind:    "alert",
			Topic:   res.Title,
			Summary: friendly,
		})
		return m, tea.Batch(cmds...)
	}
	detail := SanitizeText(res.Detail)
	if detail == "" {
		detail = res.Title + " complete"
	}
	m.setToast(detail, false)
	m.pushEvent(ActivityEvent{
		At:      time.Now(),
		Kind:    "action",
		Topic:   res.Title,
		Summary: detail,
	})
	if res.Refresh {
		m.refreshing = true
		m.resetBrainCaches()
		cmds = append(cmds, m.fetchSnapshotCmd(), m.maybeFetchForTab())
	}
	return m, tea.Batch(cmds...)
}

func (m Model) handleSSEEvent(msg sseEventMsg) (tea.Model, tea.Cmd) {
	if !msg.ok {
		m.sseCh = nil
		return m, nil
	}
	m.pushEvent(msg.ev)
	cmds := []tea.Cmd{waitForSSECmd(m.sseCh)}
	if !m.refreshing {
		m.refreshing = true
		cmds = append(cmds, m.fetchSnapshotCmd())
	}
	return m, tea.Batch(cmds...)
}

func (m *Model) setToast(text string, isErr bool) {
	m.toastText = SanitizeText(text)
	m.toastIsErr = isErr
	m.toastExpiry = time.Now().Add(5 * time.Second)
}

func (m *Model) pushEvent(ev ActivityEvent) {
	ev.Topic = SanitizeText(ev.Topic)
	ev.Summary = SanitizeText(ev.Summary)
	if ev.At.IsZero() {
		ev.At = time.Now()
	}
	m.events = append([]ActivityEvent{ev}, m.events...)
	if len(m.events) > maxActivityEvents {
		m.events = m.events[:maxActivityEvents]
	}
}

// View renders the 3-view Bubble Tea v2 cockpit. MouseMode stays None so native terminal
// text selection and copy/paste always work cleanly.
func (m Model) View() tea.View {
	var body string
	if m.inIntro {
		body = m.renderIntroScreen()
	} else {
		body = m.renderDashboard()
	}
	v := tea.NewView(body)
	v.AltScreen = m.altScreen
	v.MouseMode = tea.MouseModeNone
	v.WindowTitle = "nektar · Memory & Rules"
	return v
}
