package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestActionsAndOverrides(t *testing.T) {
	dir := t.TempDir()
	data := `
default_action = "missing"
default_host = "powershell"
shell_label = "Terminal"
scan_roots = []
[[actions]]
id = "test"
name = "Test"
command = "echo test"
[[actions]]
id = "shell"
[[actions]]
id = "other"
name = "Other"
command = "other"
[overrides."demo"]
host = "cmd"
action = "shell"
[overrides.` + `"` + strings.ReplaceAll(dir, `\`, `\\`) + `"` + `]
host = "pwsh"
`
	c, warnings, err := Parse([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 1 || c.DefaultHost != "wt-pwsh" {
		t.Fatalf("unexpected warnings or host: %v %s", warnings, c.DefaultHost)
	}
	if len(c.Actions) != 3 || c.Actions[1].ID != "shell" || c.Actions[1].Name != "Terminal" {
		t.Fatalf("action ordering: %+v", c.Actions)
	}
	if got := c.Override("demo", dir).Host; got != "wt-pwsh" {
		t.Fatalf("path override not preferred: %q", got)
	}
	if got := c.Override("DEMO", filepath.Join(dir, "else")).Host; got != "wt-cmd" {
		t.Fatalf("folder override not normalized: %q", got)
	}
}

func TestInvalidActions(t *testing.T) {
	for _, s := range []string{
		"[[actions]]\nid='x'\nname='x'\ncommand='x'\n[[actions]]\nid='x'\nname='x'\ncommand='x'\n",
		"[[actions]]\nid='x'\nname='x'\n",
		"[[actions]]\nid='shell'\ncommand='not-shell'\n",
	} {
		if _, _, err := Parse([]byte(s)); err == nil {
			t.Fatalf("expected invalid action: %s", s)
		}
	}
}

func TestAddPinPreservesTOML(t *testing.T) {
	for _, source := range []string{
		"# header\npinned_projects = [] # comment\n[[actions]]\nid='shell'\n",
		"# header\npinned_projects = [\n # comment\n 'C:\\existing',\n]\n[[actions]]\nid='shell'\n",
		"# header\n[[actions]]\nid='shell'\n",
		"# header\n'pinned_projects' = ['C:\\existing']\n[overrides.demo]\nhost='cmd'\n",
	} {
		t.Run(source, func(t *testing.T) {
			dir := t.TempDir()
			configPath := filepath.Join(dir, "config.toml")
			project := filepath.Join(dir, "project space")
			if err := os.Mkdir(project, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(configPath, []byte(source), 0600); err != nil {
				t.Fatal(err)
			}
			added, err := AddPin(configPath, project)
			if err != nil || !added {
				t.Fatalf("AddPin: %v %v", added, err)
			}
			updated, err := os.ReadFile(configPath)
			if err != nil {
				t.Fatal(err)
			}
			c, _, err := Parse(updated)
			if err != nil {
				t.Fatal(err)
			}
			if len(c.Pinned) == 0 || Key(c.Pinned[0]) != Key(project) || !strings.Contains(string(updated), "# header") {
				t.Fatalf("pin or comments missing: %s", updated)
			}
			if strings.Contains(source, "# comment") && !strings.Contains(string(updated), "# comment") {
				t.Fatalf("comment lost: %s", updated)
			}
			added, err = AddPin(configPath, strings.ToUpper(project))
			if err != nil || added {
				t.Fatalf("duplicate pin: %v %v", added, err)
			}
			again, _ := os.ReadFile(configPath)
			if string(again) != string(updated) {
				t.Fatal("duplicate modified file")
			}
		})
	}
}

func TestHomeExpansion(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	got, err := Path(`~\projects`)
	if err != nil || Key(got) != Key(filepath.Join(home, "projects")) {
		t.Fatalf("got %q, err %v", got, err)
	}
}
