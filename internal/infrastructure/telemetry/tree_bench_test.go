package telemetry

import (
	"strconv"
	"testing"
)

// BenchmarkBuildForests_5000Spans measures forest reconstruction on a 5000-
// span linear chain (worst case for tree traversal — every span is a parent
// of exactly one child). Locked as Phase 0 baseline in test/bench/baseline.txt;
// Phase 5.4 (trace package extraction) must not regress beyond 110%.
func BenchmarkBuildForests_5000Spans(b *testing.B) {
	spans := linearChain(5000)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = BuildForests(spans)
	}
}

// BenchmarkBuildForests_5000Spans_Branching measures forest reconstruction on
// a wide branching topology (one root, 5000 direct children). Exercises the
// children-append path rather than the chain path. Different from the linear
// chain because branching dominates list-append cost.
func BenchmarkBuildForests_5000Spans_Branching(b *testing.B) {
	spans := wideBranching(5000)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = BuildForests(spans)
	}
}

func linearChain(n int) []Span {
	out := make([]Span, n)
	for i := 0; i < n; i++ {
		parent := ""
		if i > 0 {
			parent = "s" + strconv.Itoa(i-1)
		}
		out[i] = Span{
			TraceID:      "t",
			SpanID:       "s" + strconv.Itoa(i),
			ParentSpanID: parent,
		}
	}
	return out
}

func wideBranching(n int) []Span {
	out := make([]Span, 0, n+1)
	out = append(out, Span{TraceID: "t", SpanID: "root"})
	for i := 0; i < n; i++ {
		out = append(out, Span{
			TraceID:      "t",
			SpanID:       "c" + strconv.Itoa(i),
			ParentSpanID: "root",
		})
	}
	return out
}
