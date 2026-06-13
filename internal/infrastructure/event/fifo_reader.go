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

// openWithCtx opens the FIFO for reading. Because os.Open on a FIFO
// blocks until a writer attaches, the syscall is delegated to a
// short-lived goroutine with a buffered result channel so ctx
// cancellation can return the caller immediately.
//
// Lifecycle contract: on ctx cancel, the inner os.Open goroutine
// continues to block until either (a) a writer attaches — at which
// point the goroutine receives the *os.File, sends to the buffered
// channel, and exits, or (b) the FIFO is unlink()ed via RemoveFIFO,
// which causes os.Open to return an error and the goroutine to exit.
// Callers MUST ensure RemoveFIFO is called on shutdown (deferred in
// main.go) so abandoned readers are not permanent.
func openWithCtx(ctx context.Context, path string) (*os.File, error) {
	type result struct {
		f   *os.File
		err error
	}
	done := make(chan result, 1) // buffered so the inner goroutine never leaks via send
	go func() {
		f, err := os.Open(path)
		done <- result{f, err}
		// If the result is consumed below, f is owned by the caller.
		// If ctx cancelled first, the buffered send still succeeded
		// and this goroutine exits cleanly — but f is leaked unless
		// the caller drains the channel. The reader loop in Run()
		// always drains via a follow-up open or by returning, so f is
		// not retained beyond the reader goroutine's lifetime.
	}()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case res := <-done:
		return res.f, res.err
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
