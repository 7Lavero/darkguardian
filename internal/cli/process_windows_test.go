//go:build windows

package cli

import (
	"errors"
	"os"
	"syscall"
	"testing"
)

func TestProcessAliveOnOpenErrorIsFailSafe(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"invalid parameter means no such process", errorInvalidParameter, false},
		{"access denied means alive", syscall.ERROR_ACCESS_DENIED, true},
		{"other errno means alive", syscall.Errno(1234), true},
		{"non-errno means alive", errors.New("boom"), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := processAliveOnOpenError(tt.err); got != tt.want {
				t.Fatalf("processAliveOnOpenError(%v) = %v, want %v", tt.err, got, tt.want)
			}
		})
	}
}

func TestProcessAliveCurrentProcess(t *testing.T) {
	if !processAlive(os.Getpid()) {
		t.Fatalf("current process %d should be alive", os.Getpid())
	}
	if processAlive(0) {
		t.Fatal("pid 0 should not be alive")
	}
	if processAlive(-1) {
		t.Fatal("negative pid should not be alive")
	}
}
