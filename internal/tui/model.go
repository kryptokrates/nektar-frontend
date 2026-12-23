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
type actionDoneMsg struct {
	res ActionResult
}
type sseEventMsg struct {
	ev ActivityEvent
	ok bool
}

// Model is the root Bubble Tea v2 state machine for the Claude-Code-style Nektar terminal UX.
type Model struct {
	ctx        context.Context
	cfg        Config
	ds         DataSource
	styles     themeStyles
	width      int
	height     int
	altScreen  bool
	inIntro    bool
	introFrame int
	tickCount  int
	loaded     bool
	refreshing bool
	lastErr    string

	activeTab   TabID
	showHelp    bool
	expanded    bool
	confirmKill bool

	// Per-tab cursor & subview state.
	brainSubView    int // 0=Sessions, 1=Spaces, 2=Search
	rulesSubView    int // 0=Rules, 1=Packs & Triggers, 2=Escalations
	receiptsSubView int // 0=All Receipts, 1=Proof Cards
	historySubView  int // 0=Traces, 1=Commits, 2=Access Log
	settingsSubView int // 0=Doctor Checks, 1=Hubs
	showRawMangle   bool
	cursors         map[TabID]int

	// Always-active Prompt-First state + fuzzy `/` palette + history.
	prompt        string
	paletteIdx    int
	promptHistory []string
	historyIdx    int
	lastEscAt     time.Time
	escArmed      bool

	// Brain recall state.
	searchQuery   string
	searchResults []RecallNote
	searchLoading bool
	searchErr     string

	// Live data + SSE stream.
	snap   Snapshot
	events []ActivityEvent
	sseCh  <-chan ActivityEvent

	// Transient toast notification.
	toastText   string
	toastIsErr  bool
	toastExpiry time.Time
}

// NewModel constructs the interactive dashboard model with safe zero-value defaults.
func NewModel(ctx context.Context, cfg Config, ds DataSource) Model {
	if cfg.RefreshInterval <= 0 {
		cfg.RefreshInterval = defaultRefreshInterval
	}
	if strings.TrimSpace(cfg.Version) == "" {
		cfg.Version = "dev"
	}
	skipIntro := cfg.SkipIntro || strings.TrimSpace(os.Getenv("NEKTAR_NO_ANIM")) == "1"
	return Model{
		ctx:        ctx,
		cfg:        cfg,
		ds:         ds,
		styles:     newThemeStyles(),
		width:      104,
		height:     30,
		altScreen:  !cfg.InlineMode,
		inIntro:    !skipIntro,
		activeTab:  cfg.InitialTab,
		cursors:    make(map[TabID]int),
		historyIdx: -1,
	}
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

func (m Model) runActionCmd(title string, fn func(context.Context) (string, error), refresh bool) tea.Cmd {
	ctx := m.ctx
	return func() tea.Msg {
		aCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		detail, err := fn(aCtx)
		return actionDoneMsg{res: ActionResult{Title: title, Detail: detail, Err: err, Refresh: refresh}}
	}
}

// Update handles Bubble Tea messages, context-scoped keybindings, and live async results.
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
		m.lastErr = SanitizeText(msg.err.Error())
		return m, nil
	}
	m.lastErr = ""
	m.snap = msg.snap
	m.clampAllCursors()
	return m, nil
}

func (m Model) handleRecallResult(msg recallResultMsg) (tea.Model, tea.Cmd) {
	m.searchLoading = false
	m.searchQuery = msg.query
	if msg.err != nil {
		m.searchErr = SanitizeText(msg.err.Error())
		m.searchResults = nil
		return m, nil
	}
	m.searchErr = ""
	m.searchResults = msg.notes
	m.activeTab = TabBrain
	m.brainSubView = 2
	m.cursors[TabBrain] = 0
	return m, nil
}

