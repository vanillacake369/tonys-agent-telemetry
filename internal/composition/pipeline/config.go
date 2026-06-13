// Package pipeline holds the controller-helper layer that wires the
// telemetry pipeline: provider ingest → fan-out → TUI batching / OTLP
// export / snapshot record / signal extraction. main.go composes these
// types instead of inlining the business policy that used to live there.
//
// Boundary: pipeline imports only shared-kernel packages (telemetry,
// event, provider/*, sink/*, snapshot, signal, skill). It MUST NOT
// import any domain package or internal/tui — enforced by
// test/archtest/dependency_test.go.
package pipeline

import "time"

// Config aggregates every tunable knob the pipeline exposes. main.go
// builds one Config from CLI flags + env vars and threads it through
// the constructors below. Defaults match the historical main.go values
// so behaviour is preserved across the Phase 2 extraction.
type Config struct {
	Source      SourceConfig
	FanOut      FanOutConfig
	Batcher     BatcherConfig
	EmitSignals EmitSignalsConfig
}

// SourceConfig tunes the upstream Span channel that feeds FanOut.
type SourceConfig struct {
	// BufSize is the capacity of the channel that providers write into.
	// Defaults to 256 — large enough to absorb a few hundred microseconds
	// of dispatcher hiccup without making providers block, small enough
	// not to mask back-pressure for the duration of an interactive
	// rebuffer. Independent of FanOut.BufSize because the upstream is a
	// 1-producer-per-provider channel while downstream is 3-way fan-out.
	BufSize int
}

// FanOutConfig tunes the per-branch buffer and drop policy of FanOut.
type FanOutConfig struct {
	// BufSize is the per-branch channel capacity. Defaults to 4096 —
	// the value that survived the 72k-span backfill smoke test in the
	// original main.go. Smaller buffers cause sustained back-pressure;
	// larger buffers raise the memory ceiling for no reliability gain.
	BufSize int

	// OTLPDropPolicy controls what happens when the OTLP export branch
	// is back-pressured (its consumer is slow or unreachable). Two
	// modes:
	//
	//   Block — block all branches until OTLP catches up (legacy
	//           behaviour preserved across the Phase 2 split).
	//   Drop  — drop the span on the OTLP branch only and increment
	//           DroppedExportSpans counter; TUI + snapshot branches
	//           remain lossless.
	//
	// The Go audit (PHASE3_SPEC §1, finding F1) recommends Drop so a
	// stuck remote OTLP endpoint cannot freeze the TUI. The contract
	// test pins lossless TUI+snapshot regardless of mode.
	OTLPDropPolicy DropPolicy
}

// BatcherConfig tunes the cadence at which spans are dispatched to the
// Bubble Tea program as SpanBatchMsg events.
type BatcherConfig struct {
	// FlushInterval is the maximum delay between dispatches. Defaults to
	// 100ms — short enough to feel live, long enough to avoid flooding
	// Bubble Tea's internal message queue during backfill.
	FlushInterval time.Duration

	// MaxBatch is the size at which a batch is dispatched even before
	// FlushInterval elapses. Defaults to 512 — survives the 72k-span
	// burst without saturating the queue.
	MaxBatch int
}

// EmitSignalsConfig tunes the --emit-signals headless workflow.
type EmitSignalsConfig struct {
	// LiveWindow is how long the ingest window stays open in live
	// (non-replay) mode before signals are extracted. Defaults to 5s.
	LiveWindow time.Duration

	// BufSize is the span channel capacity for the headless workflow.
	// Larger than FanOutConfig.BufSize because there is no consumer
	// throttling — all spans accumulate before extraction.
	BufSize int
}

// DropPolicy enumerates how FanOut handles back-pressure on a branch.
type DropPolicy int

const (
	// Block stalls the upstream until the branch can accept the span.
	Block DropPolicy = iota
	// Drop discards the span on this branch and increments a counter.
	Drop
)

// DefaultConfig returns a Config with the historically-used values.
// All call sites that previously hard-coded these literals now read
// them through this single entry point.
func DefaultConfig() Config {
	return Config{
		Source: SourceConfig{
			BufSize: 256,
		},
		FanOut: FanOutConfig{
			BufSize:        4096,
			OTLPDropPolicy: Drop,
		},
		Batcher: BatcherConfig{
			FlushInterval: 100 * time.Millisecond,
			MaxBatch:      512,
		},
		EmitSignals: EmitSignalsConfig{
			LiveWindow: 5 * time.Second,
			BufSize:    4096,
		},
	}
}
