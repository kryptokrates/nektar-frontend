package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kryptokrates/nektar-tui/internal/tui"
)

func TestInteractiveRefusesNonTTYWithoutHanging(t *testing.T) {
	t.Setenv("NEKTAR_NO_TTY", "1")
	t.Setenv("NEKTAR_FORCE_TTY", "")
	err := run([]string{"--no-anim"})
	if err == nil {
		t.Fatal("expected run to return actionable error when stdout is not a TTY")
	}
	if !strings.Contains(err.Error(), "TTY") {
		t.Fatalf("expected TTY hint, got: %v", err)
	}
}

func TestLineFlagEmitsCompactSingleLine(t *testing.T) {
	t.Setenv("NEKTAR_NO_TTY", "1")
	t.Setenv("NEKTAR_MEMORY_URL", "http://127.0.0.1:1")
	if err := run([]string{"--line", "--data-dir", t.TempDir(), "--network", "main"}); err != nil {
		t.Fatalf("--line failed: %v", err)
	}
}

func TestApplyLocalRuleModeTransitions(t *testing.T) {
	tmp := t.TempDir()
	fakeHome := filepath.Join(tmp, "home")
	dataDir := filepath.Join(tmp, "data")
	if err := os.MkdirAll(fakeHome, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", fakeHome)
	t.Setenv("USERPROFILE", fakeHome)

	if _, err := applyLocalRuleMode(dataDir, tui.ModeStrict, ""); err != nil {
		t.Fatalf("ModeStrict failed: %v", err)
	}
	if d := loadLocalDiscipline(fakeHome); !d.RequireVerify || !d.TDD {
		t.Fatalf("expected Strict to enable RequireVerify & TDD, got %+v", d)
	}

	if _, err := applyLocalRuleMode(dataDir, tui.ModeFreeze, "internal/tui"); err != nil {
		t.Fatalf("ModeFreeze failed: %v", err)
	}
	if d := loadLocalDiscipline(fakeHome); len(d.FreezePaths) != 1 || d.FreezePaths[0] != "internal/tui" {
		t.Fatalf("expected FreezePaths=[internal/tui], got %+v", d.FreezePaths)
	}

	if _, err := applyLocalRuleMode(dataDir, tui.ModeOffline, ""); err != nil {
		t.Fatalf("ModeOffline failed: %v", err)
	}
	if !isLocalOfflineMode(dataDir) {
		t.Fatal("expected OFFLINE sentinel to be created in dataDir")
	}

	if _, err := applyLocalRuleMode(dataDir, tui.ModeGuardrail, ""); err != nil {
		t.Fatalf("ModeGuardrail failed: %v", err)
	}
	if isLocalOfflineMode(dataDir) {
		t.Fatal("expected OFFLINE sentinel removed when returning to Guardrail")
	}
	if d := loadLocalDiscipline(fakeHome); d.RequireVerify || d.TDD || len(d.FreezePaths) != 0 {
		t.Fatalf("expected Guardrail to clear strict/freeze gates, got %+v", d)
	}
}