func (m Model) handleActionDone(msg actionDoneMsg) (tea.Model, tea.Cmd) {
	res := msg.res
	if res.Err != nil {
		m.setToast(res.Title+": "+SanitizeText(res.Err.Error()), true)
		m.pushEvent(ActivityEvent{
			At:      time.Now(),
			Kind:    "alert",
			Topic:   res.Title,
			Summary: SanitizeText(res.Err.Error()),
		})
		return m, nil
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
		return m, m.fetchSnapshotCmd()
	}
	return m, nil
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
	if keyStr != "esc" {
		m.escArmed = false
	}
	if handled, next, cmd := m.handleGlobalKey(keyStr); handled {
		return next, cmd
	}
	// Inline 1/2 approval shortcut when prompt is empty and an escalation is waiting.
	if m.prompt == "" && len(m.snap.Escalations) > 0 && (keyStr == "1" || keyStr == "2") {
		return m.triggerEscalationDecision(keyStr == "1")
	}
	return m.handlePromptKey(msg)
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

func (m Model) handleGlobalKey(keyStr string) (bool, tea.Model, tea.Cmd) {
	switch keyStr {
	case "ctrl+c":
		if m.prompt != "" {
			m.prompt = ""
			m.paletteIdx = 0
			m.historyIdx = -1
			return true, m, nil
		}
		return true, m, tea.Quit
	case "ctrl+d":
		if m.prompt == "" {
			return true, m, tea.Quit
		}
		return true, m, nil
	case "shift+tab":
		next, cmd := m.triggerCycleRuleMode()
		return true, next, cmd
	case "tab":
		return m.handleTabKey()
	case "alt+1", "alt+2", "alt+3", "alt+4", "alt+5", "alt+6", "alt+7":
		m.switchTab(TabID(keyStr[len(keyStr)-1] - '1'))
		return true, m, nil
	case "ctrl+right":
		m.switchTab(TabID((int(m.activeTab) + 1) % len(dashboardTabs)))
		return true, m, nil
	case "ctrl+left":
		m.switchTab(TabID((int(m.activeTab) + len(dashboardTabs) - 1) % len(dashboardTabs)))
		return true, m, nil
	case "ctrl+o":
		m.expanded = !m.expanded
		return true, m, nil
	case "ctrl+v":
		m.cycleSubView()
		return true, m, nil
	case "ctrl+y":
		next, cmd := m.triggerCopySelected()
		return true, next, cmd
	case "ctrl+r":
		m.refreshing = true
		m.setToast("Refreshing…", false)
		return true, m, m.fetchSnapshotCmd()
	case "ctrl+l":
		return true, m, tea.ClearScreen
	case "ctrl+p", "alt+up":
		m.stepPromptHistory(1)
		return true, m, nil
	case "ctrl+n", "alt+down":
		m.stepPromptHistory(-1)
		return true, m, nil
	case "up":
		m.handleArrowVertical(-1)
		return true, m, nil
	case "down":
		m.handleArrowVertical(1)
		return true, m, nil
	case "esc":
		next, cmd := m.handleEscapeKey()
		return true, next, cmd
	default:
		return false, m, nil
	}
}

func (m Model) handleTabKey() (bool, tea.Model, tea.Cmd) {
	if m.paletteOpen() {
		matches := m.activeSlashMatches()
		if len(matches) > 0 {
			sel := matches[clampInt(m.paletteIdx, 0, len(matches)-1)]
			m.prompt = "/" + sel.Name
			if strings.Contains(sel.Usage, "<") || strings.Contains(sel.Usage, "[") {
				m.prompt += " "
			}
			m.paletteIdx = 0
		}
		return true, m, nil
	}
	m.switchTab(TabID((int(m.activeTab) + 1) % len(dashboardTabs)))
	return true, m, nil
}

func (m *Model) handleArrowVertical(delta int) {
	if m.paletteOpen() {
		matches := m.activeSlashMatches()
		if len(matches) == 0 {
			m.paletteIdx = 0
			return
		}
		m.paletteIdx = clampInt(m.paletteIdx+delta, 0, len(matches)-1)
		return
	}
	m.moveCursor(delta)
}

func (m Model) handleEscapeKey() (tea.Model, tea.Cmd) {
	if m.prompt != "" {
		m.prompt = ""
		m.paletteIdx = 0
		m.historyIdx = -1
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

func (m Model) handlePromptKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	keyStr := msg.String()
	switch keyStr {
	case "enter":
		return m.submitPrompt()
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
// AltScreen defaults on (toggled live via /tui) and MouseMode stays None so native terminal
// text selection and copy/paste never break.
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
