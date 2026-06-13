package event

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// BenchmarkFIFO_1000Events measures end-to-end roundtrip throughput for 1000
// hook events through the named-pipe transport. Exercises createFIFO, writer,
// reader scan loop, and parseLine in the realistic configuration. Locked as
// Phase 0 baseline in test/bench/baseline.txt; Phase 3 (event package SRP
// split) must not regress beyond 110%.
//
// b.N is interpreted as the number of roundtrip batches; each batch sends
// 1000 events. Reset timer after FIFO setup so creation cost isn't billed
// against the benchmarked path.
func BenchmarkFIFO_1000Events(b *testing.B) {
	dir := b.TempDir()
	fifoPath := filepath.Join(dir, "bench.fifo")
	pidPath := filepath.Join(dir, "bench.pid")
	if err := createFIFOImpl(fifoPath, pidPath); err != nil {
		b.Fatalf("createFIFOImpl: %v", err)
	}
	defer func() {
		_ = os.Remove(fifoPath)
		_ = os.Remove(pidPath)
	}()

	const eventsPerBatch = 1000
	payload := []byte(`{"tool":"Bash","cmd":"echo ok"}`)

	b.ResetTimer()
	for batch := 0; batch < b.N; batch++ {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		ch := readFIFOFromPath(ctx, fifoPath)

		// Producer: open writer once per batch (matches typical hook usage
		// where many lines flush through a single FIFO open). Sleep briefly
		// so the reader's blocking-open completes first — O_WRONLY|O_NONBLOCK
		// returns ENXIO if no reader is attached yet.
		writerDone := make(chan error, 1)
		go func() {
			time.Sleep(50 * time.Millisecond)
			f, err := os.OpenFile(fifoPath, os.O_WRONLY|syscall.O_NONBLOCK, 0)
			if err != nil {
				writerDone <- err
				return
			}
			defer f.Close()
			for i := 0; i < eventsPerBatch; i++ {
				line := fmt.Sprintf("PostToolUse\t%s\n", string(payload))
				if _, err := f.WriteString(line); err != nil {
					writerDone <- err
					return
				}
			}
			writerDone <- nil
		}()

		// Consumer.
		got := 0
		for got < eventsPerBatch {
			select {
			case _, ok := <-ch:
				if !ok {
					b.Fatalf("channel closed at event %d", got)
				}
				got++
			case <-ctx.Done():
				b.Fatalf("timeout at event %d", got)
			}
		}
		if err := <-writerDone; err != nil {
			b.Fatalf("writer error: %v", err)
		}
		cancel()
	}
}
