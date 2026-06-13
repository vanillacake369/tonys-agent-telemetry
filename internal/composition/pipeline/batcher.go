package pipeline

import (
	"context"
	"time"

	"github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/telemetry"
)

// TUIBatcher accumulates Spans and dispatches them in batches via the
// provided sink function. The sink is the indirection that lets this
// package stay free of `internal/tui`: main.go wraps p.Send into a
// closure that wraps the slice in tui.SpanBatchMsg.
//
// Replaces main.go::runTUIBatcher.
type TUIBatcher struct {
	cfg BatcherConfig
}

// NewTUIBatcher returns a TUIBatcher with the given config. Zero
// values fall back to DefaultConfig().Batcher.
func NewTUIBatcher(cfg BatcherConfig) *TUIBatcher {
	d := DefaultConfig().Batcher
	if cfg.FlushInterval <= 0 {
		cfg.FlushInterval = d.FlushInterval
	}
	if cfg.MaxBatch <= 0 {
		cfg.MaxBatch = d.MaxBatch
	}
	return &TUIBatcher{cfg: cfg}
}

// Run drains spans from in and calls sink with batches. Returns when
// in closes or ctx is cancelled. A final flush is performed on exit.
//
// sink is called from a single goroutine; concurrency-safety of the
// receiver is the caller's responsibility (Bubble Tea's p.Send is
// safe).
func (b *TUIBatcher) Run(ctx context.Context, in <-chan telemetry.Span, sink func(spans []telemetry.Span)) {
	var batch []telemetry.Span
	flush := func() {
		if len(batch) == 0 {
			return
		}
		// Hand off a snapshot — the caller may retain it, while we
		// reuse the underlying array for the next batch.
		out := make([]telemetry.Span, len(batch))
		copy(out, batch)
		batch = batch[:0]
		sink(out)
	}
	ticker := time.NewTicker(b.cfg.FlushInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			flush()
			return
		case sp, ok := <-in:
			if !ok {
				flush()
				return
			}
			batch = append(batch, sp)
			if len(batch) >= b.cfg.MaxBatch {
				flush()
			}
		case <-ticker.C:
			flush()
		}
	}
}
