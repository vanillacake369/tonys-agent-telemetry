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

// TestFanOut_BlockMode_DeliversAllSpansToAllBranches preserves the
// original main.go regression test: lossless fan-out across TUI +
// export + record branches. Confirms that the Phase 2 refactor did
// not weaken the blocking-send invariant.
func TestFanOut_BlockMode_DeliversAllSpansToAllBranches(t *testing.T) {
	const N = 10_000
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	fan := NewFanOut(FanOutConfig{BufSize: 4096, OTLPDropPolicy: Block})
	in := make(chan telemetry.Span, 256)
	tuiCh, exportCh, recordCh := fan.Split(ctx, in)

	go func() {
		defer close(in)
		for i := 0; i < N; i++ {
			in <- telemetry.Span{TraceID: "t", SpanID: strconv.Itoa(i)}
		}
	}()

	var tuiCount, exportCount, recordCount atomic.Int64
	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		for range tuiCh {
			tuiCount.Add(1)
		}
	}()
	go func() {
		defer wg.Done()
		for range exportCh {
			exportCount.Add(1)
		}
	}()
	go func() {
		defer wg.Done()
		for range recordCh {
			recordCount.Add(1)
		}
	}()

	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatalf("consumers did not finish; got tui=%d export=%d record=%d",
			tuiCount.Load(), exportCount.Load(), recordCount.Load())
	}

	if got := tuiCount.Load(); got != N {
		t.Errorf("tui branch received %d, want %d", got, N)
	}
	if got := exportCount.Load(); got != N {
		t.Errorf("export branch received %d, want %d", got, N)
	}
	if got := recordCount.Load(); got != N {
		t.Errorf("record branch received %d, want %d", got, N)
	}
	if got := fan.DroppedExportSpans(); got != 0 {
		t.Errorf("Block mode dropped %d spans; want 0", got)
	}
}

// TestFanOut_DropMode_TUIAndSnapshotLossless verifies the OTLP-drop
// semantics added in Phase 2.2 (PHASE3_SPEC, addresses Go-audit F1).
// A stuck export consumer must NOT block the TUI or snapshot branches.
func TestFanOut_DropMode_TUIAndSnapshotLossless(t *testing.T) {
	const N = 10_000
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	fan := NewFanOut(FanOutConfig{BufSize: 64, OTLPDropPolicy: Drop})
	in := make(chan telemetry.Span, 16)
	tuiCh, exportCh, recordCh := fan.Split(ctx, in)

	go func() {
		defer close(in)
		for i := 0; i < N; i++ {
			in <- telemetry.Span{TraceID: "t", SpanID: strconv.Itoa(i)}
		}
	}()

	var tuiCount, recordCount atomic.Int64
	var wg sync.WaitGroup
	wg.Add(3)
	// TUI + snapshot drain at memory speed (lossless invariant).
	go func() {
		defer wg.Done()
		for range tuiCh {
			tuiCount.Add(1)
		}
	}()
	go func() {
		defer wg.Done()
		for range recordCh {
			recordCount.Add(1)
		}
	}()
	// Export consumer DELAYS — simulates an unreachable remote.
	go func() {
		defer wg.Done()
		for range exportCh {
			time.Sleep(time.Microsecond)
		}
	}()

	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatalf("consumers did not finish; got tui=%d record=%d dropped=%d",
			tuiCount.Load(), recordCount.Load(), fan.DroppedExportSpans())
	}

	if got := tuiCount.Load(); got != N {
		t.Errorf("TUI branch lost spans: got %d, want %d (Drop mode must preserve TUI)", got, N)
	}
	if got := recordCount.Load(); got != N {
		t.Errorf("snapshot branch lost spans: got %d, want %d (Drop mode must preserve snapshot)", got, N)
	}
	// Drop counter should be non-zero under back-pressure; exact count
	// depends on scheduling, but lossy export is the whole point.
	if got := fan.DroppedExportSpans(); got == 0 {
		t.Logf("note: 0 spans dropped despite slow export consumer; "+
			"buffer might absorb everything (BufSize=%d, N=%d)", 64, N)
	}
}

