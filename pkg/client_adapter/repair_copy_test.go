package client_adapter

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/restic/restic/internal/backend"
	"github.com/restic/restic/internal/backend/local"
	"github.com/restic/restic/internal/data"
	"github.com/restic/restic/internal/repository"
	"github.com/restic/restic/internal/restic"
)

// failingLoads refuses to load files of the given types.
type failingLoads struct {
	backend.Backend
	types map[backend.FileType]bool
}

var errNoNetwork = errors.New("connection reset by peer")

func (f *failingLoads) Load(ctx context.Context, h backend.Handle, length int, offset int64, fn func(rd io.Reader) error) error {
	if f.types[h.Type] {
		return errNoNetwork
	}
	return f.Backend.Load(ctx, h, length, offset, fn)
}

func newFailingRepo(t *testing.T) (*Repository, *failingLoads, string) {
	t.Helper()
	dir := t.TempDir()
	be, err := local.Create(context.Background(), local.Config{Path: dir, Connections: 2}, nil)
	if err != nil {
		t.Fatal(err)
	}
	wrapped := &failingLoads{Backend: be, types: map[backend.FileType]bool{}}
	repo, err := InitRepository(context.Background(), wrapped, "pw")
	if err != nil {
		t.Fatal(err)
	}
	return repo, wrapped, dir
}

