//go:build !windows && !js

package repository

import (
	"errors"
	"os"
	"os/signal"
	"sync"
	"syscall"

	"github.com/restic/restic/internal/debug"
)

// listen for incoming SIGHUP and ignore: restic checks with it whether the
// process of a lock still runs
var ignoreSIGHUP sync.Once

func init() {
	ignoreSIGHUP.Do(func() {
		go func() {
			c := make(chan os.Signal, 1)
			signal.Notify(c, syscall.SIGHUP)
			for s := range c {
				debug.Log("Signal received: %v\n", s)
			}
		}()
	})
}

// processExists reports whether the process retaining the lock may still run.
// Only a clear "no such process" counts as gone: a process of another user, or
// one outside this process's sandbox, answers with a permission error. Signal 0
// only asks; the process ID may meanwhile belong to a program that a real
// signal would stop.
func (l *lockHandle) processExists() bool {
	proc, err := os.FindProcess(l.PID)
	if err != nil {
		debug.Log("error searching for process %d: %v\n", l.PID, err)
		return false
	}
	defer func() {
		_ = proc.Release()
	}()

	err = proc.Signal(syscall.Signal(0))
	debug.Log("signal 0 to process %d: %v\n", l.PID, err)
	return !errors.Is(err, os.ErrProcessDone) && !errors.Is(err, syscall.ESRCH)
}
