// Package longitudinal is the Longitudinal Trends bounded context.
//
// One concept: signals extracted from one session's Forest are
// persisted to disk and aggregated over time so the Trends tab can
// show "month-over-month" deltas per signal type.
//
// Public surface (consumed by tui/tab_trends):
//
//   Bucket           — one time-window aggregate (count + breakdown)
//   SessionSnapshot  — the persisted unit (one row per session × interval)
//   SnapshotEntry    — one signal entry inside a SessionSnapshot
//   Store            — persistence handle (signalstore-backed)
//   NewStore         — open or create the store directory
//   Aggregate        — collapse SessionSnapshots into Buckets
//   BuildLiveSnapshots — pre-persistence in-memory aggregation
//   RoundedNow       — deterministic flush-window timestamp
//
// Phase 5.7 status: thin façade over internal/{trends, signalstore}.
// Phase 6 will move the flush scheduler (currently in
// internal/tui/trends_persistence.go) here so the TUI shell stops
// owning persistence orchestration.
//
// Boundary: longitudinal consumes signalstore + trends only. Does
// not import the upstream signal extraction (skilladvisory does); it
// receives signals as opaque persistence entries.
package longitudinal
