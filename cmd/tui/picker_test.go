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

type fakePicker struct {
	projects []store.Project
	actions  int
	hosts    int
	remove   bool
}

func (p *fakePicker) Project(projects []store.Project) (store.Project, error) {
	p.projects = projects
	return projects[0], nil
}
func (p *fakePicker) Action(_ []config.Action, _ string) (string, error) {
	p.actions++
	return "test", nil
}
func (p *fakePicker) Host(_ string) (string, error) {
	p.hosts++
	return "current", nil
}
func (p *fakePicker) Remove(_ string) (bool, error) { return p.remove, nil }

func TestQuickUnknownActionPromptsAndMultipleMatches(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("APPDATA", dir)
	configDir := filepath.Join(dir, "tui")
	root := filepath.Join(dir, "workspace")
	for _, name := range []string{"api-one", "api-two", "unrelated"} {
		project := filepath.Join(root, name)
		if err := os.MkdirAll(project, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(project, "go.mod"), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(configDir, 0700); err != nil {
		t.Fatal(err)
	}
	content := "scan_roots = ['" + root + "']\ndefault_host='current'\n" +
		"[[actions]]\nid='test'\nname='Test'\ncommand='echo ok > output.txt'\n"
	if err := os.WriteFile(filepath.Join(configDir, "config.toml"), []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	p := &fakePicker{}
	var out, errOut bytes.Buffer
	if err := runWithPicker([]string{"-q", "-p", "api", "-a", "removed"}, &out, &errOut, p); err != nil {
		t.Fatal(err)
	}
	if len(p.projects) != 2 || p.actions != 1 || p.hosts != 0 || !strings.Contains(errOut.String(), "unknown action") {
		t.Fatalf("projects=%+v actions=%d hosts=%d warnings=%s", p.projects, p.actions, p.hosts, errOut.String())
	}
}

func TestMissingProjectRemoval(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("APPDATA", dir)
	configDir := filepath.Join(dir, "tui")
	if err := os.MkdirAll(configDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(configDir, "config.toml"), []byte("scan_roots = []\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cache := filepath.Join(configDir, "projects.json")
	state := store.State{LastIndexed: time.Now(), Projects: []store.Project{{Name: "gone", Path: filepath.Join(dir, "gone")}}}
	if err := store.Save(cache, state); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	err := runWithPicker([]string{"-p", "gone"}, &out, &errOut, &fakePicker{remove: true})
	if err == nil || !strings.Contains(err.Error(), "no longer exists") {
		t.Fatalf("err=%v", err)
	}
	state, _, err = store.Load(cache)
	if err != nil || len(state.Projects) != 0 {
		t.Fatalf("cache %+v, err=%v", state, err)
	}
}
