package pipeline

import (
	"context"
	"log"

	sinkotlp "github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/sink/otlp"
	"github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/snapshot"
	"github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/telemetry"
)

// SinkRouter wires the optional export + record branches that come out
// of FanOut.Split. When no export URL or snapshot file is configured
// for a branch, SinkRouter installs a drain goroutine so FanOut's
// blocking sends do not stall.
//
// Replaces the three `go func() { for range ch {} }()` blocks in
// main.go:160-183 with a single typed entry point.
type SinkRouter struct {
	exportURL    string
	snapshotPath string
}

// NewSinkRouter constructs a router with the user-supplied flag/env
// values. Empty strings mean "no sink wired; drain only".
func NewSinkRouter(exportURL, snapshotPath string) *SinkRouter {
	return &SinkRouter{exportURL: exportURL, snapshotPath: snapshotPath}
}

// Wire spawns the consumer goroutines for exportCh and recordCh. Each
// branch becomes either a real sink (exporter / recorder) or a drain.
// Always returns immediately; goroutines run until their channels
// close.
//
// When the snapshot recorder fails to construct, the branch is drained
// and the error is logged — the original main.go behaviour. The export
// URL is not validated here (the exporter does its own error handling
// asynchronously).
func (r *SinkRouter) Wire(ctx context.Context, exportCh, recordCh <-chan telemetry.Span) {
	if r.exportURL != "" {
		exp := sinkotlp.New(r.exportURL)
		go func() { _ = exp.Run(ctx, exportCh) }()
	} else {
		go drain(exportCh)
	}

	if r.snapshotPath != "" {
		rec, err := snapshot.NewRecorder(r.snapshotPath)
		if err != nil {
			log.Printf("snapshot recorder init failed: %v", err)
			go drain(recordCh)
		} else {
			go func() { _ = rec.Run(ctx, recordCh) }()
		}
	} else {
		go drain(recordCh)
	}
}

// drain is the single source of truth for "consume + discard" — was
// duplicated three times in main.go.
func drain(ch <-chan telemetry.Span) {
	for range ch {
	}
}
