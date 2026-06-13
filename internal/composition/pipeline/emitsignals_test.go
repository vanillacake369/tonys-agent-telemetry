package pipeline

import (
	"testing"

	"github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/telemetry"
)

// TestDrainSpansChannel_PreservesOrderAndCount drains a producer of N
// spans and verifies every span is delivered in producer order.
func TestDrainSpansChannel_PreservesOrderAndCount(t *testing.T) {
	const n = 1000
	src := make([]telemetry.Span, n)
	for i := range src {
		src[i] = telemetry.Span{SpanID: itoaSpan(i)}
	}

	ch := make(chan telemetry.Span, 16)
	go func() {
		for _, sp := range src {
			ch <- sp
		}
		close(ch)
	}()

	out := drainSpansChannel(ch, 0)
	if len(out) != n {
		t.Fatalf("len(out) = %d, want %d", len(out), n)
	}
	for i, sp := range out {
		if sp.SpanID != itoaSpan(i) {
			t.Fatalf("out[%d].SpanID = %q, want %q", i, sp.SpanID, itoaSpan(i))
		}
	}
}

// TestDrainSpansChannel_HintIsAdvisory verifies that a hint smaller than
// the actual stream size still produces a complete result (capacity grows
// via append). This guards against a bug where the hint is misused as a
// cap on the result.
func TestDrainSpansChannel_HintIsAdvisory(t *testing.T) {
	src := make([]telemetry.Span, 100)
	for i := range src {
		src[i] = telemetry.Span{SpanID: itoaSpan(i)}
	}
	ch := make(chan telemetry.Span, 4)
	go func() {
		for _, sp := range src {
			ch <- sp
		}
		close(ch)
	}()
	out := drainSpansChannel(ch, 10) // hint << actual
	if len(out) != 100 {
		t.Fatalf("len(out) = %d, want 100 (hint must not cap the result)", len(out))
	}
}

func benchmarkDrainSpansChannel(b *testing.B, n, hint int) {
	src := make([]telemetry.Span, n)
	for i := range src {
		src[i] = telemetry.Span{SpanID: itoaSpan(i)}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ch := make(chan telemetry.Span, 256)
		go func() {
			for _, sp := range src {
				ch <- sp
			}
			close(ch)
		}()
		_ = drainSpansChannel(ch, hint)
	}
}

// BenchmarkDrainSpansChannel_NoHint_10k models the pre-fix behaviour: the
// drain slice grows from zero, paying ~log2(N) reallocation+copy passes.
func BenchmarkDrainSpansChannel_NoHint_10k(b *testing.B) {
	benchmarkDrainSpansChannel(b, 10000, 0)
}

// BenchmarkDrainSpansChannel_WithHint_10k models the post-fix behaviour:
// passing the expected upper bound as capHint reduces growth allocations
// to a single slice header.
func BenchmarkDrainSpansChannel_WithHint_10k(b *testing.B) {
	benchmarkDrainSpansChannel(b, 10000, 10000)
}

// itoaSpan is a tiny int→string helper kept here so the test stays
// dependency-free.
func itoaSpan(n int) string {
	if n == 0 {
		return "s0"
	}
	digits := make([]byte, 0, 8)
	for n > 0 {
		digits = append(digits, byte('0'+n%10))
		n /= 10
	}
	for i, j := 0, len(digits)-1; i < j; i, j = i+1, j-1 {
		digits[i], digits[j] = digits[j], digits[i]
	}
	return "s" + string(digits)
}
