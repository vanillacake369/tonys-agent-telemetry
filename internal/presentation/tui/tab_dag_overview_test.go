package tui

import (
	"fmt"
	"testing"

	"github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/telemetry"
)

// makeChainNodes returns n SpanNodes forming a parent→child chain of length n.
// node[0] is the root (ParentSpanID=""), node[i].ParentSpanID = node[i-1].SpanID.
func makeChainNodes(n int) []*telemetry.SpanNode {
	out := make([]*telemetry.SpanNode, n)
	for i := 0; i < n; i++ {
		span := telemetry.Span{
			TraceID: "T",
			SpanID:  fmt.Sprintf("s%d", i),
		}
		if i > 0 {
			span.ParentSpanID = fmt.Sprintf("s%d", i-1)
		}
		out[i] = &telemetry.SpanNode{Span: span}
	}
	return out
}

// TestBuildOverviewLines_DepthAcrossChain asserts that depths are computed
// monotonically along a parent→child chain. Verifies the depth algorithm
// independent of the O(N²) vs O(N) implementation detail.
func TestBuildOverviewLines_DepthAcrossChain(t *testing.T) {
	nodes := makeChainNodes(10)
	lines := buildOverviewLines(nodes)

	if len(lines) != 10 {
		t.Fatalf("len(lines) = %d, want 10", len(lines))
	}
	for i, l := range lines {
		if l.depth != i {
			t.Errorf("line %d: depth = %d, want %d", i, l.depth, i)
		}
		if l.spanID != fmt.Sprintf("s%d", i) {
			t.Errorf("line %d: spanID = %q, want s%d", i, l.spanID, i)
		}
	}
}

// TestBuildOverviewLines_MultiRootForest covers two disconnected roots in
// the same flat slice — each subtree's depth should reset to 0 at its root.
func TestBuildOverviewLines_MultiRootForest(t *testing.T) {
	// Tree A: a → a1 → a2.  Tree B: b → b1.
	mk := func(id, parent string) *telemetry.SpanNode {
		return &telemetry.SpanNode{Span: telemetry.Span{TraceID: "T", SpanID: id, ParentSpanID: parent}}
	}
	nodes := []*telemetry.SpanNode{
		mk("a", ""), mk("a1", "a"), mk("a2", "a1"),
		mk("b", ""), mk("b1", "b"),
	}
	lines := buildOverviewLines(nodes)
	wantDepths := []int{0, 1, 2, 0, 1}
	if len(lines) != len(wantDepths) {
		t.Fatalf("len(lines) = %d, want %d", len(lines), len(wantDepths))
	}
	for i, l := range lines {
		if l.depth != wantDepths[i] {
			t.Errorf("line %d (spanID=%q): depth = %d, want %d", i, l.spanID, l.depth, wantDepths[i])
		}
	}
}

// BenchmarkBuildOverviewLines_500NodeChain is the regression budget for the
// O(N²) → O(N) fix. On the pre-fix code this is dominated by ~125k pointer
// comparisons per call. The post-fix code should be at least 10× faster.
func BenchmarkBuildOverviewLines_500NodeChain(b *testing.B) {
	nodes := makeChainNodes(500)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = buildOverviewLines(nodes)
	}
}
