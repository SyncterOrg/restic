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

func TestSkipIfUnchangedIgnoresAncestorMetadataButSavesTargetChanges(t *testing.T) {
	ctx := t.Context()
	tempdir := rtest.TempDir(t)
	repo := repository.TestRepository(t)
	chosen := filepath.Join(tempdir, "ancestor", "chosen")
	if err := os.MkdirAll(chosen, 0o755); err != nil {
		t.Fatal(err)
	}
	save(t, filepath.Join(chosen, "a.txt"), []byte("one"))

	arch := New(repo, fs.Track{FS: fs.NewLocal()}, Options{})
	opts := SnapshotOptions{Time: time.Now(), SkipIfUnchanged: true}
	first, firstID, _, err := arch.Snapshot(ctx, []string{chosen}, opts)
	if err != nil {
		t.Fatal(err)
	}
	if first == nil {
		t.Fatal("first snapshot was skipped")
	}

	// Only an ancestor above the chosen folder changes; the chosen folder
	// and its contents are unchanged, so the second backup is skipped.
	ancestor := filepath.Dir(chosen)
	stamp := time.Now().Add(2 * time.Hour)
	if err := os.Chtimes(ancestor, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	opts.Time = time.Now()
	opts.ParentSnapshot = first
	second, _, _, err := arch.Snapshot(ctx, []string{chosen}, opts)
	if err != nil {
		t.Fatal(err)
	}
	if second != nil {
		t.Fatalf("snapshot saved for ancestor-only metadata change: %v", firstID.String())
	}

	// A real change inside the chosen folder must still create a snapshot,
	// even though the ancestor still has different metadata.
	save(t, filepath.Join(chosen, "b.txt"), []byte("two"))
	opts.Time = time.Now()
	opts.ParentSnapshot = first
	third, _, _, err := arch.Snapshot(ctx, []string{chosen}, opts)
	if err != nil {
		t.Fatal(err)
	}
	if third == nil {
		t.Fatal("change inside the chosen folder was hidden by SkipIfUnchanged")
	}
}
