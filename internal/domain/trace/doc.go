// Package trace is the Trace Topology bounded context.
//
// One concept: a stream of Spans is reconstructed into Forests
// (parent-child trees, possibly multi-root per TraceID). The DAG tab
// reads these structures to render the chain-aware graph layout.
//
// Public surface (consumed by tui/tab_dag and tui/dag_layout):
//
//   Span, SpanNode      — value types (canonical OTel-shaped record)
//   Registry            — provider runtime container
//   ProviderIngestor    — live-ingest contract (implemented by provider/*)
//   BuildForests([]Span) map[traceID][]*SpanNode
//   BuildTrees([]Span)   map[traceID]*SpanNode    (legacy single-root)
//   NewRegistry          — empty Registry constructor
//
// Phase 5.4 status: thin façade over internal/telemetry. Phase 6
// follow-up migrates the grid-layout engine (currently in
// internal/tui/dag_layout.go) here, since its only domain dependency
// is SpanNode + Forest.
//
// Boundary: trace consumes only internal/telemetry. Domain packages
// must not flow through here in the opposite direction. Enforced by
// archtest.
package trace
