package pipeline

import (
	"context"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/telemetry"
)

// TestTUIBatcher_DeliversAllSpansViaBatches preserves the original
// main.go regression: every span sent on tuiCh is dispatched to the
// sink exactly once (lossless under burst).
func TestTUIBatcher_DeliversAllSpansViaBatches(t *testing.T) {
	const N = 5_000
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	in := make(chan telemetry.Span, 1024)
	var received atomic.Int64
	sink := func(spans []telemetry.Span) {
		received.Add(int64(len(spans)))
	}

	b := NewTUIBatcher(DefaultConfig().Batcher)
	done := make(chan struct{})
	go func() { b.Run(ctx, in, sink); close(done) }()

	go func() {
		defer close(in)
		for i := 0; i < N; i++ {
			in <- telemetry.Span{SpanID: strconv.Itoa(i)}
		}
	}()

	<-done

	if got := received.Load(); got != N {
		t.Errorf("batcher delivered %d spans, want %d", got, N)
	}
}

// TestTUIBatcher_BatchesByCount verifies the max-batch ceiling fires
// during burst conditions (faster than the flush interval).
func TestTUIBatcher_BatchesByCount(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	in := make(chan telemetry.Span, 2048)
	var batchSizes []int
	var mu sync.Mutex
	sink := func(spans []telemetry.Span) {
		mu.Lock()
		batchSizes = append(batchSizes, len(spans))
		mu.Unlock()
	}

	b := NewTUIBatcher(DefaultConfig().Batcher)
	done := make(chan struct{})
	go func() { b.Run(ctx, in, sink); close(done) }()

	for i := 0; i < 1500; i++ {
		in <- telemetry.Span{SpanID: strconv.Itoa(i)}
	}
	close(in)
	<-done

	mu.Lock()
	defer mu.Unlock()
	if len(batchSizes) == 0 {
		t.Fatal("no batches dispatched")
	}
	hitCeiling := false
	for _, n := range batchSizes {
		if n == DefaultConfig().Batcher.MaxBatch {
			hitCeiling = true
		}
	}
	if !hitCeiling {
		t.Errorf("expected at least one batch of size %d; got %v",
			DefaultConfig().Batcher.MaxBatch, batchSizes)
	}
}
