package event

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"syscall"
)

const (
	// DefaultFIFOPath is the named-pipe path the hook handler writes to
	// and the TUI reads from. Lives at /tmp so cross-process discovery
	// is filesystem-free.
	DefaultFIFOPath = "/tmp/tonys-agent-telemetry.fifo"
	// PIDFilePath holds the active TUI's pid for stale-cleanup logic.
	PIDFilePath = "/tmp/tonys-agent-telemetry.pid"
)

// CreateFIFO creates the named pipe at DefaultFIFOPath. Removes stale
// pipe + pid file if the previous TUI is dead. Returns an error if
// another live instance is detected.
func CreateFIFO() error {
	return createFIFOImpl(DefaultFIFOPath, PIDFilePath)
}

// RemoveFIFO cleans up the named pipe and PID file.
func RemoveFIFO() {
	_ = os.Remove(DefaultFIFOPath)
	_ = os.Remove(PIDFilePath)
}

// createFIFOImpl is the testable core of CreateFIFO that accepts
// explicit paths. Guard-clause style: every failure to validate the
// existing pid file falls through to "clean up + create fresh".
func createFIFOImpl(fifoPath, pidPath string) error {
	if isInstanceLive(pidPath) {
		return fmt.Errorf("another instance running")
	}

	// Either no pid file, dead pid, or unparseable pid — clean any
	// leftovers and create a fresh FIFO.
	_ = os.Remove(fifoPath)
	_ = os.Remove(pidPath)

	if err := syscall.Mkfifo(fifoPath, 0o600); err != nil {
		return fmt.Errorf("mkfifo %s: %w", fifoPath, err)
	}
	if err := os.WriteFile(pidPath, []byte(strconv.Itoa(os.Getpid())), 0o600); err != nil {
		_ = os.Remove(fifoPath)
		return fmt.Errorf("write pid file: %w", err)
	}
	return nil
}

// isInstanceLive returns true iff pidPath contains a pid whose process
// responds to signal 0 (i.e. exists). All failure modes (missing file,
// unparseable contents, dead pid) return false — meaning "no live
// owner, safe to clean up".
//
// This replaces the previous 4-level nested if-else block by inverting
// each guard to early-return false.
func isInstanceLive(pidPath string) bool {
	raw, err := os.ReadFile(pidPath)
	if err != nil {
		return false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || pid <= 0 {
		return false
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	return proc.Signal(syscall.Signal(0)) == nil
}
