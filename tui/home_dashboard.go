package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// Home = the action dashboard: Alerts (only things that need you) + Todos on the left,
// Today + Protection on the right. One list, one action per row.

const (
	todosRefreshInterval = 30 * time.Second
	homeTodoLimit        = 8
	dismissedFileName    = "tui-dismissed.json"
)

type todosMsg struct {
	items []TodoItem
	err   error
}

type homeAlert struct {
	Key         string
	Fingerprint string
	Kind        string // approval | blocked | health | secret
	Title       string
	Detail      string
}

type homeRow struct {
	Alert *homeAlert
	Todo  *TodoItem
}

// ---- alerts ----

func (m Model) computeAlerts() []homeAlert {
	var out []homeAlert
	for _, e := range m.snap.Escalations {
		out = append(out, homeAlert{
			Key: "approval:" + e.ID, Fingerprint: e.ID, Kind: "approval",
			Title:  "Approval needed — " + firstNonEmpty(SanitizeText(e.Summary), SanitizeText(e.Action), "an agent is waiting"),
			Detail: "Space " + firstNonEmpty(SanitizeText(e.Space), "default") + " · a Allow once · x Deny",
		})
	}
	cutoff := time.Now().Add(-24 * time.Hour).UnixMilli()
	blocked, latest := 0, ""
	for _, r := range m.snap.Receipts {
		v := strings.ToUpper(r.Verdict)
		if (v == "DENIED" || v == "BLOCKED") && r.TimestampMS >= cutoff {
			blocked++
			if latest == "" {
				latest = r.ID + "\x00" + SanitizeText(r.Summary)
			}
		}
	}
	if blocked > 0 {
		id, summary, _ := strings.Cut(latest, "\x00")
		out = append(out, homeAlert{
			Key: "blocked", Fingerprint: fmt.Sprintf("%d:%s", blocked, id), Kind: "blocked",
			Title:  fmt.Sprintf("Rules blocked %s in the last 24h", plural(blocked, "action")),
			Detail: "Latest: " + summary,
		})
	}
	if m.snap.Doctor.Available {
		for _, c := range m.snap.Doctor.Checks {
			if !strings.EqualFold(c.Status, "red") {
				continue
			}
			out = append(out, homeAlert{
				Key: "health:" + c.Name, Fingerprint: c.Detail, Kind: "health",
				Title:  "Health broken — " + SanitizeText(c.Name),
				Detail: SanitizeText(c.Detail),
			})
		}
	}
	sealed, lastID := 0, int64(0)
	secs := time.Now().Add(-24 * time.Hour).Unix()
	for _, a := range m.snap.VaultAudit {
		if a.Event == "door_sealed" && a.TimeUnix >= secs {
			sealed++
			lastID = max(lastID, a.ID)
		}
	}
	if sealed > 0 {
		out = append(out, homeAlert{
			Key: "secret", Fingerprint: fmt.Sprintf("%d:%d", sealed, lastID), Kind: "secret",
			Title:  fmt.Sprintf("Secret caught — %s sealed into Locked Vault today", plural(sealed, "secret")),
			Detail: "An agent tried to save a key or password; it never reached plain notes.",
		})
	}
	if wa, ok := m.walletLowAlert(); ok {
		out = append(out, wa)
	}
	return out
}

func (m Model) visibleAlerts() []homeAlert {
	var out []homeAlert
	for _, a := range m.computeAlerts() {
		if a.Kind != "approval" && m.dismissed[a.Key] == a.Fingerprint {
			continue
		}
		out = append(out, a)
	}
	return out
}

// ---- todos ----

func (m Model) homeTodos() []TodoItem {
	recency := make(map[string]int64, len(m.snap.Spaces))
	for _, sp := range m.snap.Spaces {
		recency[sp.Name] = sp.UpdatedAt
	}
	items := append([]TodoItem(nil), m.todos...)
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Space != items[j].Space {
			if recency[items[i].Space] != recency[items[j].Space] {
				return recency[items[i].Space] > recency[items[j].Space]
			}
			return items[i].Space < items[j].Space
		}
		return false
	})
	return items
}

func (m Model) homeRows() []homeRow {
	var rows []homeRow
	alerts := m.visibleAlerts()
	for i := range alerts {
		rows = append(rows, homeRow{Alert: &alerts[i]})
	}
	todos := m.homeTodos()
	for i := 0; i < min(len(todos), homeTodoLimit); i++ {
		rows = append(rows, homeRow{Todo: &todos[i]})
	}
	return rows
}

func (m Model) selectedHomeRow() (homeRow, bool) {
	rows := m.homeRows()
	if len(rows) == 0 {
		return homeRow{}, false
	}
	return rows[clampInt(m.cursors[TabHome], 0, len(rows)-1)], true
}

func (m *Model) maybeFetchTodos() tea.Cmd {
	if m.ds == nil || m.activeTab != TabHome || m.todosLoading || !m.snap.BrainEngine.Online {
		return nil
	}
	if m.todosLoaded && time.Since(m.todosFetchedAt) < todosRefreshInterval {
		return nil
	}
	m.todosLoading = true
	ds, ctx := m.ds, m.ctx
	return func() tea.Msg {
		tCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		items, err := ds.ListTodos(tCtx)
		return todosMsg{items: items, err: err}
	}
}

