package tui

import (
	"context"
	"os"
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
	inputTodo
	inputSellPrice
)

type paneFocusKind uint8

const (
	focusSidebar paneFocusKind = iota
	focusMain
)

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
	key  string
	text string
	err  error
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

// Model is the root Bubble Tea v2 state machine for Nektar's keyboard-driven terminal cockpit.
type Model struct {
	ctx               context.Context
	cfg               Config
	ds                DataSource
	styles            themeStyles
	width             int
	height            int
	altScreen         bool
	inIntro           bool
	introFrame        int
	tickCount         int
	loaded            bool
	refreshing        bool
	autoBootAttempted bool
	autoBooting       bool
	lastErr           string

	activeTab         TabID
	paneFocus         paneFocusKind
	showHelp          bool
	expanded          bool
	confirmKill       bool
	sellPriceSpace    string
	sellPricePubCount int
	confirmSell       *pendingSell
	confirmSellStop   *SellingSpaceItem

	// Per-tab Finder sidebar selection indices.
	rulesSec      int // 0=All Agents, 1=1-Click Packs, 2=Waiting, 3+=Project Spaces
	receiptsSec   int // 0=Verdicts, 1=Activity Log
	walletSec     int // 0=Overview, 1=Earned, 2=Spent, 3=Payments
	agentsSec     int // 0=AI Agents, 1=Health, 2=Sync & Backups, 3=Hubs
	showFundAddr  bool
	showRawMangle bool
	cursors       map[TabID]int

	// Brain: Spaces (sidebar, cursors[TabBrain]) │ Files or History │ File / Edit reader.
	brainHistory     bool            // middle column shows the Space's edit history instead of files
	treeCursor       int             // cursor inside the visible file-tree rows
	historyCursor    int             // cursor inside the Space history
	searchCursor     int             // cursor inside bottom-bar search results
	openDirs         map[string]bool // explicit folder open/closed state (space + "\x00" + dir)
	spaceTrees       map[string]SpaceTree
	treeLoading      string
	treeErr          map[string]string
	fileCache        map[string]string // never holds Locked Vault plaintext
	fileErr          map[string]string
	fileLoading      string
	revealKey        string // space + "\x00" + path of the one revealed Locked Vault file (RAM only)
	revealText       string
	diffCache        map[string]string
	diffLoading      string
	pendingFocusPath string // file to select once the Space tree loads (after opening a search hit)

	// Home dashboard: shared todos + persisted alert dismissals (key -> fingerprint).
	todos          []TodoItem
	todosLoaded    bool
	todosLoading   bool
	todosFetchedAt time.Time
	todosErr       string
	dismissed      map[string]string

	// On-demand input bar (`/` search, `:` commands, `n` remember, `t` test rule).
	inputMode     inputMode
	prompt        string
	paletteIdx    int
	promptHistory []string
	historyIdx    int
	lastEscAt     time.Time
	escArmed      bool

	// Brain search (bottom bar `/`).
	searchQuery   string
	searchResults []RecallNote
	searchLoading bool
	searchErr     string

	// Live Rule Tester state (`t` / `:test`).
	lastRuleTest    *RuleTestResult
	ruleTestLoading bool

	// Live data + SSE stream.
	snap   Snapshot
	events []ActivityEvent
	sseCh  <-chan ActivityEvent

	// Transient toast notification.
	toastText   string
	toastIsErr  bool
	toastExpiry time.Time
}

