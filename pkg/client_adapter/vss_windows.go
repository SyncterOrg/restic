//go:build windows

package client_adapter

import (
	"github.com/restic/restic/internal/fs"
	"github.com/restic/restic/internal/options"
)

// NewLocalVSSFS returns a VSS-backed local filesystem and its cleanup
// function. report is called when a shadow copy cannot be made: the files of
// that volume are then read live, and files in use may be missing.
func NewLocalVSSFS(report func(item string, err error)) (FileSystem, func(), error) {
	// The parser fills in restic's defaults. The zero value has a timeout of 0,
	// with which every shadow copy fails at once.
	cfg, err := fs.ParseVSSConfig(options.Options{})
	if err != nil {
		return nil, nil, err
	}
	vss := fs.NewLocalVss(report, func(string, ...any) {}, cfg)
	return vss, vss.DeleteSnapshots, nil
}
