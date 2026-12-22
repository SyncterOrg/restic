package archiver

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/restic/restic/internal/fs"
	"github.com/restic/restic/internal/repository"
	rtest "github.com/restic/restic/internal/test"
)

func TestSnapshotExcludesFuncOverridesStaticExcludes(t *testing.T) {
	ctx := t.Context()
	tempdir := rtest.TempDir(t)
	repo := repository.TestRepository(t)
	chosen := filepath.Join(tempdir, "chosen")
	if err := os.MkdirAll(chosen, 0o755); err != nil {
		t.Fatal(err)
	}
	save(t, filepath.Join(chosen, "a.txt"), []byte("one"))

	arch := New(repo, fs.Track{FS: fs.NewLocal()}, Options{})
	want := []string{"never:pattern:*.tmp", "ignore:" + filepath.Join(chosen, ".syncterignore")}
	sn, _, _, err := arch.Snapshot(ctx, []string{chosen}, SnapshotOptions{
		Time:         time.Now(),
		Excludes:     []string{"*.stale"},
		ExcludesFunc: func() []string { return want },
	})
	if err != nil {
		t.Fatal(err)
	}
	if sn == nil {
		t.Fatal("snapshot was not created")
	}
	if len(sn.Excludes) != len(want) {
		t.Fatalf("excludes = %v, want %v", sn.Excludes, want)
	}
	for i := range want {
		if sn.Excludes[i] != want[i] {
			t.Fatalf("excludes = %v, want %v", sn.Excludes, want)
		}
	}
}
