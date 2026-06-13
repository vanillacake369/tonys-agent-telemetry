package event

import (
	"bufio"
	"context"
	"os"
)

// FIFOReader streams Events from a named pipe. Reconnects on writer
// EOF, exits cleanly on ctx cancellation. The fat goroutine that
// previously lived in fifo.go has been split: open + scan + ctx-guard
// each live in their own helper.
type FIFOReader struct {
	path string
}

// NewFIFOReader returns a reader for the given FIFO path. Use
// DefaultFIFOPath for the canonical TUI pipe.
func NewFIFOReader(path string) *FIFOReader { return &FIFOReader{path: path} }

// Run returns a channel emitting Events from the FIFO. The channel is
// closed when ctx is cancelled (or when openWithCtx returns an
// unrecoverable error — typically the FIFO was removed underneath
// the reader).
func (r *FIFOReader) Run(ctx context.Context) <-chan Event {
	ch := make(chan Event, 16)
	go func() {
		defer close(ch)
		for ctx.Err() == nil {
			f, err := openWithCtx(ctx, r.path)
			if err != nil {
				return // FIFO gone or ctx cancelled mid-open
			}
			scanLines(ctx, f, ch)
			_ = f.Close()
			// EOF → loop and reopen (writer reconnect cycle).
		}
	}()
	return ch
}

// openResult carries the outcome of an asynchronous os.Open. The pair is
// shipped over a buffered channel so the opener goroutine can exit even
// when its caller has already returned via ctx.Done.
type openResult struct {
	f   *os.File
	err error
}

// openWithCtx opens the FIFO for reading. Because os.Open on a FIFO
// blocks until a writer attaches, the syscall is delegated to a
// short-lived goroutine with a buffered result channel so ctx
// cancellation can return the caller immediately.
//
// Lifecycle contract: on ctx cancel, the inner os.Open goroutine
// continues to block until either (a) a writer attaches — at which
// point the goroutine receives the *os.File and sends to the buffered
// channel, or (b) the FIFO is unlink()ed via RemoveFIFO, which causes
// os.Open to return an error. In case (a), if the os.Open completed
// nearly simultaneously with ctx.Done, the select's pseudo-random
// choice may pick ctx.Done — leaving the *os.File orphaned in the
// buffered channel. waitForOpen drains that case so the fd is closed
// immediately rather than waiting for the GC finalizer (which may not
// fire in time during SIGTERM / reconnect storms).
// Callers MUST still ensure RemoveFIFO is called on shutdown so
// abandoned os.Open syscalls on missing writers can unblock.
func openWithCtx(ctx context.Context, path string) (*os.File, error) {
	done := make(chan openResult, 1) // buffered so the inner goroutine never leaks via send
	go func() {
		f, err := os.Open(path)
		done <- openResult{f, err}
	}()
	return waitForOpen(ctx, done)
}

// waitForOpen selects between ctx cancellation and the buffered result
// channel populated by an opener goroutine. On ctx.Done, any *os.File
// that already arrived is closed via a non-blocking drain so it does
// not leak. Extracted from openWithCtx so the drain behaviour can be
// tested deterministically without racing against os.Open scheduling.
//
// The pre-select ctx.Err() check is deliberate: if the caller is
// already cancelled when we're called, a Go select with both channels
// ready picks pseudo-randomly — meaning the caller could receive a
// valid *os.File they never asked for. The pre-check forces the
// "caller already gave up" case onto the drain path every time.
func waitForOpen(ctx context.Context, done <-chan openResult) (*os.File, error) {
	if err := ctx.Err(); err != nil {
		drainOpenResult(done)
		return nil, err
	}
	select {
	case <-ctx.Done():
		drainOpenResult(done)
		return nil, ctx.Err()
	case res := <-done:
		return res.f, res.err
	}
}

// drainOpenResult performs a non-blocking read from done; if a result
// is present, the *os.File (if any) is closed so the fd is reclaimed.
// Used by waitForOpen on the ctx.Done path to plug the leak window
// where os.Open and ctx cancellation race.
func drainOpenResult(done <-chan openResult) {
	select {
	case res := <-done:
		if res.f != nil {
			_ = res.f.Close()
		}
	default:
	}
}

// scanLines reads parsed Events from f until EOF or ctx cancellation.
// Malformed lines are silently skipped (consistent with the legacy
// behaviour preserved by fifo_test.go).
func scanLines(ctx context.Context, f *os.File, out chan<- Event) {
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		if ctx.Err() != nil {
			return
		}
		ev, err := parseLine(scanner.Text())
		if err != nil {
			continue
		}
		select {
		case out <- ev:
		case <-ctx.Done():
			return
		}
	}
}

// ReadFIFO returns a channel that emits Events read from the FIFO at
// DefaultFIFOPath. Compatibility shim for callers that have not yet
// switched to NewFIFOReader.Run.
func ReadFIFO(ctx context.Context) <-chan Event {
	return NewFIFOReader(DefaultFIFOPath).Run(ctx)
}

// readFIFOFromPath is the internal helper used by tests to inject an
// explicit path. Same semantics as ReadFIFO.
func readFIFOFromPath(ctx context.Context, fifoPath string) <-chan Event {
	return NewFIFOReader(fifoPath).Run(ctx)
}
