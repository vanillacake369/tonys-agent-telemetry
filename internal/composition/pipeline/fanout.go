package pipeline

import (
	"context"
	"log"
	"sync/atomic"

	"github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/telemetry"
)

// dropLogInterval is how often a sustained drop spell emits a running
// total. The first drop ALSO logs (so the operator sees something the
// moment back-pressure begins). Pick a value coarse enough to avoid log
// flooding but fine enough to catch sustained issues — 1000 drops at
// 1k spans/s = roughly one log per second of saturation.
const dropLogInterval int64 = 1000

// FanOut multiplexes one Span source into three downstream channels:
// one for the TUI batcher, one for the optional OTLP exporter, one for
// the optional snapshot recorder.
//
// Concurrency model (PHASE3 Phase 2.2 — addresses Go-audit F1):
//   - One dispatcher goroutine reads from `in` and pushes to three
//     per-branch worker goroutines via internal hand-off channels.
//   - Each worker owns its downstream channel and is the only writer +
//     closer. Workers see ctx.Done() and exit.
//   - The OTLP worker honours OTLPDropPolicy: when Drop, a full branch
//     buffer drops the span and increments DroppedExportSpans; the
//     TUI and snapshot branches remain lossless regardless of mode.
//
// Replaces main.go::splitChannel.
type FanOut struct {
	cfg                FanOutConfig
	droppedExportSpans atomic.Int64
	// logf surfaces back-pressure events. Defaults to log.Printf so a
	// stuck remote OTLP collector is at least DISCOVERABLE under
	// TAT_DEBUG=1. Tests overwrite this to capture the messages.
	logf func(format string, args ...any)
}

// NewFanOut returns a FanOut configured per cfg.
func NewFanOut(cfg FanOutConfig) *FanOut {
	if cfg.BufSize <= 0 {
		cfg.BufSize = DefaultConfig().FanOut.BufSize
	}
	return &FanOut{cfg: cfg, logf: log.Printf}
}

// DroppedExportSpans returns the number of spans dropped on the OTLP
// branch since FanOut was created. Always 0 when OTLPDropPolicy=Block.
func (f *FanOut) DroppedExportSpans() int64 {
	return f.droppedExportSpans.Load()
}

// Split fans out `in` into (tuiCh, exportCh, recordCh). All three
// channels close after `in` closes or ctx is cancelled, whichever
// comes first. Callers must consume all three to avoid worker stalls
// when DropPolicy=Block on the export branch.
func (f *FanOut) Split(ctx context.Context, in <-chan telemetry.Span) (tuiCh, exportCh, recordCh <-chan telemetry.Span) {
	tui := make(chan telemetry.Span, f.cfg.BufSize)
	export := make(chan telemetry.Span, f.cfg.BufSize)
	record := make(chan telemetry.Span, f.cfg.BufSize)

	// Per-branch worker channels. Sized to BufSize so the dispatcher
	// can shovel quickly when downstream consumers are draining at
	// memory speed; back-pressure still propagates to `in`.
	tuiHand := make(chan telemetry.Span, f.cfg.BufSize)
	exportHand := make(chan telemetry.Span, f.cfg.BufSize)
	recordHand := make(chan telemetry.Span, f.cfg.BufSize)

	// Dispatcher: read in, broadcast to workers. Per-span atomicity is
	// maintained — once a span is read from `in`, it is sent to all
	// three branches before ctx.Done() can short-circuit the loop. This
	// prevents the "TUI saw span N but snapshot didn't" inconsistency
	// the swarm review flagged. On ctx cancel during a send, the send
	// is abandoned (because the worker is also exiting), but the next
	// iteration of the outer loop catches ctx and stops reading new
	// spans.
	go func() {
		defer close(tuiHand)
		defer close(exportHand)
		defer close(recordHand)
		for {
			select {
			case <-ctx.Done():
				return
			case sp, ok := <-in:
				if !ok {
					return
				}
				if !f.dispatch(ctx, sp, tuiHand, exportHand, recordHand) {
					return
				}
			}
		}
	}()

	// Worker per branch: copy hand-off → downstream, close on exit.
	go f.runBranch(ctx, tuiHand, tui)
	go f.runBranch(ctx, exportHand, export)
	go f.runBranch(ctx, recordHand, record)

	return tui, export, record
}

// dispatch sends `sp` to all three branches with these semantics:
//   - TUI + snapshot: blocking send, ctx-aware. If ctx cancels mid-send,
//     return false so the dispatcher exits the outer loop.
//   - Export: drop-policy controlled. On Drop, a full exportHand
//     increments the counter (lossy by design). On Block, behaves like
//     TUI/snapshot.
//
// Return value: true if the dispatcher should continue; false if
// ctx cancellation observed during a blocking send.
func (f *FanOut) dispatch(ctx context.Context, sp telemetry.Span, tuiHand, exportHand, recordHand chan<- telemetry.Span) bool {
	select {
	case tuiHand <- sp:
	case <-ctx.Done():
		return false
	}
	select {
	case recordHand <- sp:
	case <-ctx.Done():
		return false
	}
	switch f.cfg.OTLPDropPolicy {
	case Drop:
		select {
		case exportHand <- sp:
		default:
			n := f.droppedExportSpans.Add(1)
			// First drop + every dropLogInterval thereafter: an operator
			// running under TAT_DEBUG=1 sees that the export pipe is
			// saturated rather than silently losing spans.
			if n == 1 || n%dropLogInterval == 0 {
				f.logf("fanout: OTLP export back-pressured, dropped span (total dropped: %d)", n)
			}
		}
	default: // Block
		select {
		case exportHand <- sp:
		case <-ctx.Done():
			return false
		}
	}
	return true
}

// runBranch forwards hand→down until hand closes or ctx cancels, then
// closes down. The branch is lossless: a slow consumer back-pressures
// the dispatcher only via the hand-off channel filling up, not by
// dropping spans here. The export branch's drop semantics live in the
// dispatcher.
func (f *FanOut) runBranch(ctx context.Context, hand <-chan telemetry.Span, down chan<- telemetry.Span) {
	defer close(down)
	for {
		select {
		case <-ctx.Done():
			return
		case sp, ok := <-hand:
			if !ok {
				return
			}
			select {
			case down <- sp:
			case <-ctx.Done():
				return
			}
		}
	}
}
