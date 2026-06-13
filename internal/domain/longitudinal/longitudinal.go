// Package longitudinal is the Longitudinal Trends bounded context.
// PHASE3 Phase 5.7 introduced it as a thin façade over internal/trends
// and internal/signalstore. The TUI shell's trends_persistence flush
// scheduler lands here in Phase 6 when the TUI cleanup migrates it
// out of the presentation layer.
package longitudinal

import (
	"github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/signalstore"
	"github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/trends"
)

type (
	// Bucket is one time-bucket aggregate output.
	Bucket = trends.Bucket

	// SessionSnapshot is the persisted-per-session unit.
	SessionSnapshot = signalstore.SessionSnapshot

	// SnapshotEntry is one signal entry inside a SessionSnapshot.
	SnapshotEntry = signalstore.SnapshotEntry

	// Store is the persistence handle.
	Store = signalstore.Store
)

// Aggregate computes Buckets from a span/signal slice.
var Aggregate = trends.Aggregate

// BuildLiveSnapshots assembles in-memory snapshots for the active session.
var BuildLiveSnapshots = trends.BuildLiveSnapshots

// NewStore opens (or creates) the signal store directory.
var NewStore = signalstore.NewStore

// RoundedNow returns the current time bucketed to the persistence
// rounding interval; useful for deterministic flush windows.
var RoundedNow = trends.RoundedNow