// NewModel constructs the interactive cockpit model with safe zero-value defaults.
func NewModel(ctx context.Context, cfg Config, ds DataSource) Model {
	if cfg.RefreshInterval <= 0 {
		cfg.RefreshInterval = defaultRefreshInterval
	}
	if strings.TrimSpace(cfg.Version) == "" {
		cfg.Version = "dev"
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
		inIntro:    !skipIntro,
		activeTab:  cfg.InitialTab,
		paneFocus:  focusMain,
		cursors:    make(map[TabID]int),
		historyIdx: -1,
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

// Init kicks off the animated intro, initial parallel snapshot fetch, live ticks, and SSE listener.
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
	ds := m.ds
	ctx := m.ctx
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
	ds := m.ds
	ctx := m.ctx
	return func() tea.Msg {
		if ds == nil {
			return recallResultMsg{query: query}
		}
		rCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		notes, err := ds.Recall(rCtx, query, space, 15)
		return recallResultMsg{query: query, notes: notes, err: err}
	}
}

func (m Model) testRuleCmd(space, input string) tea.Cmd {
	ds := m.ds
	ctx := m.ctx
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

// Update handles Bubble Tea messages, direct cockpit keys, and live async results.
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
	case spaceTreeMsg:
		return m.handleSpaceTree(msg)
	case spaceFileMsg:
		return m.handleSpaceFile(msg)
	case spaceDiffMsg:
		return m.handleSpaceDiff(msg)
	case todosMsg:
		return m.handleTodos(msg)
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
	if m.introFrame >= introTotalFrames {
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
	m.clampAllCursors()
	m.invalidateStaleSpaceTree()

	if m.cfg.AutoStartEngines && !m.autoBootAttempted && m.ds != nil &&
		(!msg.snap.BrainEngine.Online || !msg.snap.RulesEngine.Online) {
		m.autoBootAttempted = true
		m.autoBooting = true
		return m, m.runActionCmd("Auto-boot", m.ds.StartEngines, true)
	}
	return m, m.maybeFetchForTab()
}

// maybeFetchForTab lazily loads data the visible tab needs (Space trees in Brain, todos on Home).
func (m *Model) maybeFetchForTab() tea.Cmd {
	return tea.Batch(m.maybeFetchBrain(), m.maybeFetchTodos())
}

func (m Model) handleRecallResult(msg recallResultMsg) (tea.Model, tea.Cmd) {
	m.searchLoading = false
	m.searchQuery = msg.query
	m.searchCursor = 0
	m.activeTab = TabBrain
	m.paneFocus = focusMain
	if msg.err != nil {
		m.searchErr = FriendlyEngineError(msg.err, "Brain")
		m.searchResults = nil
		return m, nil
	}
	m.searchErr = ""
	m.searchResults = msg.notes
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
	m.paneFocus = focusMain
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
	}
	needsClear := m.altScreen && (res.Title == "Receipt" || res.Title == "Proof" || res.Title == "Handoff" || res.Title == "Setup" || res.Title == "Up")
	var cmds []tea.Cmd
	if needsClear {
		cmds = append(cmds, tea.ClearScreen)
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
		m.todosLoaded = false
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

func (m Model) handleKeyPress(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	keyStr := msg.String()
	if m.inIntro {
		if keyStr == "ctrl+c" {
			return m, tea.Quit
		}
		m.inIntro = false
		return m, nil
	}
	if m.showHelp {
		if keyStr == "ctrl+c" {
			return m, tea.Quit
		}
		if keyStr == "esc" || keyStr == "enter" || keyStr == "q" || keyStr == "?" {
			m.showHelp = false
		}
		return m, nil
	}
	if m.confirmKill {
		return m.handleKillConfirmKey(keyStr)
	}
	if m.confirmSell != nil || m.confirmSellStop != nil {
		return m.handleSellConfirmKey(keyStr)
	}
	if m.inputMode != inputNone {
		return m.handleInputOverlayKey(msg)
	}
	if keyStr != "esc" {
		m.escArmed = false
	}
	return m.handleCockpitKey(keyStr)
}

func (m Model) handleKillConfirmKey(keyStr string) (tea.Model, tea.Cmd) {
	switch keyStr {
	case "1", "y", "enter":
		m.confirmKill = false
		return m.triggerToggleKillSwitch()
	case "2", "n", "esc":
		m.confirmKill = false
		m.setToast("Kill switch unchanged", false)
		return m, nil
	case "ctrl+c":
		return m, tea.Quit
	default:
		return m, nil
	}
}

func (m Model) handleInputOverlayKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	keyStr := msg.String()
	switch keyStr {
	case "esc", "ctrl+c":
		m.closeInput()
		return m, nil
	case "enter":
		return m.submitPrompt()
	case "tab":
		if m.inputMode == inputCommand {
			m.autocompleteCommand()
		}
		return m, nil
	case "up", "ctrl+p":
		if m.inputMode == inputCommand {
			m.stepCommandPalette(-1)
		} else {
			m.stepPromptHistory(1)
		}
		return m, nil
	case "down", "ctrl+n":
		if m.inputMode == inputCommand {
			m.stepCommandPalette(1)
		} else {
			m.stepPromptHistory(-1)
		}
		return m, nil
	case "backspace", "ctrl+h":
		runes := []rune(m.prompt)
		if len(runes) > 0 {
			m.prompt = string(runes[:len(runes)-1])
			m.paletteIdx = 0
		}
		return m, nil
	case "ctrl+u":
		m.prompt = ""
		m.paletteIdx = 0
		return m, nil
	default:
		if text := msg.Key().Text; text != "" && len(m.prompt) < 240 {
			m.prompt += SanitizeInput(text)
			m.paletteIdx = 0
		}
		return m, nil
	}
}

func (m Model) handleCockpitKey(keyStr string) (tea.Model, tea.Cmd) {
	if m.activeTab == TabBrain {
		if next, cmd, handled := m.handleBrainKey(keyStr); handled {
			return next, cmd
		}
	}
	if m.activeTab == TabHome {
		if next, cmd, handled := m.handleHomeKey(keyStr); handled {
			return next, cmd
		}
	}
	switch keyStr {
	case "q", "ctrl+c", "ctrl+d":
		return m, tea.Quit
	case "?":
		m.showHelp = true
		return m, nil
	case "/":
		m.openInput(inputSearch)
		return m, nil
	case ":":
		m.openInput(inputCommand)
		return m, nil
	case "n":
		m.openInput(inputRemember)
		return m, nil
	case "t":
		m.activeTab = TabRules
		m.paneFocus = focusMain
		m.openInput(inputTestRule)
		return m, nil
	case "1", "2", "3", "4", "5", "6":
		tabs := m.visibleTabs()
		idx := int(keyStr[0] - '1')
		if idx >= 0 && idx < len(tabs) {
			m.switchTab(tabs[idx].ID)
		}
		return m, m.maybeFetchForTab()
	case "alt+1", "alt+2", "alt+3", "alt+4", "alt+5", "alt+6":
		tabs := m.visibleTabs()
		idx := int(keyStr[len(keyStr)-1] - '1')
		if idx >= 0 && idx < len(tabs) {
			m.switchTab(tabs[idx].ID)
		}
		return m, m.maybeFetchForTab()
	case "tab", "]", "ctrl+right":
		m.switchTab(m.stepVisibleTab(1))
		return m, m.maybeFetchForTab()
	case "[", "ctrl+left":
		m.switchTab(m.stepVisibleTab(-1))
		return m, m.maybeFetchForTab()
	case "+":
		m.openInput(inputTodo)
		return m, nil
	case "left", "h":
		if m.hasSidebar() {
			m.paneFocus = focusSidebar
		}
		return m, nil
	case "right", "l":
		if m.hasSidebar() {
			m.paneFocus = focusMain
		}
		return m, nil
	case "up", "k":
		m.moveActiveCursor(-1)
		return m, nil
	case "down", "j":
		m.moveActiveCursor(1)
		return m, nil
	case "enter":
		return m.handleEnterKey()
	case "o", "ctrl+o":
		m.expanded = !m.expanded
		return m, nil
	case "v", "ctrl+v":
		m.cycleSubView()
		return m, nil
	default:
		return m.handleCockpitActionKey(keyStr)
	}
}

func (m Model) handleEnterKey() (tea.Model, tea.Cmd) {
	if m.hasSidebar() && m.paneFocus == focusSidebar {
		m.paneFocus = focusMain
		return m, nil
	}
	if m.activeTab == TabRules && m.rulesSec == 1 && len(m.snap.Packs) > 0 {
		p := m.snap.Packs[clampInt(m.cursors[TabRules], 0, len(m.snap.Packs)-1)]
		return m.triggerApplyPack(p.ID)
	}
	if m.activeTab == TabAgents && m.agentsSec == 0 && len(m.snap.Agents) > 0 {
		a := m.snap.Agents[clampInt(m.cursors[TabAgents], 0, len(m.snap.Agents)-1)]
		return m.triggerConnectAgent(a.ID)
	}
	m.expanded = !m.expanded
	return m, nil
}

func (m Model) handleCockpitActionKey(keyStr string) (tea.Model, tea.Cmd) {
	switch keyStr {
	case "shift+tab":
		return m.triggerCycleRuleMode()
	case "u":
		return m.triggerUndo()
	case "s":
		return m.triggerStartEngines()
	case "y", "ctrl+y":
		return m.triggerCopySelected()
	case "r", "ctrl+r":
		m.refreshing = true
		m.resetBrainCaches()
		m.todosLoaded = false
		m.setToast("Refreshing…", false)
		return m, tea.Batch(m.fetchSnapshotCmd(), m.maybeFetchForTab())
	case "i":
		m.altScreen = !m.altScreen
		if m.altScreen {
			m.setToast("Switched to Fullscreen renderer", false)
		} else {
			m.setToast("Switched to Inline scrollback renderer", false)
		}
		return m, nil
	case "m":
		if m.activeTab == TabRules {
			m.showRawMangle = !m.showRawMangle
		}
		return m, nil
	case "p":
		if m.activeTab == TabReceipts || m.activeTab == TabHome {
			return m.triggerOpenProof()
		}
		return m, nil
	case "d":
		return m.triggerDoctor()
	case "f":
		if m.activeTab == TabWallet {
			m.showFundAddr = !m.showFundAddr
		}
		return m, nil
	case "$":
		return m.handleSellKey()
	case "a":
		if len(m.snap.Escalations) > 0 {
			return m.triggerEscalationDecision(true)
		}
		return m, nil
	case "x":
		if len(m.snap.Escalations) > 0 {
			return m.triggerEscalationDecision(false)
		}
		return m, nil
	case "esc":
		return m.handleEscapeKey()
	case "ctrl+l":
		return m, tea.ClearScreen
	default:
		return m, nil
	}
}

func (m *Model) openInput(mode inputMode) {
	m.inputMode = mode
	m.prompt = ""
	m.paletteIdx = 0
	m.historyIdx = -1
	m.escArmed = false
}

func (m *Model) closeInput() {
	m.inputMode = inputNone
	m.prompt = ""
	m.paletteIdx = 0
	m.historyIdx = -1
}

func (m *Model) autocompleteCommand() {
	matches := m.activeSlashMatches()
	if len(matches) == 0 {
		return
	}
	sel := matches[clampInt(m.paletteIdx, 0, len(matches)-1)]
	m.prompt = sel.Name
	if strings.Contains(sel.Usage, "<") || strings.Contains(sel.Usage, "[") {
		m.prompt += " "
	}
	m.paletteIdx = 0
}

func (m *Model) stepCommandPalette(delta int) {
	matches := m.activeSlashMatches()
	if len(matches) == 0 {
		m.paletteIdx = 0
		return
	}
	m.paletteIdx = clampInt(m.paletteIdx+delta, 0, len(matches)-1)
}

func (m Model) handleEscapeKey() (tea.Model, tea.Cmd) {
	if m.activeTab == TabRules && m.lastRuleTest != nil {
		m.lastRuleTest = nil
		m.escArmed = false
		return m, nil
	}
	if m.expanded {
		m.expanded = false
		m.escArmed = false
		return m, nil
	}
	now := time.Now()
	if m.escArmed && now.Sub(m.lastEscAt) <= doubleEscWindow {
		m.escArmed = false
		return m.triggerUndo()
	}
	m.escArmed = true
	m.lastEscAt = now
	return m, nil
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

// View renders the declarative Bubble Tea v2 view:
// AltScreen defaults on (toggled live via `i` / `:tui`) and MouseMode stays None so native
// terminal text selection and copy/paste never break.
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
	v.WindowTitle = "nektar · Brain & Rules"
	return v
}
