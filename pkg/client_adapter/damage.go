package client_adapter

import (
	"context"
	stderrors "errors"

	"github.com/restic/restic/internal/restic"
)

// damageCheck tells stored data that is damaged or gone from data that could
// not be read this time.
type damageCheck struct {
	repo  *Repository
	packs restic.IDSet // every stored pack; listed when first needed
}

// confirmTree returns nil when the tree is proven unreadable for good: no
// index knows it, or every pack that holds it is missing or damaged.
// Otherwise it returns the reason why that is not certain.
func (d *damageCheck) confirmTree(ctx context.Context, treeID restic.ID, loadErr error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	for _, blob := range d.repo.LookupBlob(restic.BlobHandle{ID: treeID, Type: restic.TreeBlob}) {
		if d.packs == nil {
			packs := restic.NewIDSet()
			if err := d.repo.List(ctx, restic.PackFile, func(id restic.ID, _ int64) error {
				packs.Insert(id)
				return nil
			}); err != nil {
				return err
			}
			d.packs = packs
		}
		if !d.packs.Has(blob.PackID()) {
			continue
		}
		if _, err := d.repo.LoadRaw(ctx, restic.PackFile, blob.PackID()); err == nil {
			return loadErr // the pack is intact, so the first read failed for another reason
		} else if !stderrors.Is(err, restic.ErrInvalidData) {
			return err
		}
	}
	return nil
}