func (m Model) handleTodos(msg todosMsg) (tea.Model, tea.Cmd) {
	m.todosLoading = false
	m.todosFetchedAt = time.Now()
	if msg.err != nil {
		m.todosErr = FriendlyEngineError(msg.err, "Brain")
		return m, nil
	}
	m.todosErr = ""
	m.todos = msg.items
	m.todosLoaded = true
	return m, nil
}

// todoTargetSpace is where `+` adds a todo: the row's Space on Home, the selected Space in Brain, else personal.
func (m Model) todoTargetSpace() string {
	switch m.activeTab {
	case TabBrain:
		return firstNonEmpty(m.selectedSpaceName(), "personal")
	case TabHome:
		if row, ok := m.selectedHomeRow(); ok && row.Todo != nil {
			return row.Todo.Space
		}
	}
	return "personal"
}

func parseTodoInput(raw, fallbackSpace string) (space, text string) {
	t := strings.TrimSpace(raw)
	if strings.HasPrefix(t, "@") {
		if sp, rest, ok := strings.Cut(t[1:], " "); ok && strings.TrimSpace(sp) != "" {
			return strings.TrimSpace(sp), strings.TrimSpace(rest)
		}
	}
	return fallbackSpace, t
}

func (m Model) triggerAddTodo(raw string) (tea.Model, tea.Cmd) {
	if m.ds == nil {
		return m, nil
	}
	space, text := parseTodoInput(raw, m.todoTargetSpace())
	if text == "" {
		m.setToast("Type a todo after the Space, e.g. @personal renew domain", true)
		return m, nil
	}
	m.setToast("Adding todo to "+space+"…", false)
	m.todosLoaded = false
	return m, m.runActionCmd("Todo", func(ctx context.Context) (string, error) {
		return m.ds.AddTodo(ctx, space, text)
	}, true)
}

// ---- keys ----

func (m Model) handleHomeKey(keyStr string) (tea.Model, tea.Cmd, bool) {
	switch keyStr {
	case "up", "k", "down", "j":
		delta := 1
		if keyStr == "up" || keyStr == "k" {
			delta = -1
		}
		if n := len(m.homeRows()); n > 0 {
			m.cursors[TabHome] = clampInt(m.cursors[TabHome]+delta, 0, n-1)
		}
		return m, nil, true
	case "+":
		m.openInput(inputTodo)
		return m, nil, true
	case "x":
		row, ok := m.selectedHomeRow()
		if !ok {
			return m, nil, true
		}
		if row.Todo != nil {
			it := *row.Todo
			m.todosLoaded = false
			m.setToast("Marking done…", false)
			return m, m.runActionCmd("Todo", func(ctx context.Context) (string, error) {
				return m.ds.CompleteTodo(ctx, it.Space, it.ID)
			}, true), true
		}
		if row.Alert.Kind == "approval" {
			next, cmd := m.triggerEscalationDecision(false)
			return next, cmd, true
		}
		m.dismissAlert(*row.Alert)
		return m, nil, true
	case "enter":
		row, ok := m.selectedHomeRow()
		if !ok {
			return m, nil, true
		}
		next, cmd := m.openHomeRow(row)
		return next, cmd, true
	}
	return m, nil, false
}

func (m Model) openHomeRow(row homeRow) (tea.Model, tea.Cmd) {
	if row.Todo != nil {
		for i, sp := range m.snap.Spaces {
			if sp.Name == row.Todo.Space {
				m.cursors[TabBrain] = i
			}
		}
		m.switchTab(TabBrain)
		m.brainHistory = false
		m.treeCursor = 0
		m.pendingFocusPath = "todos.md"
		if row.Todo.Origin == "handoff" {
			m.pendingFocusPath = "handoff/CURRENT.md"
			m.openDirs[fileKey(row.Todo.Space, "handoff")] = true
		}
		return m, m.maybeFetchBrain()
	}
	switch row.Alert.Kind {
	case "approval":
		m.switchTab(TabRules)
		m.rulesSec = 2
	case "blocked":
		m.switchTab(TabReceipts)
		m.receiptsSec = 0
	case "health":
		m.switchTab(TabAgents)
		m.agentsSec = 1
	case "wallet":
		if m.walletTabVisible() {
			m.switchTab(TabWallet)
		} else {
			m.switchTab(TabAgents)
			m.agentsSec = 1
		}
	default:
		m.switchTab(TabReceipts)
		m.receiptsSec = 1
	}
	m.cursors[m.activeTab] = 0
	return m, nil
}

// ---- persisted dismissals ----

func (m Model) dismissedPath() string {
	if strings.TrimSpace(m.cfg.DataDir) == "" {
		return ""
	}
	return filepath.Join(m.cfg.DataDir, dismissedFileName)
}

func loadDismissed(path string) map[string]string {
	out := make(map[string]string)
	if path == "" {
		return out
	}
	if raw, err := os.ReadFile(path); err == nil { //nolint:gosec // local cockpit state file
		_ = json.Unmarshal(raw, &out)
	}
	return out
}

func (m *Model) dismissAlert(a homeAlert) {
	if m.dismissed == nil {
		m.dismissed = make(map[string]string)
	}
	m.dismissed[a.Key] = a.Fingerprint
	if p := m.dismissedPath(); p != "" {
		if raw, err := json.Marshal(m.dismissed); err == nil {
			_ = os.WriteFile(p, raw, 0o600)
		}
	}
	m.setToast("Dismissed until it changes again", false)
	if n := len(m.homeRows()); n > 0 {
		m.cursors[TabHome] = clampInt(m.cursors[TabHome], 0, n-1)
	}
}
