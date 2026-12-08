package launcher

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"

	"github.com/Thaelin/tui-devstarter/internal/config"
	"github.com/Thaelin/tui-devstarter/internal/store"
)

type Command struct {
	Executable string
	Required   []string
	Args       []string
	Dir        string
	Env        []string
	Attached   bool
}

type handoff struct {
	Host    string            `json:"host"`
	Command string            `json:"command"`
	Env     map[string]string `json:"env"`
}

func Build(project store.Project, action config.Action, host, title string, env []string) (Command, error) {
	c := Command{Dir: project.Path, Env: mergeEnv(env, action.Env)}
	if title == "" {
		title = project.Name
	}
	switch config.Host(host) {
	case "wt-pwsh":
		c.Executable = "wt.exe"
		c.Required = []string{"wt.exe", "pwsh.exe"}
		c.Args = []string{"-w", "new", "new-tab", "--title", title, "--suppressApplicationTitle", "-d", project.Path, "pwsh.exe"}
		if action.Command != "" {
			c.Args = append(c.Args, "-NoExit", "-Command", action.Command)
		}
	case "wt-cmd":
		c.Executable = "wt.exe"
		c.Required = []string{"wt.exe", "cmd.exe"}
		c.Args = []string{"-w", "new", "new-tab", "--title", title, "--suppressApplicationTitle", "-d", project.Path, "cmd.exe"}
		if action.Command != "" {
			c.Args = append(c.Args, "/K", action.Command)
		}
	case "current":
		c.Executable, c.Required, c.Attached = "cmd.exe", []string{"cmd.exe"}, true
		if action.Command != "" {
			c.Args = []string{"/C", action.Command}
		}
	default:
		return c, fmt.Errorf("unknown terminal host %q", host)
	}
	if !c.Attached && action.Command != "" {
		executable, err := os.Executable()
		if err != nil {
			return c, err
		}
		data, err := json.Marshal(handoff{Host: config.Host(host), Command: action.Command, Env: action.Env})
		if err != nil {
			return c, err
		}
		c.Args = append(c.Args[:8], executable, "--internal-handoff", base64.RawURLEncoding.EncodeToString(data))
	}
	return c, nil
}

// RunHandoff applies action variables inside Windows Terminal's process tree.
func RunHandoff(encoded string) error {
	data, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return fmt.Errorf("invalid terminal handoff: %w", err)
	}
	var h handoff
	if err := json.Unmarshal(data, &h); err != nil {
		return fmt.Errorf("invalid terminal handoff: %w", err)
	}
	var executable string
	var args []string
	switch h.Host {
	case "wt-pwsh":
		executable = "pwsh.exe"
		if h.Command != "" {
			args = []string{"-NoExit", "-Command", h.Command}
		}
	case "wt-cmd":
		executable = "cmd.exe"
		if h.Command != "" {
			args = []string{"/K", h.Command}
		}
	default:
		return fmt.Errorf("invalid terminal handoff host %q", h.Host)
	}
	cmd := shellCommand(executable, args)
	cmd.Env = mergeEnv(os.Environ(), h.Env)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

func shellCommand(executable string, args []string) *exec.Cmd {
	cmd := exec.Command(executable, args...)
	if strings.EqualFold(executable, "cmd.exe") && len(args) == 2 && (args[0] == "/C" || args[0] == "/K") {
		cmd.SysProcAttr = &syscall.SysProcAttr{
			CmdLine: syscall.EscapeArg(cmd.Path) + " /S " + args[0] + ` "` + args[1] + `"`,
		}
	}
	return cmd
}

func mergeEnv(base []string, overrides map[string]string) []string {
	out := make([]string, 0, len(base)+len(overrides))
	for _, entry := range base {
		i := strings.IndexByte(entry, '=')
		if i <= 0 {
			out = append(out, entry)
			continue
		}
		found := false
		for key := range overrides {
			if strings.EqualFold(key, entry[:i]) {
				found = true
				break
			}
		}
		if !found {
			out = append(out, entry)
		}
	}
	for key, value := range overrides {
		out = append(out, key+"="+value)
	}
	return out
}

// Run calls started after the process starts and before waiting for attached sessions.
func Run(c Command, started func() error) error {
	for _, name := range c.Required {
		if _, err := exec.LookPath(name); err != nil {
			return fmt.Errorf("required executable %s not found: %w", name, err)
		}
	}
	cmd := shellCommand(c.Executable, c.Args)
	cmd.Dir, cmd.Env = c.Dir, c.Env
	if c.Attached {
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start %s: %w", c.Executable, err)
	}
	saveErr := started()
	if c.Attached {
		if err := cmd.Wait(); err != nil {
			if saveErr != nil {
				return fmt.Errorf("save usage: %v; session: %w", saveErr, err)
			}
			return err
		}
	} else {
		_ = cmd.Process.Release()
	}
	if saveErr != nil {
		return fmt.Errorf("save usage: %w", saveErr)
	}
	return nil
}
