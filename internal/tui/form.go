package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/huh"

	"github.com/Thaelin/tui-devstarter/internal/config"
	"github.com/Thaelin/tui-devstarter/internal/store"
)

func Fuzzy(name, query string) bool {
	n, q := []rune(strings.ToLower(name)), []rune(strings.ToLower(query))
	i := 0
	for _, r := range n {
		if i < len(q) && r == q[i] {
			i++
		}
	}
	return i == len(q)
}

func Match(projects []store.Project, query string) []store.Project {
	var matches []store.Project
	for _, p := range projects {
		if Fuzzy(p.Name, query) {
			matches = append(matches, p)
		}
	}
	return matches
}

type projectModel struct {
	input    textinput.Model
	all      []store.Project
	matches  []store.Project
	selected int
	chosen   bool
}

func (m projectModel) Init() tea.Cmd { return textinput.Blink }

func (m projectModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if key, ok := msg.(tea.KeyMsg); ok {
		switch key.String() {
		case "ctrl+c", "esc":
			return m, tea.Quit
		case "enter":
			if len(m.matches) > 0 {
				m.chosen = true
				return m, tea.Quit
			}
			return m, nil
		case "up", "ctrl+p":
			if m.selected > 0 {
				m.selected--
			}
			return m, nil
		case "down", "ctrl+n":
			if m.selected+1 < len(m.matches) {
				m.selected++
			}
			return m, nil
		}
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	m.matches = Match(m.all, m.input.Value())
	if m.selected >= len(m.matches) {
		m.selected = max(0, len(m.matches)-1)
	}
	return m, cmd
}

func (m projectModel) View() string {
	var b strings.Builder
	b.WriteString("Select project (type to fuzzy filter)\n")
	b.WriteString(m.input.View() + "\n")
	if len(m.matches) == 0 {
		b.WriteString("  No matches\n")
	}
	start := max(0, m.selected-9)
	end := min(len(m.matches), start+10)
	for i := start; i < end; i++ {
		p := m.matches[i]
		cursor := "  "
		if i == m.selected {
			cursor = "> "
		}
		badge := ""
		if p.DetectedType != "" {
			badge = " [" + p.DetectedType + "]"
		}
		fmt.Fprintf(&b, "%s%s%s  %s\n", cursor, p.Name, badge, shortPath(p.Path))
	}
	b.WriteString("↑/↓ select • enter confirm • esc cancel\n")
	return b.String()
}

func shortPath(path string) string {
	home, err := os.UserHomeDir()
	if err == nil && (config.Key(path) == config.Key(home) || strings.HasPrefix(config.Key(path), config.Key(home)+string(filepath.Separator))) {
		return "~" + path[len(home):]
	}
	return path
}

func SelectProject(projects []store.Project) (store.Project, error) {
	if len(projects) == 0 {
		return store.Project{}, fmt.Errorf("no projects found; configure scan_roots or use tui add")
	}
	input := textinput.New()
	input.Placeholder = "Search projects"
	input.Focus()
	m := projectModel{input: input, all: projects, matches: projects}
	result, err := tea.NewProgram(m).Run()
	if err != nil {
		return store.Project{}, err
	}
	final := result.(projectModel)
	if !final.chosen {
		return store.Project{}, fmt.Errorf("selection canceled")
	}
	return final.matches[final.selected], nil
}

func SelectAction(actions []config.Action, selected string) (string, error) {
	options := make([]huh.Option[string], 0, len(actions))
	for _, a := range actions {
		options = append(options, huh.NewOption(a.Name, a.ID))
	}
	err := huh.NewSelect[string]().Title("Select action").Options(options...).Value(&selected).Run()
	return selected, err
}

func SelectHost(selected string) (string, error) {
	options := []huh.Option[string]{
		huh.NewOption("Windows Terminal (PowerShell)", "wt-pwsh"),
		huh.NewOption("Windows Terminal (CMD)", "wt-cmd"),
		huh.NewOption("Current Terminal", "current"),
	}
	err := huh.NewSelect[string]().Title("Select terminal host").Options(options...).Value(&selected).Run()
	return selected, err
}

func ConfirmRemoval(path string) (bool, error) {
	var confirm bool
	err := huh.NewConfirm().Title("Project no longer exists. Remove from cache?").Description(path).Value(&confirm).Run()
	return confirm, err
}
