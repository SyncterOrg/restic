package restorer

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/restic/restic/internal/repository"
	rtest "github.com/restic/restic/internal/test"
)

func TestRestorerPlannedAndResumed(t *testing.T) {
	repo := repository.TestRepository(t)
	baseTime := time.Now().Add(-time.Hour)
	sn, _ := saveSnapshot(t, repo, Snapshot{
		Nodes: map[string]Node{
			"planned": File{Data: "backup planned", ModTime: baseTime},
			"kept":    File{Data: "backup kept", ModTime: baseTime},
			"new":     File{Data: "backup new", ModTime: baseTime},
			"empty":   File{Data: "", ModTime: baseTime},
		},
	}, noopGetGenericAttributes)

	dst := t.TempDir()
	rtest.OK(t, os.WriteFile(filepath.Join(dst, "planned"), []byte("partial"), 0o600))
	rtest.OK(t, os.WriteFile(filepath.Join(dst, "kept"), []byte("mine"), 0o600))

	location := func(name string) string {
		return filepath.Join(string(filepath.Separator), name)
	}
	var planned []string
	plannedOK := false
	res := NewRestorer(repo, sn, Options{
		Overwrite: OverwriteNever,
		Planned: func(locations []string) error {
			plannedOK = true
			for _, name := range []string{"new", "empty"} {
				_, err := os.Stat(filepath.Join(dst, name))
				if !os.IsNotExist(err) {
					t.Errorf("%s exists before Planned: %v", name, err)
				}
			}
			planned = append(planned, locations...)
			return nil
		},
		Resumed: func(loc string) bool {
			return loc == location("planned")
		},
	})
	_, err := res.RestoreTo(context.Background(), dst)
	rtest.OK(t, err)
	if !plannedOK {
		t.Fatal("Planned was not called")
	}
	got := map[string]bool{}
	for _, loc := range planned {
		got[loc] = true
	}
	for _, name := range []string{"planned", "new", "empty"} {
		if !got[location(name)] {
			t.Errorf("Planned did not include %s: %v", name, planned)
		}
	}
	if got[location("kept")] {
		t.Errorf("Planned included a skipped file: %v", planned)
	}
	for name, want := range map[string]string{
		"planned": "backup planned",
		"kept":    "mine",
		"new":     "backup new",
		"empty":   "",
	} {
		data, err := os.ReadFile(filepath.Join(dst, name))
		if err != nil || string(data) != want {
			t.Errorf("%s = %q, %v; want %q", name, data, err, want)
		}
	}

	// A Planned error aborts before any file is written.
	dst2 := t.TempDir()
	res2 := NewRestorer(repo, sn, Options{
		Overwrite: OverwriteNever,
		Planned: func([]string) error {
			return fmt.Errorf("cannot save plan")
		},
	})
	if _, err := res2.RestoreTo(context.Background(), dst2); err == nil {
		t.Fatal("restore succeeded although Planned failed")
	}
	for _, name := range []string{"planned", "kept", "new", "empty"} {
		if _, err := os.Stat(filepath.Join(dst2, name)); !os.IsNotExist(err) {
			t.Errorf("%s was written although Planned failed: %v", name, err)
		}
	}
}
