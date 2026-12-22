//go:build !windows

package client_adapter

import stderrors "errors"

func NewLocalVSSFS(func(item string, err error)) (FileSystem, func(), error) {
	return nil, nil, stderrors.New("VSS is only available on Windows")
}
