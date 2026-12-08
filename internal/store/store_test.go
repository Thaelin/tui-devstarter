package store

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSaveSortAndPrune(t *testing.T) {
	dir := t.TempDir()
	existing := filepath.Join(dir, "existing")
	if err := os.Mkdir(existing, 0700); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	s := State{Projects: []Project{
		{Name: "z", Path: filepath.Join(dir, "gone")},
		{Name: "b", Path: existing},
		{Name: "a", Path: existing, LastUsed: now, LaunchCount: 2},
	}}
	Sort(s.Projects)
	if s.Projects[0].Name != "a" || s.Projects[1].Name != "b" {
		t.Fatalf("sort: %+v", s.Projects)
	}
	path := filepath.Join(dir, "state.json")
	if err := Save(path, s); err != nil {
		t.Fatal(err)
	}
	if err := Save(path, s); err != nil {
		t.Fatal(err)
	}
	got, exists, err := Load(path)
	if err != nil || !exists || got.Projects[0].LaunchCount != 2 {
		t.Fatalf("load: %+v %v %v", got, exists, err)
	}
	count, err := got.Prune()
	if err != nil || count != 1 {
		t.Fatalf("prune %d %v", count, err)
	}
}
