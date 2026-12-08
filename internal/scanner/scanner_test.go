package scanner

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Thaelin/tui-devstarter/internal/config"
	"github.com/Thaelin/tui-devstarter/internal/store"
)

func TestScanDepthMarkersPinsAndMetadata(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{"parent", "parent/nested", "group/child", "group/deep/too-deep", ".hidden", "vendor/ignored"} {
		path := filepath.Join(root, filepath.FromSlash(dir))
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, "go.mod"), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	pinned := filepath.Join(root, ".hidden")
	parent := filepath.Join(root, "parent")
	now := time.Now().UTC()
	c := config.Config{ScanRoots: []string{root}, Pinned: []string{pinned, parent}, Markers: []string{".git", "go.mod"}, IgnoreDirs: []string{"vendor"}, MaxScanDepth: 2}
	old := store.State{Projects: []store.Project{{Path: parent, LastUsed: now, LaunchCount: 7}}}
	got, err := Scan(c, old, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Projects) != 3 {
		t.Fatalf("projects: %+v", got.Projects)
	}
	if got.Projects[0].Path != parent || got.Projects[0].LaunchCount != 7 || got.Projects[0].DetectedType != "go.mod" {
		t.Fatalf("metadata not preserved: %+v", got.Projects)
	}
}

func TestScanErrorDoesNotReturnPartialState(t *testing.T) {
	root := t.TempDir()
	c := config.Config{ScanRoots: []string{root, filepath.Join(root, "missing")}, MaxScanDepth: 1}
	if state, err := Scan(c, store.State{}, time.Now()); err == nil || len(state.Projects) != 0 {
		t.Fatalf("state=%+v err=%v", state, err)
	}
}
