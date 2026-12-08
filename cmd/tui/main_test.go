package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Thaelin/tui-devstarter/internal/config"
	"github.com/Thaelin/tui-devstarter/internal/store"
)

func TestStateFailurePreservesCache(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "projects.json")
	old := store.State{LastIndexed: time.Now().Add(-48 * time.Hour), Projects: []store.Project{{Name: "cached", Path: filepath.Join(dir, "cached")}}}
	if err := store.Save(path, old); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)
	c := config.Config{ScanRoots: []string{filepath.Join(dir, "missing")}, CacheTTLHours: 24}
	var warnings bytes.Buffer
	got, err := ensureState(c, path, false, true, &warnings)
	if err != nil || len(got.Projects) != 1 || !strings.Contains(warnings.String(), "using cached projects") {
		t.Fatalf("got=%+v err=%v warnings=%s", got, err, warnings.String())
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(before, after) {
		t.Fatal("failed scan overwrote cache")
	}
}

func TestFirstRunMissingDefaultAndPin(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("APPDATA", dir)
	t.Setenv("USERPROFILE", dir)
	project := filepath.Join(dir, "work", "my-project")
	if err := os.MkdirAll(project, 0700); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if err := run([]string{"add", project}, &out, &errOut); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(errOut.String(), "warning:") {
		t.Fatalf("expected warning: %s", errOut.String())
	}
	c, _, _, err := config.Load(filepath.Join(dir, "tui", "config.toml"))
	if err != nil || len(c.Pinned) != 1 || config.Key(c.Pinned[0]) != config.Key(project) {
		t.Fatalf("config %+v %v", c, err)
	}
	s, exists, err := store.Load(filepath.Join(dir, "tui", "projects.json"))
	if err != nil || !exists || len(s.Projects) != 1 || s.LastIndexed.IsZero() {
		t.Fatalf("state %+v %v %v", s, exists, err)
	}
	out.Reset()
	errOut.Reset()
	if err := run([]string{"actions"}, &out, &errOut); err != nil || !strings.Contains(out.String(), "copilot") || !strings.Contains(out.String(), "shell") {
		t.Fatalf("actions: %s %v", out.String(), err)
	}
}

func TestRefreshFailureLeavesCacheUntouched(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("APPDATA", dir)
	configDir := filepath.Join(dir, "tui")
	if err := os.MkdirAll(configDir, 0700); err != nil {
		t.Fatal(err)
	}

	content := "scan_roots = ['" + filepath.Join(dir, "missing") + "']\n"
	if err := os.WriteFile(filepath.Join(configDir, "config.toml"), []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	cache := filepath.Join(configDir, "projects.json")
	if err := store.Save(cache, store.State{Projects: []store.Project{{Name: "keep"}}}); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(cache)
	var out, errOut bytes.Buffer
	if err := run([]string{"refresh"}, &out, &errOut); err == nil {
		t.Fatal("refresh should fail")
	}
	after, _ := os.ReadFile(cache)
	if !bytes.Equal(before, after) {
		t.Fatal("refresh damaged cache")
	}
}

func TestQuickLaunchRecordsUsage(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("APPDATA", dir)
	configDir := filepath.Join(dir, "tui")
	project := filepath.Join(dir, "workspace", "my-api")
	if err := os.MkdirAll(configDir, 0700); err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(project, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "go.mod"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	content := "scan_roots = ['" + filepath.Dir(project) + "']\n" +
		"default_host = 'current'\ndefault_action = 'test'\n" +
		"[[actions]]\nid='test'\nname='Test'\ncommand='echo %TUI_TEST_VALUE% > \"output file.txt\"'\n" +
		"[actions.env]\nTUI_TEST_VALUE='launched'\n"
	if err := os.WriteFile(filepath.Join(configDir, "config.toml"), []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if err := run([]string{"-q", "-p", "mapi", "-a", "test"}, &out, &errOut); err != nil {
		t.Fatalf("run: %v, stderr=%s", err, errOut.String())
	}
	got, err := os.ReadFile(filepath.Join(project, "output file.txt"))
	if err != nil || strings.TrimSpace(string(got)) != "launched" {
		t.Fatalf("output %q, err=%v", got, err)
	}
	state, _, err := store.Load(filepath.Join(configDir, "projects.json"))
	if err != nil || len(state.Projects) != 1 || state.Projects[0].LaunchCount != 1 || state.Projects[0].LastUsed.IsZero() {
		t.Fatalf("usage state %+v %v", state, err)
	}
}
