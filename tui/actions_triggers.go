package tui

import (
	"context"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
)

func (m Model) triggerTestRule(input string) (tea.Model, tea.Cmd) {
	if m.ds == nil {
		return m, nil
	}
	spaceArg := m.currentSpace()
	m.activeTab = TabRules
	m.ruleTestLoading = true
	m.setToast("Testing against "+firstNonEmpty(spaceArg, "All Agents")+"…", false)
	return m, m.testRuleCmd(spaceArg, input)
}

func (m Model) triggerRemember(raw string) (tea.Model, tea.Cmd) {
	if m.ds == nil {
		return m, nil
	}
	space, text := parseScopedText(raw, m.currentSpace())
	if strings.TrimSpace(text) == "" {
		m.setToast("Press n or run :remember <note text>", true)
		return m, nil
	}
	m.setToast("Saving note to "+space+"…", false)
	return m, m.runActionCmd("Remember", func(ctx context.Context) (string, error) {
		return m.ds.Remember(ctx, space, text)
	}, true)
}

func parseScopedText(raw, fallbackSpace string) (space, text string) {
	t := strings.TrimSpace(raw)
	if strings.HasPrefix(t, "@") {
		if sp, rest, ok := strings.Cut(t[1:], " "); ok && strings.TrimSpace(sp) != "" {
			return strings.TrimSpace(sp), strings.TrimSpace(rest)
		}
	}
	return firstNonEmpty(fallbackSpace, "personal"), t
}

func (m Model) promptForgetSelected() (tea.Model, tea.Cmd) {
	if tgt, ok := m.selectedForgettableNote(); ok {
		m.confirmForget = &tgt
		return m, nil
	}
	if len(m.snap.UndoQueue) > 0 {
		return m.triggerUndo()
	}
	m.setToast("Select a saved note in Memory (or use u within 5m) to forget", false)
	return m, nil
}

func (m Model) triggerUndo() (tea.Model, tea.Cmd) {
	if m.ds == nil {
		return m, nil
	}
	if len(m.snap.UndoQueue) == 0 {
		m.setToast("Nothing inside the 5-minute undo window — use Backspace in Memory to forget older notes", false)
		return m, nil
	}
	captureID := m.snap.UndoQueue[0].ID
	m.setToast("Undoing latest auto-save…", false)
	return m, m.runActionCmd("Undo", func(ctx context.Context) (string, error) {
		return m.ds.Undo(ctx, captureID)
	}, true)
}

func (m Model) triggerSyncNow() (tea.Model, tea.Cmd) {
	if m.ds == nil {
		return m, nil
	}
	m.setToast("Syncing paired devices…", false)
	return m, m.runActionCmd("Sync", m.ds.SyncNow, true)
}

func (m Model) triggerDoctor() (tea.Model, tea.Cmd) {
	m.overlay = overlayDoctor
	if m.ds == nil {
		return m, nil
	}
	return m, m.runActionCmd("Doctor", func(ctx context.Context) (string, error) {
		doc, err := m.ds.RunDoctor(ctx)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("Doctor: %s (%d checks)", strings.ToUpper(doc.Verdict), len(doc.Checks)), nil
	}, true)
}

func (m Model) triggerOpenProofPreview() (tea.Model, tea.Cmd) {
	m.overlay = overlayProofPreview
	m.proofPreview = nil
	m.proofPreviewErr = ""
	if m.ds == nil {
		m.proofPreviewErr = "Memory preview unavailable"
		return m, nil
	}
	m.proofPreviewLoading = true
	return m, m.previewShareCmd(m.currentSpace())
}

func (m Model) triggerExportProofHTML() (tea.Model, tea.Cmd) {
	if m.ds == nil {
		return m, nil
	}
	m.setToast("Exporting & opening offline .proof.html Proof Card…", false)
	return m, m.runActionCmd("Proof", m.ds.OpenProofCard, false)
}

func (m Model) triggerCopyPRProof() (tea.Model, tea.Cmd) {
	if m.ds == nil {
		return m, nil
	}
	sp := m.currentSpace()
	m.setToast("Copying secret-safe PR Proof Markdown…", false)
	return m, m.runActionCmd("PR Proof", func(ctx context.Context) (string, error) {
		return m.ds.CopyPRProof(ctx, sp)
	}, false)
}

func (m Model) triggerCopyHandoff() (tea.Model, tea.Cmd) {
	if m.ds == nil {
		return m, nil
	}
	sp := m.currentSpace()
	m.setToast("Building secret-safe handoff packet for "+sp+"…", false)
	return m, m.runActionCmd("Handoff", func(ctx context.Context) (string, error) {
		return m.ds.CopyHandoff(ctx, sp)
	}, false)
}

func (m Model) triggerExportMarkdown(outDir string) (tea.Model, tea.Cmd) {
	if m.ds == nil {
		return m, nil
	}
	sp := m.currentSpace()
	m.setToast("Exporting "+sp+" to plain Markdown…", false)
	return m, m.runActionCmd("Export", func(ctx context.Context) (string, error) {
		return m.ds.ExportMarkdown(ctx, sp, outDir)
	}, false)
}

