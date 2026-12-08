package launcher

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Thaelin/tui-devstarter/internal/config"
	"github.com/Thaelin/tui-devstarter/internal/store"
)

func TestBuild(t *testing.T) {
	p := store.Project{Name: "project", Path: `C:\work\some project`}
	action := config.Action{ID: "test", Command: "echo hello & echo world"}
	tests := []struct {
		host       string
		action     config.Action
		executable string
		args       []string
		attached   bool
		handoff    bool
	}{
		{"wt-pwsh", action, "wt.exe", []string{"-w", "new", "new-tab", "--title", "a title", "--suppressApplicationTitle", "-d", p.Path}, false, true},
		{"cmd", action, "wt.exe", []string{"-w", "new", "new-tab", "--title", "a title", "--suppressApplicationTitle", "-d", p.Path}, false, true},
		{"current", action, "cmd.exe", []string{"/C", action.Command}, true, false},
		{"current", config.Action{ID: "shell"}, "cmd.exe", nil, true, false},
		{"pwsh", config.Action{ID: "shell"}, "wt.exe", []string{"-w", "new", "new-tab", "--title", "a title", "--suppressApplicationTitle", "-d", p.Path, "pwsh.exe"}, false, false},
	}
	for _, tt := range tests {
		c, err := Build(p, tt.action, tt.host, "a title", []string{"PATH=old", "HOME=home"})
		actual := c.Args
		if tt.handoff && len(actual) == 11 {
			actual = actual[:8]
			if c.Args[9] != "--internal-handoff" {
				t.Fatalf("handoff args: %v", c.Args)
			}
		}
		if err != nil || c.Executable != tt.executable || c.Attached != tt.attached || !reflect.DeepEqual(actual, tt.args) {
			t.Fatalf("%s: %+v %v", tt.host, c, err)
		}
		if c.Dir != p.Path {
			t.Fatalf("wrong working directory: %s", c.Dir)
		}
	}
	if _, err := Build(p, action, "invalid", "", nil); err == nil {
		t.Fatal("invalid host accepted")
	}
}

func TestWindowsTerminalEnvironmentHandoff(t *testing.T) {
	dir := t.TempDir()
	output := filepath.Join(dir, "output.txt")
	a := config.Action{
		ID: "test", Command: `echo %TUI_TEST_VALUE% > "` + output + `" & exit`,
		Env: map[string]string{"Path": "custom", "TUI_TEST_VALUE": "success"},
	}
	c, err := Build(store.Project{Name: "test", Path: dir}, a, "wt-cmd", "", []string{"PATH=old", "HOME=home"})
	if err != nil {
		t.Fatal(err)
	}
	env := strings.Join(c.Env, "|")
	if strings.Contains(env, "PATH=old") || !strings.Contains(env, "Path=custom") || !strings.Contains(env, "TUI_TEST_VALUE=success") {
		t.Fatalf("environment: %v", c.Env)
	}
	if len(c.Args) != 11 || c.Args[9] != "--internal-handoff" {
		t.Fatalf("handoff args: %v", c.Args)
	}
	data, err := base64.RawURLEncoding.DecodeString(c.Args[10])
	if err != nil {
		t.Fatal(err)
	}
	var h handoff
	if err := json.Unmarshal(data, &h); err != nil || h.Command != a.Command || h.Env["TUI_TEST_VALUE"] != "success" {
		t.Fatalf("handoff: %+v %v", h, err)
	}
	// PATH must remain available to resolve cmd.exe in this direct handoff test.
	delete(h.Env, "Path")
	data, err = json.Marshal(h)
	if err != nil {
		t.Fatal(err)
	}
	if err := RunHandoff(base64.RawURLEncoding.EncodeToString(data)); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(output)
	if err != nil || strings.TrimSpace(string(got)) != "success" {
		t.Fatalf("output %q, err=%v", got, err)
	}
}

func TestRunCurrentUsesWorkingDirectoryAndEnvironment(t *testing.T) {
	dir := t.TempDir()
	p := store.Project{Name: "test", Path: dir}
	c, err := Build(p, config.Action{ID: "test", Command: "echo %TUI_TEST_VALUE% > output.txt", Env: map[string]string{"TUI_TEST_VALUE": "success"}}, "current", "", os.Environ())
	if err != nil {
		t.Fatal(err)
	}
	started := false
	err = Run(c, func() error { started = true; return nil })
	if err != nil || !started {
		t.Fatalf("Run: %v, started=%v", err, started)
	}
	data, err := os.ReadFile(filepath.Join(dir, "output.txt"))
	if err != nil || strings.TrimSpace(string(data)) != "success" {
		t.Fatalf("output %q, err=%v", data, err)
	}
}

func TestMissingExecutableDoesNotRecordLaunch(t *testing.T) {
	c := Command{Executable: "tui-nonexistent.exe", Required: []string{"tui-nonexistent.exe"}}
	started := false
	err := Run(c, func() error { started = true; return nil })
	if err == nil || started || !strings.Contains(err.Error(), "tui-nonexistent.exe") {
		t.Fatalf("err=%v started=%v", err, started)
	}
}
