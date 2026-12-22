package restorer

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/restic/restic/internal/repository"
	"github.com/restic/restic/internal/restic"
	rtest "github.com/restic/restic/internal/test"
)

// badBlobRepo reports the blobs in bad as damaged.
type badBlobRepo struct {
	restic.Repository
	bad map[restic.ID]bool
}

var errDamaged = errors.New("ciphertext verification failed")

func (r badBlobRepo) LoadBlobsFromPack(ctx context.Context, packID restic.ID, blobs []restic.BlobHandle, fn func(restic.BlobHandle, []byte, error) error) error {
	return r.Repository.LoadBlobsFromPack(ctx, packID, blobs, func(h restic.BlobHandle, buf []byte, err error) error {
		if r.bad[h.ID] {
			return fn(h, nil, errDamaged)
		}
		return fn(h, buf, err)
	})
}

func TestRestorerDamagedBlob(t *testing.T) {
	baseTime := time.Now().Add(-time.Hour).Truncate(time.Second)
	repo := repository.TestRepository(t)
	sn, _ := saveSnapshot(t, repo, Snapshot{
		Nodes: map[string]Node{
			"bad":     File{Data: "damaged content", ModTime: baseTime},
			"good":    File{Data: "good content", ModTime: baseTime},
			"linkOne": File{Data: "shared damaged", ModTime: baseTime, Links: 2, Inode: 7},
			"linkTwo": File{Data: "shared damaged", ModTime: baseTime, Links: 2, Inode: 7},
		},
	}, noopGetGenericAttributes)
	bad := badBlobRepo{Repository: repo, bad: map[restic.ID]bool{
		restic.Hash([]byte("damaged content")): true,
		restic.Hash([]byte("shared damaged")):  true,
	}}
	location := func(name string) string { return filepath.Join(string(filepath.Separator), name) }

	// The default handler stops the restore. The error must come back even
	// when the damaged blob is the last one wanted from its pack.
	dst := t.TempDir()
	rtest.OK(t, os.WriteFile(filepath.Join(dst, "bad"), []byte("old content"), 0o600))
	_, err := NewRestorer(bad, sn, Options{}).RestoreTo(context.Background(), dst)
	if !errors.Is(err, errDamaged) {
		t.Fatalf("restore of a damaged blob returned %v, want %v", err, errDamaged)
	}

	// A handler that goes on gets every other file, and the bad one is not
	// dressed up with the snapshot's modification time.
	dst = t.TempDir()
	rtest.OK(t, os.WriteFile(filepath.Join(dst, "bad"), []byte("old content"), 0o600))
	res := NewRestorer(bad, sn, Options{Overwrite: OverwriteIfChanged})
	reported := map[string]error{}
	res.Error = func(location string, err error) error {
		reported[location] = err
		return nil
	}
	count, err := res.RestoreTo(context.Background(), dst)
	rtest.OK(t, err)
	if count != 1 {
		t.Errorf("restored file count = %d, want 1", count)
	}
	if !errors.Is(reported[location("bad")], errDamaged) || reported[location("good")] != nil {
		t.Errorf("reported = %v", reported)
	}
	if len(reported) != 3 { // bad and both names of the hard link
		t.Errorf("reported %d locations, want 3: %v", len(reported), reported)
	}
	content, err := os.ReadFile(filepath.Join(dst, "good"))
	if err != nil || string(content) != "good content" {
		t.Errorf("good = %q, %v", content, err)
	}
	fi, err := os.Stat(filepath.Join(dst, "bad"))
	rtest.OK(t, err)
	if fi.ModTime().Equal(baseTime) {
		t.Error("the damaged file got the snapshot's modification time")
	}
}

func TestRestorerUnknownBlob(t *testing.T) {
	repo := repository.TestRepository(t)
	sn, _ := saveSnapshot(t, repo, Snapshot{
		Nodes: map[string]Node{
			"unknown": File{Data: "content the index lost"},
			"good":    File{Data: "good content"},
		},
	}, noopGetGenericAttributes)
	dst := t.TempDir()
	res := NewRestorer(unknownBlobRepo{repo, restic.Hash([]byte("content the index lost"))}, sn, Options{})
	var reported []string
	res.Error = func(location string, _ error) error {
		reported = append(reported, location)
		return nil
	}
	_, err := res.RestoreTo(context.Background(), dst)
	rtest.OK(t, err)
	if len(reported) != 1 || filepath.Base(reported[0]) != "unknown" {
		t.Errorf("reported = %v, want only unknown", reported)
	}
	content, err := os.ReadFile(filepath.Join(dst, "good"))
	if err != nil || string(content) != "good content" {
		t.Errorf("good = %q, %v", content, err)
	}
}

type unknownBlobRepo struct {
	restic.Repository
	unknown restic.ID
}

func (r unknownBlobRepo) LookupBlob(h restic.BlobHandle) []restic.PackBlob {
	if h.ID == r.unknown {
		return nil
	}
	return r.Repository.LookupBlob(h)
}
