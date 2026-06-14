package event

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"
)

// TestWaitForOpen_ClosesOrphanedFileOnCtxCancel locks in the leak fix:
// when ctx is already canceled and the buffered result channel already
// holds a valid *os.File (the os.Open race window), waitForOpen MUST
// close that file via drainOpenResult rather than leak the fd.
func TestWaitForOpen_ClosesOrphanedFileOnCtxCancel(t *testing.T) {
	tmp, err := os.CreateTemp(t.TempDir(), "openrace-*.tmp")
	if err != nil {
		t.Fatalf("CreateTemp: %v", err)
	}
	if closeErr := tmp.Close(); closeErr != nil {
		t.Fatalf("close temp file: %v", closeErr)
	}

	// Re-open so we get a fresh *os.File whose Close we can observe.
	f, err := os.Open(tmp.Name())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	// Pre-populate the result channel as the inner goroutine would have,
	// then cancel ctx so the select's ctx.Done branch is the only one
	// that proceeds (drain path).
	done := make(chan openResult, 1)
	done <- openResult{f: f}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	got, err := waitForOpen(ctx, done)
	if got != nil {
		t.Errorf("returned file = %v, want nil on ctx-cancel path", got)
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}

	// The orphaned file must be closed. A second Close on an already-closed
	// file returns *os.PathError with EBADF — the cleanest observable
	// signal that the drain branch closed it for us.
	if cerr := f.Close(); cerr == nil {
		t.Errorf("file was not closed by drainOpenResult (second Close succeeded)")
	}
}

// TestDrainOpenResult_NoBlockOnEmpty asserts the drain is non-blocking
// when the channel is empty (the normal ctx-cancel-during-blocking-open
// case where os.Open never completed). If the default branch is lost in
// a future refactor, this test will hang and the runner timeout catches
// it — the in-test deadline below makes the failure mode explicit.
func TestDrainOpenResult_NoBlockOnEmpty(t *testing.T) {
	done := make(chan openResult, 1)
	doneSig := make(chan struct{})
	go func() {
		drainOpenResult(done)
		close(doneSig)
	}()
	select {
	case <-doneSig:
	case <-time.After(time.Second):
		t.Fatal("drainOpenResult blocked on empty channel — default branch missing?")
	}
}

// TestDrainOpenResult_HandlesNilFile guards against a future regression
// where an os.Open error path (f == nil, err != nil) would be incorrectly
// re-closed. drainOpenResult must skip the Close when f is nil.
func TestDrainOpenResult_HandlesNilFile(t *testing.T) {
	done := make(chan openResult, 1)
	done <- openResult{f: nil, err: errors.New("synthetic open error")}
	// Should not panic on nil-Close.
	drainOpenResult(done)
}
