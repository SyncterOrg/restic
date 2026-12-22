package client_adapter

import (
	"slices"

	"github.com/restic/restic/internal/data"
	"github.com/restic/restic/internal/restic"
)

// CopyIndex finds snapshots a repository already has, by the same rules as
// `restic copy` (cmd/restic/cmd_copy.go), which lives in a main package.
type CopyIndex struct {
	byOriginal map[restic.ID][]*data.Snapshot
}

// NewCopyIndex indexes the snapshots of the destination.
func NewCopyIndex(destination []*Snapshot) *CopyIndex {
	c := &CopyIndex{byOriginal: make(map[restic.ID][]*data.Snapshot)}
	for _, sn := range destination {
		c.Add(sn)
	}
	return c
}

// Add records a snapshot of the destination.
func (c *CopyIndex) Add(sn *Snapshot) {
	if sn.Original != nil && !sn.Original.IsNull() {
		c.byOriginal[*sn.Original] = append(c.byOriginal[*sn.Original], sn)
	}
	// An identical snapshot is a copy too.
	if sn.ID() != nil {
		c.byOriginal[*sn.ID()] = append(c.byOriginal[*sn.ID()], sn)
	}
}

// Find returns the destination's copy of a source snapshot, or nil.
func (c *CopyIndex) Find(source *Snapshot) *Snapshot {
	if source.ID() == nil {
		return nil
	}
	original := *source.ID()
	if source.Original != nil {
		original = *source.Original
	}
	for _, sn := range c.byOriginal[original] {
		if similarSnapshots(sn, source) {
			return sn
		}
	}
	return nil
}

// similarSnapshots reports whether everything except Parent and Original matches.
func similarSnapshots(a, b *data.Snapshot) bool {
	if a.Tree == nil || b.Tree == nil || !a.Tree.Equal(*b.Tree) || !a.Time.Equal(b.Time) ||
		a.Hostname != b.Hostname || a.Username != b.Username || a.UID != b.UID || a.GID != b.GID ||
		len(a.Paths) != len(b.Paths) || len(a.Tags) != len(b.Tags) {
		return false
	}
	return a.HasPaths(b.Paths) && a.HasTags(b.Tags) && slices.Equal(a.Excludes, b.Excludes)
}
