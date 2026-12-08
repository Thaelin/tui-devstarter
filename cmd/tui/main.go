package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"

	"github.com/Thaelin/tui-devstarter/internal/config"
	"github.com/Thaelin/tui-devstarter/internal/launcher"
	"github.com/Thaelin/tui-devstarter/internal/scanner"
	"github.com/Thaelin/tui-devstarter/internal/store"
	"github.com/Thaelin/tui-devstarter/internal/tui"
)

const usage = `Usage: tui [command] [flags]

Commands:
  add [path]  Pin a project directory (default: current directory)
  refresh     Rescan project roots
  prune       Remove missing projects from the cache
  actions     List available actions
  config      Open the configuration in EDITOR (or Notepad)
  help        Show this help

Flags:
  -q, --quick           Use defaults without action or host prompts
  -a, --action ID       Select an action directly
  -p, --project QUERY   Fuzzy-match a project name
  -h, --help            Show this help
`

func main() {
	if len(os.Args) == 3 && os.Args[1] == "--internal-handoff" {
		if err := launcher.RunHandoff(os.Args[2]); err != nil {
			fmt.Fprintln(os.Stderr, "tui:", err)
			os.Exit(1)
		}
		return
	}
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "tui:", err)
		os.Exit(1)
	}
}

type picker interface {
	Project([]store.Project) (store.Project, error)
	Action([]config.Action, string) (string, error)
	Host(string) (string, error)
	Remove(string) (bool, error)
}

type terminalPicker struct{}

func (terminalPicker) Project(projects []store.Project) (store.Project, error) {
	return tui.SelectProject(projects)
}
func (terminalPicker) Action(actions []config.Action, selected string) (string, error) {
	return tui.SelectAction(actions, selected)
}
func (terminalPicker) Host(selected string) (string, error) { return tui.SelectHost(selected) }
func (terminalPicker) Remove(path string) (bool, error)     { return tui.ConfirmRemoval(path) }

func run(args []string, out, errOut io.Writer) error {
	return runWithPicker(args, out, errOut, terminalPicker{})
}

