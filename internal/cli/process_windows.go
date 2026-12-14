//go:build windows

package cli

import "syscall"

const (
	processQueryLimitedInformation = 0x1000
	stillActive                    = 259
	// ERROR_INVALID_PARAMETER (WinError.h) is what OpenProcess returns for a
	// PID that does not exist. The syscall package does not export it.
	errorInvalidParameter syscall.Errno = 87
)

func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	h, err := syscall.OpenProcess(processQueryLimitedInformation, false, uint32(pid))
	if err != nil {
		return processAliveOnOpenError(err)
	}
	defer syscall.CloseHandle(h)
	var code uint32
	if err := syscall.GetExitCodeProcess(h, &code); err != nil {
		return true
	}
	return code == stillActive
}

// processAliveOnOpenError is fail-safe: only a clear "no such process"
// (ERROR_INVALID_PARAMETER) is treated as dead. Every other error means the
// process could not be inspected, so stale cleanup must keep its CA file.
func processAliveOnOpenError(err error) bool {
	if errno, ok := err.(syscall.Errno); ok && errno == errorInvalidParameter {
		return false
	}
	return true
}
