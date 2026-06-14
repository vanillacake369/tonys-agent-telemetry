package event

import (
	"errors"
	"fmt"
	"os"
	"syscall"
	"time"
)

// WriteToFIFO writes a hook payload to the FIFO at DefaultFIFOPath
// (the canonical TUI pipe). Returns nil immediately if the FIFO does
// not exist (TUI not running — silent no-op, matching legacy behavior).
//
// Timeout note: os.File.SetWriteDeadline is documented as effective
// only on net.Conn-backed files; on a plain *os.File it returns
// ErrUnsupported (or silently no-ops on older kernels). The timeout is
// therefore implemented via a buffered helper goroutine. The buffered
// channel (capacity 1) ensures the helper never blocks on send, so it
// always exits when the write completes — no goroutine leak even when
// the caller has timed out.
func WriteToFIFO(payload []byte, hookType HookType, timeout time.Duration) error {
	info, err := os.Stat(DefaultFIFOPath)
	if err != nil || info.Mode()&os.ModeNamedPipe == 0 {
		return nil // FIFO missing — TUI not running
	}

	// O_NONBLOCK on the open call avoids the kernel's blocking-open
	// semantics for write-only FIFOs; ENXIO means "no reader attached"
	// and is a silent no-op (legacy parity).
	f, err := os.OpenFile(DefaultFIFOPath, os.O_WRONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		if errors.Is(err, syscall.ENXIO) {
			return nil
		}
		return err
	}

	msg := fmt.Sprintf("%s\t%s\n", string(hookType), string(payload))
	return writeWithTimeout(f, msg, timeout)
}

// writeWithTimeout writes msg to f, closing f when the write returns
// or when the timeout fires (whichever comes first). The `done`
// channel is buffered so the inner goroutine never blocks on send;
// on timeout the caller leaves the helper to complete its write
// against the (eventually closed) file descriptor and exit cleanly.
func writeWithTimeout(f *os.File, msg string, timeout time.Duration) error {
	done := make(chan error, 1)
	go func() {
		_, err := f.WriteString(msg)
		done <- err
		_ = f.Close()
	}()
	select {
	case err := <-done:
		return err
	case <-time.After(timeout):
		// Force the helper out of its WriteString by closing the fd
		// from this side. The helper's send to `done` still succeeds
		// (buffered) and it returns without leaking.
		_ = f.Close()
		return fmt.Errorf("fifo write: timeout after %s", timeout)
	}
}
