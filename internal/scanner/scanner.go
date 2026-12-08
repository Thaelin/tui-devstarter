package scanner

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Thaelin/tui-devstarter/internal/config"
	"github.com/Thaelin/tui-devstarter/internal/store"
)

type ScanError struct {
	Path string
	Err  error
}

func (e *ScanError) Error() string { return fmt.Sprintf("scan %s: %v", e.Path, e.Err) }
func (e *ScanError) Unwrap() error { return e.Err }

func Scan(c config.Config, previous store.State, now time.Time) (store.State, error) {
	old := make(map[string]store.Project, len(previous.Projects))
	for _, p := range previous.Projects {
		old[config.Key(p.Path)] = p
	}
	found := map[string]bool{}
	state := store.State{LastIndexed: now, Projects: []store.Project{}}
	add := func(path, marker string) {
		key := config.Key(path)
		if found[key] {
			return
		}
		found[key] = true
		p := store.Project{Name: filepath.Base(path), Path: path, DetectedType: marker}
		if prev, ok := old[key]; ok {
			p.LastUsed, p.LaunchCount = prev.LastUsed, prev.LaunchCount
		}
		state.Projects = append(state.Projects, p)
	}
	ignored := map[string]bool{}
	for _, name := range c.IgnoreDirs {
		ignored[strings.ToLower(name)] = true
	}
	var walk func(string, int) error
	walk = func(path string, depth int) error {
		entries, err := os.ReadDir(path)
		if err != nil {
			return &ScanError{path, err}
		}
		names := make(map[string]bool, len(entries))
		for _, entry := range entries {
			names[strings.ToLower(entry.Name())] = true
		}
		for _, marker := range c.Markers {
			if names[strings.ToLower(marker)] {
				add(path, marker)
				return nil
			}
		}
		if depth >= c.MaxScanDepth {
			return nil
		}
		for _, entry := range entries {
			name := entry.Name()
			if !entry.IsDir() || entry.Type()&os.ModeSymlink != 0 || strings.HasPrefix(name, ".") || ignored[strings.ToLower(name)] {
				continue
			}
			if err := walk(filepath.Join(path, name), depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	for _, root := range c.ScanRoots {
		if err := walk(root, 0); err != nil {
			return store.State{}, err
		}
	}
	for _, path := range c.Pinned {
		add(path, "")
	}
	store.Sort(state.Projects)
	return state, nil
}
