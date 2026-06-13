// Package telemetry provides the live-ingest infrastructure for the
// Trace Topology bounded context: a Registry that runs registered
// ProviderIngestors writing into a shared Span channel.
//
// Span itself is a domain value object — defined canonically in
// internal/domain/trace. This file aliases the domain type so adapter
// code that historically imported "telemetry.Span" continues to
// compile; new code should import internal/domain/trace directly.
package telemetry

import "github.com/vanillacake369/tonys-agent-telemetry/internal/domain/trace"

// Span is the canonical Trace value object (defined in domain/trace).
type Span = trace.Span
