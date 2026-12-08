package tui

import (
	"testing"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/Thaelin/tui-devstarter/internal/store"
)

func TestFuzzyMatchingAndPicker(t *testing.T) {
	projects := []store.Project{{Name: "my-api"}, {Name: "other"}, {Name: "My-App"}}
	matches := Match(projects, "MAP")
	if len(matches) != 2 || matches[0].Name != "my-api" || matches[1].Name != "My-App" {
		t.Fatalf("matches: %+v", matches)
	}
	input := textinput.New()
	input.Focus()
	m := projectModel{input: input, all: projects, matches: projects}
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("oth")})
	m = updated.(projectModel)
	if len(m.matches) != 1 || m.matches[0].Name != "other" {
		t.Fatalf("filter: %+v", m.matches)
	}
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if !updated.(projectModel).chosen {
		t.Fatal("enter did not select")
	}
}