func (m Model) triggerApplyPack(packID string) (tea.Model, tea.Cmd) {
	if m.ds == nil {
		return m, nil
	}
	id := firstNonEmpty(packID, "soul_baseline")
	if m.packBusyID == id {
		return m, nil
	}
	m.packBusyID = id
	m.packRuleCountPrior = len(m.snap.Rules)
	if m.packStatus == nil {
		m.packStatus = make(map[string]string)
	}
	m.packStatus[id] = "Arming & syncing IDE pre-tool hooks…"
	m.setToast("Arming "+id+" & syncing IDE hooks…", false)
	return m, m.runActionCmd("Protect:"+id, func(ctx context.Context) (string, error) {
		return m.ds.ApplyPack(ctx, id)
	}, true)
}

func (m Model) triggerFreezeCommand(arg string) (tea.Model, tea.Cmd) {
	if m.ds == nil {
		return m, nil
	}
	if strings.EqualFold(arg, "off") || strings.EqualFold(arg, "clear") {
		m.snap.ActiveMode = ModeGuardrail
		return m, m.runActionCmd("Mode", func(ctx context.Context) (string, error) {
			return m.ds.SetMode(ctx, ModeGuardrail, "")
		}, true)
	}
	m.snap.ActiveMode = ModeFreeze
	return m, m.runActionCmd("Mode", func(ctx context.Context) (string, error) {
		return m.ds.SetMode(ctx, ModeFreeze, arg)
	}, true)
}

func (m Model) triggerOfflineMode(offline bool) (tea.Model, tea.Cmd) {
	m.snap.RulesEngine.OfflineMode = offline
	if m.ds == nil {
		return m, nil
	}
	arg := "on"
	if !offline {
		arg = "off"
	}
	return m, m.runActionCmd("Offline", func(ctx context.Context) (string, error) {
		return m.ds.SetMode(ctx, ModeOffline, arg)
	}, true)
}

func (m Model) triggerCycleRuleMode() (tea.Model, tea.Cmd) {
	next := NextRuleMode(m.activeMode())
	m.snap.ActiveMode = next
	if m.ds == nil {
		m.setToast("Mode: "+string(next), false)
		return m, nil
	}
	return m, m.runActionCmd("Mode", func(ctx context.Context) (string, error) {
		return m.ds.SetMode(ctx, next, "")
	}, true)
}

func (m Model) triggerVerifyToken(explicit string) (tea.Model, tea.Cmd) {
	tok := strings.TrimSpace(explicit)
	if tok == "" {
		for _, r := range m.snap.Receipts {
			if strings.TrimSpace(r.Token) != "" {
				tok = strings.TrimSpace(r.Token)
				break
			}
		}
	}
	if tok == "" {
		m.setToast("Press / and paste a nektarr1.* receipt token to verify offline", false)
		return m, nil
	}
	m.overlay = overlayVerify
	m.verifyToken = tok
	m.verifyResult = ""
	m.verifyErr = ""
	m.verifyLoading = true
	return m, m.verifyTokenCmd(tok)
}

func (m Model) triggerBackupNow() (tea.Model, tea.Cmd) {
	if m.ds == nil {
		return m, nil
	}
	m.setToast("Running encrypted backup…", false)
	return m, m.runActionCmd("Backup", m.ds.BackupNow, true)
}

func (m Model) triggerToggleKillSwitch() (tea.Model, tea.Cmd) {
	if m.ds == nil {
		return m, nil
	}
	next := !m.snap.RulesEngine.KillSwitch
	return m, m.runActionCmd("Kill Switch", func(ctx context.Context) (string, error) {
		return m.ds.SetKillSwitch(ctx, next)
	}, true)
}

func (m Model) triggerStartEngines() (tea.Model, tea.Cmd) {
	if m.ds == nil {
		return m, nil
	}
	m.setToast("Starting local Memory & Rules engines…", false)
	return m, m.runActionCmd("Up", m.ds.StartEngines, true)
}

func (m Model) triggerConnectAgent(agentID string) (tea.Model, tea.Cmd) {
	if m.ds == nil {
		return m, nil
	}
	label := firstNonEmpty(agentID, "AI agents")
	m.setToast("Re-syncing "+label+" hooks…", false)
	return m, m.runActionCmd("Setup", func(ctx context.Context) (string, error) {
		if _, err := m.ds.ConnectAgent(ctx, agentID); err != nil {
			return "", err
		}
		return "Config re-synced for " + label + " — green dot updates after restart + 1 tool call (x hides)", nil
	}, true)
}

func (m Model) triggerEscalationDecision(approve bool) (tea.Model, tea.Cmd) {
	if m.ds == nil || len(m.snap.Escalations) == 0 {
		return m, nil
	}
	esc := m.snap.Escalations[0]
	label := "Deny"
	if approve {
		label = "Allow"
	}
	return m, m.runActionCmd(label, func(ctx context.Context) (string, error) {
		return m.ds.DecideEscalation(ctx, esc.ID, approve)
	}, true)
}

func (m Model) triggerCopySelected() (tea.Model, tea.Cmd) {
	label, payload := m.selectedCopyPayload()
	if payload == "" {
		m.setToast("Nothing selected to copy", false)
		return m, nil
	}
	return m, m.runActionCmd("Copy", func(ctx context.Context) (string, error) {
		if err := CopyToClipboard(ctx, payload); err != nil {
			return "", err
		}
		return fmt.Sprintf("Copied %s (%d chars)", label, len(payload)), nil
	}, false)
}
