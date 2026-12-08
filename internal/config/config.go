package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/pelletier/go-toml/v2/unstable"

	"github.com/Thaelin/tui-devstarter/internal/fileutil"
)

const DefaultFile = `# Default action and terminal host.
default_action = "copilot"
default_host = "wt-pwsh"
cache_ttl_hours = 24
max_scan_depth = 2

# Project roots, explicit projects, ignored directories, and project markers.
scan_roots = ['~\projects']
pinned_projects = []
ignore_dirs = [".git", "node_modules", "target", "vendor", "bin", "obj", ".idea", ".vscode"]
project_markers = [".git", "go.mod", "pom.xml", "build.gradle", "build.gradle.kts", "package.json", "Cargo.toml"]

# Custom actions are shown in this order; the built-in shell is appended.
[[actions]]
id = "copilot"
name = "Start GitHub Copilot"
command = "gh copilot"
`

type Action struct {
	ID      string            `toml:"id"`
	Name    string            `toml:"name"`
	Command string            `toml:"command"`
	Env     map[string]string `toml:"env"`
}

type Override struct {
	Host   string `toml:"host"`
	Action string `toml:"action"`
	Title  string `toml:"title"`
}

type Config struct {
	DefaultAction string              `toml:"default_action"`
	DefaultHost   string              `toml:"default_host"`
	CacheTTLHours int                 `toml:"cache_ttl_hours"`
	MaxScanDepth  int                 `toml:"max_scan_depth"`
	ScanRoots     []string            `toml:"scan_roots"`
	Pinned        []string            `toml:"pinned_projects"`
	IgnoreDirs    []string            `toml:"ignore_dirs"`
	Markers       []string            `toml:"project_markers"`
	ShellLabel    string              `toml:"shell_label"`
	Actions       []Action            `toml:"actions"`
	Overrides     map[string]Override `toml:"overrides"`
}

func Dir() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "tui"), nil
}

func Load(path string) (Config, bool, []string, error) {
	data, err := os.ReadFile(path)
	created := false
	if errors.Is(err, os.ErrNotExist) {
		if err = fileutil.Write(path, []byte(DefaultFile), 0600); err != nil {
			return Config{}, false, nil, err
		}
		data, created = []byte(DefaultFile), true
	} else if err != nil {
		return Config{}, false, nil, err
	}
	c, warnings, err := Parse(data)
	return c, created, warnings, err
}

func Parse(data []byte) (Config, []string, error) {
	c := Config{
		DefaultAction: "shell", DefaultHost: "wt-pwsh", CacheTTLHours: 24, MaxScanDepth: 2,
		ScanRoots:  []string{`~\projects`},
		IgnoreDirs: []string{".git", "node_modules", "target", "vendor", "bin", "obj", ".idea", ".vscode"},
		Markers:    []string{".git", "go.mod", "pom.xml", "build.gradle", "build.gradle.kts", "package.json", "Cargo.toml"},
	}
	if _, err := toml.Decode(string(data), &c); err != nil {
		return c, nil, fmt.Errorf("parse config: %w", err)
	}
	if c.CacheTTLHours < 0 || c.MaxScanDepth < 0 {
		return c, nil, errors.New("cache_ttl_hours and max_scan_depth must not be negative")
	}
	c.DefaultHost = Host(c.DefaultHost)
	var err error
	for i, path := range c.ScanRoots {
		if c.ScanRoots[i], err = Path(path); err != nil {
			return c, nil, err
		}
	}
	for i, path := range c.Pinned {
		if c.Pinned[i], err = Path(path); err != nil {
			return c, nil, err
		}
	}
	shell := Action{ID: "shell", Name: "Open Directory"}
	if c.ShellLabel != "" {
		shell.Name = c.ShellLabel
	}
	seen := map[string]bool{}
	actions := make([]Action, 0, len(c.Actions)+1)
	for _, action := range c.Actions {
		if action.ID == "" || seen[action.ID] {
			return c, nil, fmt.Errorf("empty or duplicate action id %q", action.ID)
		}
		seen[action.ID] = true
		if action.ID == "shell" {
			if action.Command != "" || len(action.Env) != 0 {
				return c, nil, errors.New("built-in shell cannot have a command or environment")
			}
			if action.Name != "" {
				shell.Name = action.Name
			}
			actions = append(actions, shell)
		} else {
			if strings.TrimSpace(action.Name) == "" || strings.TrimSpace(action.Command) == "" {
				return c, nil, fmt.Errorf("action %q requires a name and command", action.ID)
			}
			envNames := map[string]bool{}
			for key, value := range action.Env {
				if key == "" || strings.ContainsAny(key, "=\x00") || strings.ContainsRune(value, 0) || envNames[strings.ToLower(key)] {
					return c, nil, fmt.Errorf("action %q has an invalid or duplicate environment name %q", action.ID, key)
				}
				envNames[strings.ToLower(key)] = true
			}
			actions = append(actions, action)
		}
	}
	if !seen["shell"] {
		actions = append(actions, shell)
	}
	c.Actions = actions
	var warnings []string
	if _, ok := c.Action(c.DefaultAction); !ok {
		warnings = append(warnings, fmt.Sprintf("unknown default action %q; selection will be prompted", c.DefaultAction))
	}
	for key, override := range c.Overrides {
		override.Host = Host(override.Host)
		c.Overrides[key] = override
		if override.Action != "" {
			if _, ok := c.Action(override.Action); !ok {
				warnings = append(warnings, fmt.Sprintf("unknown action %q in override %q", override.Action, key))
			}
		}
	}
	return c, warnings, nil
}

