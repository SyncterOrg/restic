//go:build !windows && !js

package repository

import (
	"os"
	"testing"
	"time"
)

// PID 1 always runs and belongs to root.
func TestLockOfAnotherUsersProcessIsNotStale(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root may signal every process")
	}
	hostname, err := Hostname()
	if err != nil {
		t.Fatal(err)
	}
	lock := lockHandle{Lock: Lock{Time: time.Now(), PID: 1, Hostname: hostname}}
	if lock.stale() {
		t.Error("the lock of a running process of another user counts as stale")
	}
}
