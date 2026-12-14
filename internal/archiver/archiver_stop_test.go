package archiver

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/restic/restic/internal/checker"
	"github.com/restic/restic/internal/errors"
	"github.com/restic/restic/internal/fs"
	"github.com/restic/restic/internal/restic"
	rtest "github.com/restic/restic/internal/test"
)

func TestArchiverGracefulStopKeepsUploadedData(t *testing.T) {
	files := TestDir{}
	for i := 0; i < 40; i++ {
		files[fmt.Sprintf("file%02d", i)] = TestFile{Content: string(rtest.Random(i, 256*1024))}
	}
	tempdir, repo := prepareTempdirRepoSrc(t, files)
	back := rtest.Chdir(t, tempdir)
	defer back()

	ctx := context.Background()
	stop, stopNow := context.WithCancelCause(ctx)
	errStopped := errors.New("stopped by the user")
	arch := New(repo, fs.Track{FS: fs.NewLocal()}, Options{})
	var completed atomic.Int32
	arch.CompleteItem = func(_ string, action ItemAction, _ ItemStats, _ time.Duration) {
		if action == ActionFileNew && completed.Add(1) == 10 {
			stopNow(errStopped)
		}
	}
	sn, _, _, err := arch.Snapshot(ctx, []string{"."}, SnapshotOptions{Time: time.Now(), Stop: stop})
	if !errors.Is(err, errStopped) || sn != nil {
		t.Fatalf("stopped backup = %v, %v; want no snapshot and the stop cause", sn, err)
	}

	// Every pack written is in the index: nothing is orphaned.
	chkr := checker.New(repo, false)
	if _, errs := chkr.LoadIndex(ctx, nil); len(errs) > 0 {
		t.Fatal(errs)
	}
	errChan := make(chan error)
	go chkr.Packs(ctx, errChan)
	for err := range errChan {
		t.Errorf("after a graceful stop: %v", err)
	}
	kept := 0
	rtest.OK(t, repo.ListBlobs(ctx, func(pb restic.PackBlob) {
		if pb.Handle().Type == restic.DataBlob {
			kept++
		}
	}))
	if kept == 0 {
		t.Fatal("a graceful stop kept no data")
	}

	// The next backup reuses what the stopped one uploaded.
	arch = New(repo, fs.Track{FS: fs.NewLocal()}, Options{})
	_, _, summary, err := arch.Snapshot(ctx, []string{"."}, SnapshotOptions{Time: time.Now()})
	rtest.OK(t, err)
	if added := int(summary.DataBlobs); added+kept != len(files) {
		t.Errorf("rerun added %d blobs, stopped run kept %d; want %d in all", added, kept, len(files))
	}
	checker.TestCheckRepo(t, repo)
}