func Host(host string) string {
	switch strings.ToLower(host) {
	case "pwsh", "powershell", "wt-pwsh":
		return "wt-pwsh"
	case "cmd", "wt-cmd":
		return "wt-cmd"
	case "current":
		return "current"
	default:
		return host
	}
}

func Path(path string) (string, error) {
	if path == "" {
		return "", errors.New("empty path")
	}
	if path == "~" || strings.HasPrefix(path, `~\`) || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		path = filepath.Join(home, path[1:])
	}
	p, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.Clean(p), nil
}

func Key(path string) string { return strings.ToLower(filepath.Clean(path)) }

func (c Config) Action(id string) (Action, bool) {
	for _, a := range c.Actions {
		if a.ID == id {
			return a, true
		}
	}
	return Action{}, false
}

func (c Config) Override(name, path string) Override {
	for key, value := range c.Overrides {
		if filepath.IsAbs(key) && Key(key) == Key(path) {
			return value
		}
	}
	for key, value := range c.Overrides {
		if !filepath.IsAbs(key) && strings.EqualFold(key, name) {
			return value
		}
	}
	return Override{}
}

func AddPin(configPath, path string) (bool, error) {
	path, err := Path(path)
	if err != nil {
		return false, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return false, err
	}
	if !info.IsDir() {
		return false, fmt.Errorf("%s is not a directory", path)
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		return false, err
	}
	c, _, err := Parse(data)
	if err != nil {
		return false, err
	}
	for _, p := range c.Pinned {
		if Key(p) == Key(path) {
			return false, nil
		}
	}
	var parser unstable.Parser
	parser.Reset(data)
	inRoot := true
	offset := -1
	for parser.NextExpression() {
		node := parser.Expression()
		switch node.Kind {
		case unstable.Table, unstable.ArrayTable:
			inRoot = false
		case unstable.KeyValue:
			if !inRoot {
				continue
			}
			keys := node.Key()
			if !keys.Next() || string(keys.Node().Data) != "pinned_projects" {
				continue
			}
			keyEnd := int(keys.Node().Raw.Offset + keys.Node().Raw.Length)
			if keys.Next() || node.Value().Kind != unstable.Array {
				return false, errors.New("pinned_projects must be an array")
			}
			equal := bytes.IndexByte(data[keyEnd:], '=')
			if equal < 0 {
				return false, errors.New("cannot locate pinned_projects assignment")
			}
			start := keyEnd + equal + 1
			bracket := bytes.IndexByte(data[start:], '[')
			if bracket < 0 {
				return false, errors.New("cannot locate pinned_projects array")
			}
			offset = start + bracket + 1
		}
	}
	if err := parser.Error(); err != nil {
		return false, err
	}
	var updated []byte
	quoted := strconv.Quote(path)
	if offset < 0 {
		updated = append([]byte("pinned_projects = ["+quoted+"]\n"), data...)
	} else {
		updated = append(updated, data[:offset]...)
		updated = append(updated, []byte(quoted+", ")...)
		updated = append(updated, data[offset:]...)
	}
	if _, _, err := Parse(updated); err != nil {
		return false, fmt.Errorf("cannot safely edit pinned_projects: %w", err)
	}
	if err := fileutil.Write(configPath, updated, 0600); err != nil {
		return false, err
	}
	return true, nil
}
