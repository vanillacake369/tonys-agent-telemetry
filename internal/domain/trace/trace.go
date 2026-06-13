// Package trace is the Trace Topology bounded context.
//
// Aggregate root: Forest (map of TraceID → []*SpanNode roots). Value
// objects: Span (canonical normalized telemetry record), SpanNode
// (forest tree node).
//
// Spec contracts owned by this package:
//   - BuildForests: domain function that reconstructs the forest from
//     a Span stream
//   - BuildTrees: legacy single-root variant
//
// The Registry + ProviderIngestor interface remain in
// internal/infrastructure/telemetry as adapter-layer concerns — they
// describe HOW live span sources attach to a channel, not WHAT the
// Trace aggregate is.
package trace

// (Span lives in span.go; SpanNode + BuildForests + BuildTrees live
// in tree.go. This file is the package documentation entry point.)