// TestFanOut_DropMode_LogsFirstAndPeriodicTotals verifies the F9 fix:
// the DroppedExportSpans counter was already there but was effectively
// invisible to operators. The fix logs the first drop + every
// dropLogInterval'th cumulative drop so a TAT_DEBUG=1 run shows
// sustained back-pressure events instead of silently losing spans.
func TestFanOut_DropMode_LogsFirstAndPeriodicTotals(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	fan := NewFanOut(FanOutConfig{BufSize: 1, OTLPDropPolicy: Drop})

	var (
		mu   sync.Mutex
		logs []string
	)
	fan.logf = func(format string, args ...any) {
		mu.Lock()
		defer mu.Unlock()
		logs = append(logs, format)
	}

	in := make(chan telemetry.Span, 16)
	tuiCh, exportCh, recordCh := fan.Split(ctx, in)

	// Drain TUI + snapshot fast; STARVE the export consumer so every
	// span beyond the buffer drops.
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for range tuiCh {
		}
	}()
	go func() {
		defer wg.Done()
		for range recordCh {
		}
	}()
	// exportCh has NO consumer → drops will start almost immediately.

	const N = int(dropLogInterval) * 2
	for i := 0; i < N; i++ {
		in <- telemetry.Span{TraceID: "t", SpanID: strconv.Itoa(i)}
	}
	close(in)
	wg.Wait()

	// drain export so the worker can exit cleanly
	for range exportCh {
	}

	mu.Lock()
	logCount := len(logs)
	mu.Unlock()

	if got := fan.DroppedExportSpans(); got < int64(dropLogInterval) {
		t.Fatalf("DroppedExportSpans = %d, want >= %d (test starves export consumer)", got, dropLogInterval)
	}
	// Expect at minimum: first-drop log (n=1) + one threshold log (n=1000).
	// If runtime drops > 2*interval, we'd see 3 logs. Two is the floor.
	if logCount < 2 {
		t.Errorf("expected at least 2 drop logs (first + one threshold), got %d (dropped=%d)",
			logCount, fan.DroppedExportSpans())
	}
}

// TestFanOut_CtxCancelClosesAllBranches verifies graceful shutdown.
func TestFanOut_CtxCancelClosesAllBranches(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	fan := NewFanOut(FanOutConfig{BufSize: 8, OTLPDropPolicy: Block})
	in := make(chan telemetry.Span)
	tuiCh, exportCh, recordCh := fan.Split(ctx, in)

	cancel() // No producer; should propagate via ctx.

	deadline := time.After(500 * time.Millisecond)
	channels := []<-chan telemetry.Span{tuiCh, exportCh, recordCh}
	for i, ch := range channels {
		select {
		case _, ok := <-ch:
			if ok {
				t.Errorf("branch %d delivered an unexpected span", i)
			}
		case <-deadline:
			t.Fatalf("branch %d did not close within 500ms of cancel", i)
		}
	}
}

// BenchmarkSplitChannel_72kSpans is the Phase 0 baseline benchmark for
// the fan-out throughput. Located here so the bench survives the
// Phase 2 main.go split. Keeps the original benchmark name so
// test/bench/baseline.txt comparisons remain valid.
func BenchmarkSplitChannel_72kSpans(b *testing.B) {
	const N = 72_000
	for i := 0; i < b.N; i++ {
		ctx, cancel := context.WithCancel(context.Background())
		fan := NewFanOut(FanOutConfig{BufSize: 4096, OTLPDropPolicy: Block})
		in := make(chan telemetry.Span, 256)
		tuiCh, exportCh, recordCh := fan.Split(ctx, in)

		var wg sync.WaitGroup
		wg.Add(3)
		go func() {
			defer wg.Done()
			for range tuiCh {
			}
		}()
		go func() {
			defer wg.Done()
			for range exportCh {
			}
		}()
		go func() {
			defer wg.Done()
			for range recordCh {
			}
		}()

		for j := 0; j < N; j++ {
			in <- telemetry.Span{TraceID: "t", SpanID: strconv.Itoa(j)}
		}
		close(in)
		wg.Wait()
		cancel()
	}
}
