package tui

import (
	"testing"

	"github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/telemetry"
)

// TestDAGTab_GraphModeSeesNewSpansForActiveTrace probes whether the graph
// view stays fresh when new spans arrive for the trace the user is
// currently inspecting.
//
// Reproduction: drill into trace t1 (graph mode), then a SpanBatchMsg
// brings additional spans for t1. The user expects to see the new
// branches without having to escape and re-enter the trace.
//
// If d.flatNodes is not refreshed after rebuildTraces, the View() call
// renders a stale snapshot — the new span exists in d.spans (visible in
// the traces list span count) but is invisible in the active graph.
func TestDAGTab_GraphModeSeesNewSpansForActiveTrace(t *testing.T) {
	d := newDAGWith(t,
		telemetry.Span{TraceID: "t1", SpanID: "a", System: "anthropic"},
		telemetry.Span{TraceID: "t1", SpanID: "b", ParentSpanID: "a"},
	)

	// Drill into t1 (graph mode). Pre-condition: flatNodes captures 2 nodes.
	tab, _ := d.Update(keyMsg("enter"))
	d = tab.(*DAGTab)
	if d.mode != dagViewGraph || d.activeTrace != "t1" {
		t.Fatalf("setup: mode=%d activeTrace=%q, want graph/t1", d.mode, d.activeTrace)
	}
	if got := len(d.flatNodes); got != 2 {
		t.Fatalf("setup: flatNodes=%d, want 2", got)
	}

	// Live ingest: a new child of b arrives via SpanBatchMsg while the
	// user is still viewing the graph.
	tab, _ = d.Update(SpanBatchMsg{Spans: []telemetry.Span{
		{TraceID: "t1", SpanID: "c", ParentSpanID: "b", System: "anthropic"},
	}})
	d = tab.(*DAGTab)

	// The raw span store grew (confirming the message was processed).
	if got := len(d.spans); got != 3 {
		t.Fatalf("post-ingest: d.spans=%d, want 3", got)
	}

	// The freshness question: does the graph view's flatNodes reflect c?
	// If this assertion fails, View() will render a stale 2-node graph
	// even though the trace list (header / span count) shows 3 spans.
	if got := len(d.flatNodes); got != 3 {
		t.Errorf("freshness bug: flatNodes=%d after live span arrival, want 3 "+
			"(graph mode shows stale snapshot until user navigates)", got)
	}
}
