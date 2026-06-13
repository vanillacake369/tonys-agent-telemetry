package telemetry

import "github.com/vanillacake369/tonys-agent-telemetry/internal/domain/trace"

// SpanNode + BuildForests + BuildTrees are domain concepts; they live
// canonically in internal/domain/trace. Aliases below preserve the
// historical telemetry.X import path during the layer transition.

type SpanNode = trace.SpanNode

var (
	BuildForests = trace.BuildForests
	BuildTrees   = trace.BuildTrees
)