// saveTree stores a tree in restic's own encoding, which a rewrite insists on.
func saveTree(t *testing.T, repo *Repository, mkNodes func(ctx context.Context, up restic.BlobSaver) ([]*data.Node, error)) ID {
	t.Helper()
	var id ID
	err := repo.WithBlobUploader(context.Background(), func(ctx context.Context, up restic.BlobSaverWithAsync) error {
		nodes, err := mkNodes(ctx, up)
		if err != nil {
			return err
		}
		id, err = data.SaveTree(ctx, up, func(yield func(data.NodeOrError) bool) {
			for _, node := range nodes {
				if !yield(data.NodeOrError{Node: node}) {
					return
				}
			}
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// saveNestedSnapshot stores /empty and /docs/a.txt.
func saveNestedSnapshot(t *testing.T, repo *Repository) (snapshot, docs ID) {
	t.Helper()
	empty := saveTree(t, repo, func(context.Context, restic.BlobSaver) ([]*data.Node, error) { return []*data.Node{}, nil })
	docs = saveTree(t, repo, func(ctx context.Context, up restic.BlobSaver) ([]*data.Node, error) {
		a, err := fileNode(ctx, up, "a.txt", "aaaa")
		if err != nil {
			return nil, err
		}
		b, err := fileNode(ctx, up, "b.txt", "bb")
		return []*data.Node{a, b}, err
	})
	root := saveTree(t, repo, func(context.Context, restic.BlobSaver) ([]*data.Node, error) {
		return []*data.Node{
			{Name: "docs", Type: data.NodeTypeDir, Mode: os.ModeDir | 0o755, Subtree: &docs},
			{Name: "empty", Type: data.NodeTypeDir, Mode: os.ModeDir | 0o755, Subtree: &empty},
		}, nil
	})
	return saveTestSnapshot(t, repo, root), docs
}

func TestRepairSnapshotsKeepsWhatItCouldNotRead(t *testing.T) {
	ctx := context.Background()
	for _, failing := range []backend.FileType{backend.SnapshotFile, backend.PackFile} {
		repo, be, _ := newFailingRepo(t)
		saveNestedSnapshot(t, repo)
		var id ID
		_ = repo.List(ctx, restic.SnapshotFile, func(found restic.ID, _ int64) error { id = found; return nil })

		be.types[failing] = true
		_, err := RepairSnapshots(ctx, repo, []ID{id}, false, true)
		if !errors.Is(err, errNoNetwork) {
			t.Errorf("%v not readable: error = %v, want the storage error", failing, err)
		}
		if n := countFiles(t, repo, restic.SnapshotFile); n != 1 {
			t.Errorf("%v not readable: %d snapshots left, want the untouched one", failing, n)
		}
	}
}

func TestRepairSnapshotsDamagedFiles(t *testing.T) {
	ctx := context.Background()

	t.Run("snapshot file", func(t *testing.T) {
		repo, _, dir := newFailingRepo(t)
		id, _ := saveNestedSnapshot(t, repo)
		truncateFile(t, filepath.Join(dir, "snapshots", id.String()))

		results, err := RepairSnapshots(ctx, repo, []ID{id}, false, false)
		if err != nil || len(results) != 1 || !results[0].Unreadable || results[0].Removed {
			t.Fatalf("results = %+v, error = %v; want one unreadable snapshot that stays", results, err)
		}
		results, err = RepairSnapshots(ctx, repo, []ID{id}, false, true)
		if err != nil || len(results) != 1 || !results[0].Unreadable || !results[0].Removed {
			t.Fatalf("results = %+v, error = %v; want one unreadable snapshot removed", results, err)
		}
		if n := countFiles(t, repo, restic.SnapshotFile); n != 0 {
			t.Fatalf("%d snapshot files left, want 0", n)
		}
	})

	t.Run("folder data gone", func(t *testing.T) {
		repo, _, dir := newFailingRepo(t)
		id, docs := saveNestedSnapshot(t, repo)
		packs := repo.LookupBlob(restic.BlobHandle{ID: docs, Type: restic.TreeBlob})
		name := packs[0].PackID().String()
		if err := os.Remove(filepath.Join(dir, "data", name[:2], name)); err != nil {
			t.Fatal(err)
		}
		results, err := RepairSnapshots(ctx, repo, []ID{id}, false, true)
		if err != nil || len(results) != 1 || results[0].NewID == "" || !results[0].Removed {
			t.Fatalf("results = %+v, error = %v; want a repaired snapshot in place of the old one", results, err)
		}
	})
}

func truncateFile(t *testing.T, name string) {
	t.Helper()
	if err := os.Chmod(name, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(name, 10); err != nil {
		t.Fatal(err)
	}
}

func TestRewriteSnapshotKeepsEmptyFolders(t *testing.T) {
	ctx := context.Background()
	repo := newLocalTestRepo(t, "pw")
	id, _ := saveNestedSnapshot(t, repo)
	sn, err := LoadSnapshot(ctx, repo, id)
	if err != nil {
		t.Fatal(err)
	}

	newID, size, err := RewriteSnapshot(ctx, repo, sn, []string{"/docs/a.txt"})
	if err != nil {
		t.Fatal(err)
	}
	rewritten, err := LoadSnapshot(ctx, repo, newID)
	if err != nil {
		t.Fatal(err)
	}
	tree, err := LoadTree(ctx, repo, *rewritten.Tree)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, node := range tree.Nodes {
		names = append(names, node.Name)
	}
	if strings.Join(names, ",") != "docs,empty" {
		t.Errorf("folders = %v, want docs and empty", names)
	}
	if rewritten.Summary == nil || rewritten.Summary.TotalFilesProcessed != 1 || rewritten.Summary.TotalBytesProcessed != 2 ||
		size.FileCount != 1 || size.FileSize != 2 {
		t.Errorf("summary = %+v, size = %+v; want the one file that is left", rewritten.Summary, size)
	}

	if _, _, err := RewriteSnapshot(ctx, repo, sn, []string{"/docs", "/empty"}); err == nil {
		t.Error("a rewrite that leaves nothing must fail")
	}
}

func TestCopyIndex(t *testing.T) {
	ctx := context.Background()
	src, dst := newLocalTestRepo(t, "pw"), newLocalTestRepo(t, "pw")
	first, _ := saveNestedSnapshot(t, src)
	sn, err := LoadSnapshot(ctx, src, first)
	if err != nil {
		t.Fatal(err)
	}
	edited, _, err := RewriteSnapshot(ctx, src, sn, []string{"/docs/a.txt"})
	if err != nil {
		t.Fatal(err)
	}
	later := *sn
	later.Time = sn.Time.Add(time.Hour)
	laterID, err := SaveSnapshot(ctx, src, &later)
	if err != nil {
		t.Fatal(err)
	}

	index := func() *CopyIndex {
		var list []*Snapshot
		if err := ForAllSnapshots(ctx, dst, nil, func(_ ID, sn *Snapshot, err error) error {
			list = append(list, sn)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return NewCopyIndex(list)
	}
	has := func(id ID) bool {
		sn, err := LoadSnapshot(ctx, src, id)
		if err != nil {
			t.Fatal(err)
		}
		return index().Find(sn) != nil
	}

	if _, _, err := CopySnapshots(ctx, src, dst, []ID{edited}); err != nil {
		t.Fatal(err)
	}
	if !has(edited) {
		t.Error("the copied edited snapshot is not found: it would be copied again")
	}
	if has(first) {
		t.Error("the untouched original counts as copied")
	}
	if has(laterID) {
		t.Error("another snapshot of the same data counts as copied")
	}
	if _, _, err := CopySnapshots(ctx, src, dst, []ID{first}); err != nil {
		t.Fatal(err)
	}
	if !has(first) || !has(edited) {
		t.Error("a copied snapshot is not found")
	}
}

func TestDamagedLockFile(t *testing.T) {
	repository.TestSetLockTimeout(t, 20*time.Millisecond)
	ctx := context.Background()
	repo, _, dir := newFailingRepo(t)
	name := filepath.Join(dir, "locks", restic.Hash([]byte("whole")).String())
	if err := os.WriteFile(name, []byte("half"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := LockRepository(ctx, repo, false); !IsInvalidLock(err) {
		t.Fatalf("error = %v, want a damaged lock file", err)
	}
	if _, err := RemoveAllRepositoryLocks(ctx, repo); err != nil {
		t.Fatal(err)
	}
	unlock, _, err := LockRepository(ctx, repo, false)
	if err != nil {
		t.Fatal(err)
	}
	unlock()
}

func TestFindLatestSnapshotForBackupSkipsDamagedFiles(t *testing.T) {
	ctx := context.Background()
	repo, be, dir := newFailingRepo(t)
	tree := saveTestTree(t, repo, func(context.Context, restic.BlobSaver) ([]*data.Node, error) { return []*data.Node{}, nil })
	good := saveTestSnapshot(t, repo, tree)
	damaged := saveTestSnapshot(t, repo, tree)
	truncateFile(t, filepath.Join(dir, "snapshots", damaged.String()))

	find := func(host string) (*Snapshot, error) {
		return FindLatestSnapshotForBackup(ctx, repo, []string{"/source"}, nil, host, time.Now())
	}
	if sn, err := find("test-host"); err != nil || sn == nil || *sn.ID() != good {
		t.Fatalf("parent = %v, %v; want the readable snapshot", sn, err)
	}
	if sn, err := find("other-host"); err != nil || sn != nil {
		t.Fatalf("parent of another host = %v, %v; want none", sn, err)
	}
	be.types[backend.SnapshotFile] = true
	if _, err := find("test-host"); !errors.Is(err, errNoNetwork) {
		t.Fatalf("error = %v, want the storage error", err)
	}
}
