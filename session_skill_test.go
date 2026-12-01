package main

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

func TestSessionSkillRoots(t *testing.T) {
	home := t.TempDir()
	claude := filepath.Join(home, "custom-claude")
	xdg := filepath.Join(home, "custom-config")
	hermes := filepath.Join(home, "custom-hermes")
	t.Setenv("CLAUDE_CONFIG_DIR", claude)
	t.Setenv("XDG_CONFIG_HOME", xdg)
	t.Setenv("OPENCODE_CONFIG_DIR", "")
	t.Setenv("GROK_HOME", "")
	t.Setenv("HERMES_HOME", hermes)
	want := []string{
		filepath.Join(home, ".agents", "skills"),
		filepath.Join(claude, "skills"),
		filepath.Join(xdg, "opencode", "skills"),
		filepath.Join(home, ".omp", "agent", "skills"),
		filepath.Join(home, ".grok", "skills"),
		filepath.Join(hermes, "skills"),
	}
	if roots := sessionSkillRoots(home); !slices.Equal(roots, want) {
		t.Fatalf("skill roots = %q, want %q", roots, want)
	}
	legacy := filepath.Join(home, ".hermes", "skills")
	if err := os.MkdirAll(legacy, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HERMES_HOME", "")
	if runtime.GOOS == "windows" {
		local := filepath.Join(home, "local")
		t.Setenv("LOCALAPPDATA", local)
		want[len(want)-1] = filepath.Join(local, "hermes", "skills")
		want = append(want, legacy)
	} else {
		want[len(want)-1] = legacy
	}
	if roots := sessionSkillRoots(home); !slices.Equal(roots, want) {
		t.Fatalf("default skill roots = %q, want %q", roots, want)
	}
}
