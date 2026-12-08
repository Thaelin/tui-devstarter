package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/Thaelin/tui-devstarter/internal/config"
	"github.com/Thaelin/tui-devstarter/internal/fileutil"
)

type Project struct {
	Name         string    `json:"name"`
	Path         string    `json:"path"`
	DetectedType string    `json:"detected_type"`
	LastUsed     time.Time `json:"last_used"`
	LaunchCount  int       `json:"launch_count"`
}

type State struct {
	LastIndexed time.Time `json:"last_indexed"`
	Projects    []Project `json:"projects"`
}

func Load(path string) (State, bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return State{}, false, nil
	}
	if err != nil {
		return State{}, false, err
	}
	var state State
	if err := json.Unmarshal(data, &state); err != nil {
		return State{}, true, fmt.Errorf("parse cache: %w", err)
	}
	return state, true, nil
}

func Save(path string, state State) error {
	if state.Projects == nil {
		state.Projects = []Project{}
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	return fileutil.Write(path, append(data, '\n'), 0600)
}

func Sort(projects []Project) {
	sort.SliceStable(projects, func(i, j int) bool {
		a, b := projects[i], projects[j]
		if !a.LastUsed.Equal(b.LastUsed) {
			return a.LastUsed.After(b.LastUsed)
		}
		an, bn := strings.ToLower(a.Name), strings.ToLower(b.Name)
		if an != bn {
			return an < bn
		}
		return config.Key(a.Path) < config.Key(b.Path)
	})
}

func (s *State) Remove(path string) {
	for i := range s.Projects {
		if config.Key(s.Projects[i].Path) == config.Key(path) {
			s.Projects = append(s.Projects[:i], s.Projects[i+1:]...)
			return
		}
	}
}

func (s *State) Used(path string, now time.Time) {
	for i := range s.Projects {
		if config.Key(s.Projects[i].Path) == config.Key(path) {
			s.Projects[i].LastUsed = now
			s.Projects[i].LaunchCount++
			return
		}
	}
}

func (s *State) Prune() (int, error) {
	kept := make([]Project, 0, len(s.Projects))
	for _, p := range s.Projects {
		_, err := os.Stat(p.Path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return 0, fmt.Errorf("check %s: %w", p.Path, err)
		}
		kept = append(kept, p)
	}
	removed := len(s.Projects) - len(kept)
	s.Projects = kept
	return removed, nil
}
