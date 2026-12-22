package repository

import (
	"errors"
	"os"

	"github.com/restic/restic/internal/debug"
	"golang.org/x/sys/windows"
)

// processExists reports whether the process retaining the lock may still run.
// Windows answers "invalid parameter" for a process ID nobody has; any other
// error (such as access denied for a process of another account) means that it
// exists.
func (l *lockHandle) processExists() bool {
	proc, err := os.FindProcess(l.PID)
	if err != nil {
		debug.Log("error searching for process %d: %v\n", l.PID, err)
		return !errors.Is(err, windows.ERROR_INVALID_PARAMETER)
	}
	err = proc.Release()
	if err != nil {
		debug.Log("error releasing process %d: %v\n", l.PID, err)
	}
	return true
}