func runWithPicker(args []string, out, errOut io.Writer, picker picker) error {
	flags := flag.NewFlagSet("tui", flag.ContinueOnError)
	flags.SetOutput(errOut)
	flags.Usage = func() { fmt.Fprint(out, usage) }
	var quick bool
	var actionID, query string
	flags.BoolVar(&quick, "q", false, "")
	flags.BoolVar(&quick, "quick", false, "")
	flags.StringVar(&actionID, "a", "", "")
	flags.StringVar(&actionID, "action", "", "")
	flags.StringVar(&query, "p", "", "")
	flags.StringVar(&query, "project", "", "")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	pos := flags.Args()
	command := ""
	if len(pos) > 0 {
		command = pos[0]
	}
	switch command {
	case "", "add", "refresh", "prune", "actions", "config", "help":
	default:
		fmt.Fprint(out, usage)
		return nil
	}
	if command == "help" {
		if len(pos) > 1 {
			return errors.New("too many arguments")
		}
		fmt.Fprint(out, usage)
		return nil
	}
	if command != "" && (quick || actionID != "" || query != "") {
		return errors.New("launch flags cannot be combined with a command")
	}
	if (command == "add" && len(pos) > 2) || (command != "add" && len(pos) > 1) {
		return errors.New("too many arguments")
	}
	dir, err := config.Dir()
	if err != nil {
		return err
	}
	configPath, statePath := filepath.Join(dir, "config.toml"), filepath.Join(dir, "projects.json")
	c, created, warnings, err := config.Load(configPath)
	if err != nil {
		return err
	}
	if created {
		fmt.Fprintf(out, "Created configuration: %s\n", configPath)
	}
	for _, warning := range warnings {
		fmt.Fprintln(errOut, "warning:", warning)
	}

	if command == "config" || command == "actions" {
		if created {
			if _, err := ensureState(c, statePath, true, false, errOut); err != nil {
				fmt.Fprintln(errOut, "warning:", err)
			}
		}
		if command == "config" {
			fmt.Fprintln(out, configPath)
			return openEditor(configPath)
		}
		for _, action := range c.Actions {
			fmt.Fprintf(out, "%s\t%s\n", action.ID, action.Name)
		}
		return nil
	}
	if command == "refresh" {
		previous, _, err := store.Load(statePath)
		if err != nil {
			return err
		}
		next, err := scanner.Scan(c, previous, time.Now())
		if err != nil {
			return err
		}
		if err := store.Save(statePath, next); err != nil {
			return err
		}
		fmt.Fprintf(out, "Indexed %d projects.\n", len(next.Projects))
		return nil
	}
	state, err := ensureState(c, statePath, created, command == "", errOut)
	if err != nil {
		return err
	}
	switch command {
	case "prune":
		count, err := state.Prune()
		if err != nil {
			return err
		}
		if err := store.Save(statePath, state); err != nil {
			return err
		}
		fmt.Fprintf(out, "Removed %d projects.\n", count)
		return nil
	case "add":
		path := "."
		if len(pos) == 2 {
			path = pos[1]
		}
		path, err = config.Path(path)
		if err != nil {
			return err
		}
		added, err := config.AddPin(configPath, path)
		if err != nil {
			return err
		}
		found := false
		for _, p := range state.Projects {
			found = found || config.Key(p.Path) == config.Key(path)
		}
		if !found {
			state.Projects = append(state.Projects, store.Project{Name: filepath.Base(path), Path: path})
			if err := store.Save(statePath, state); err != nil {
				return fmt.Errorf("pin saved but cache update failed: %w", err)
			}
		}
		if added {
			fmt.Fprintf(out, "Pinned %s\n", path)
		} else {
			fmt.Fprintf(out, "Already pinned: %s\n", path)
		}
		return nil
	}
	store.Sort(state.Projects)
	projects := state.Projects
	if query != "" {
		projects = tui.Match(projects, query)
		if len(projects) == 0 {
			return fmt.Errorf("no projects match %q", query)
		}
	}
	var project store.Project
	for {
		if query != "" && len(projects) == 1 {
			project = projects[0]
		} else {
			project, err = picker.Project(projects)
			if err != nil {
				return err
			}
		}
		info, statErr := os.Stat(project.Path)
		if errors.Is(statErr, os.ErrNotExist) {
			remove, err := picker.Remove(project.Path)
			if err != nil {
				return err
			}
			if remove {
				state.Remove(project.Path)
				if err := store.Save(statePath, state); err != nil {
					return err
				}
			}
			return fmt.Errorf("project no longer exists: %s", project.Path)
		}
		if statErr != nil {
			return fmt.Errorf("check project: %w", statErr)
		}
		if !info.IsDir() {
			return fmt.Errorf("project is not a directory: %s", project.Path)
		}
		break
	}
	override := c.Override(project.Name, project.Path)
	defaultAction := c.DefaultAction
	if override.Action != "" {
		defaultAction = override.Action
	}
	selectedAction := defaultAction
	if actionID != "" {
		selectedAction = actionID
	}
	_, validAction := c.Action(selectedAction)
	if !validAction {
		fmt.Fprintf(errOut, "warning: unknown action %q; choose an action\n", selectedAction)
	}
	if !validAction || (!quick && actionID == "") {
		selectedAction, err = picker.Action(c.Actions, selectedAction)
		if err != nil {
			return err
		}
	}
	action, ok := c.Action(selectedAction)
	if !ok {
		return fmt.Errorf("unknown action %q", selectedAction)
	}
	host := c.DefaultHost
	if override.Host != "" {
		host = override.Host
	}
	validHost := host == "wt-pwsh" || host == "wt-cmd" || host == "current"
	if !validHost {
		fmt.Fprintf(errOut, "warning: unknown host %q; choose a host\n", host)
	}
	if !quick || !validHost {
		host, err = picker.Host(host)
		if err != nil {
			return err
		}
	}
	cmd, err := launcher.Build(project, action, host, override.Title, os.Environ())
	if err != nil {
		return err
	}
	return launcher.Run(cmd, func() error {
		state.Used(project.Path, time.Now())
		return store.Save(statePath, state)
	})
}

func ensureState(c config.Config, path string, firstRun, autoRefresh bool, errOut io.Writer) (store.State, error) {
	state, exists, err := store.Load(path)
	if err != nil {
		return state, err
	}
	if exists && (!autoRefresh || time.Since(state.LastIndexed) < time.Duration(c.CacheTTLHours)*time.Hour) {
		return state, nil
	}
	next, err := scanner.Scan(c, state, time.Now())
	if err != nil {
		var scanErr *scanner.ScanError
		defaultRoot, rootErr := config.Path(`~\projects`)
		if firstRun && !exists && rootErr == nil && errors.As(err, &scanErr) &&
			errors.Is(err, os.ErrNotExist) && config.Key(scanErr.Path) == config.Key(defaultRoot) {
			fmt.Fprintln(errOut, "warning:", err)
			next = store.State{LastIndexed: time.Now(), Projects: []store.Project{}}
		} else if exists && autoRefresh {
			fmt.Fprintln(errOut, "warning: refresh failed; using cached projects:", err)
			return state, nil
		} else {
			return state, err
		}
	}
	if err := store.Save(path, next); err != nil {
		return state, err
	}
	return next, nil
}

func openEditor(path string) error {
	editor := strings.TrimSpace(os.Getenv("EDITOR"))
	if editor == "" {
		editor = "notepad.exe"
	}
	args, err := windows.DecomposeCommandLine(editor)
	if err != nil || len(args) == 0 || args[0] == "" {
		return fmt.Errorf("invalid EDITOR %q", editor)
	}
	cmd := exec.Command(args[0], append(args[1:], path)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}
