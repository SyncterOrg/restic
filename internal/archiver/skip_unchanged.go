package archiver

import (
	"context"

	"github.com/restic/restic/internal/data"
	"github.com/restic/restic/internal/restic"
)

// sameTargetsIgnoringAncestorMetadata reports whether two root trees contain
// the same target nodes, allowing metadata differences on the directories
// above the targets. Those directories are not chosen by the user and change
// whenever anything in them changes (for example the system temp folder), so
// they must not turn an unchanged backup into a new snapshot.
func (arch *Archiver) sameTargetsIgnoringAncestorMetadata(
	ctx context.Context,
	newRoot, oldRoot restic.ID,
	targets []backupTarget,
) bool {
	for _, target := range targets {
		components, _ := pathComponents(arch.FS, target.Path, false)
		if len(components) == 0 {
			return false
		}
		if !arch.sameTarget(ctx, newRoot, oldRoot, components) {
			return false
		}
	}
	return true
}

func (arch *Archiver) loadTreeNodes(ctx context.Context, id restic.ID) (map[string]*data.Node, bool) {
	iter, err := data.LoadTree(ctx, arch.Repo, id)
	if err != nil {
		return nil, false
	}
	nodes := make(map[string]*data.Node)
	for item := range iter {
		if item.Error != nil {
			return nil, false
		}
		if item.Node != nil {
			nodes[item.Node.Name] = item.Node
		}
	}
	return nodes, true
}

func (arch *Archiver) sameTarget(
	ctx context.Context,
	newRoot, oldRoot restic.ID,
	components []string,
) bool {
	newID, oldID := newRoot, oldRoot
	for index, component := range components {
		newNodes, ok := arch.loadTreeNodes(ctx, newID)
		if !ok {
			return false
		}
		oldNodes, ok := arch.loadTreeNodes(ctx, oldID)
		if !ok {
			return false
		}
		newNode, ok := newNodes[component]
		if !ok {
			return false
		}
		oldNode, ok := oldNodes[component]
		if !ok {
			return false
		}
		if index == len(components)-1 {
			return newNode.Equals(*oldNode)
		}
		if newNode.Subtree == nil || oldNode.Subtree == nil {
			return false
		}
		if newNode.Subtree.Equal(*oldNode.Subtree) {
			// The whole subtree below this ancestor is identical, including
			// the chosen target and all its metadata.
			return true
		}
		newID, oldID = *newNode.Subtree, *oldNode.Subtree
	}
	return false
}
