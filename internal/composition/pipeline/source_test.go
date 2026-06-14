package pipeline

import (
	"context"
	"fmt"
	"log"
	"testing"
	"time"

	"github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/provider"
	"github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/telemetry"
)

// sleepThenWriteIngestor models a real provider whose Ingest goroutine
// is scheduled AFTER the registry's StartAll returns. Without a Wait()
// between StartAll and close(out) in NewSpanSource, the wrapper closes
// the output channel before the Ingest goroutine can write — every
// write then hits a closed channel and panics, swallowed by
// provider.RecoverIngest. This goroutine reproduces that race window
// deterministically by sleeping briefly before its first write.
type sleepThenWriteIngestor struct {
	id      string
	spans   int
	preWait time.Duration
}

func (i *sleepThenWriteIngestor) ProviderID() string              { return i.id }
func (i *sleepThenWriteIngestor) Detect(ctx context.Context) bool { return true }
func (i *sleepThenWriteIngestor) Ingest(ctx context.Context, out chan<- telemetry.Span) error {
	defer provider.RecoverIngest(i.id, log.Printf)()
	select {
	case <-time.After(i.preWait):
	case <-ctx.Done():
		return ctx.Err()
	}
	for k := 0; k < i.spans; k++ {
		select {
		case out <- telemetry.Span{TraceID: i.id, SpanID: fmt.Sprintf("%s-%d", i.id, k)}:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

// TestNewSpanSource_LiveMode_WaitsForIngestorsBeforeClose locks in the
// F6a fix: the wrapper goroutine must call reg.Wait() between StartAll
// and close(out). Pre-fix, StartAll returns immediately, the wrapper
// closes out, then the Ingest goroutine writes to a closed channel and
// panics — RecoverIngest swallows the panic and the consumer sees an
// empty stream.
func TestNewSpanSource_LiveMode_WaitsForIngestorsBeforeClose(t *testing.T) {
	const want = 10
	ing := &sleepThenWriteIngestor{id: "fake", spans: want, preWait: 50 * time.Millisecond}
	bs := NewBootstrap(ing)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	spansCh := NewSpanSource(ctx, "", bs, SourceConfig{BufSize: 4})

	got := 0
	deadline := time.After(2 * time.Second)
	for {
		select {
		case _, ok := <-spansCh:
			if !ok {
				if got != want {
					t.Fatalf("got %d spans, want %d (close-before-Ingest race lost writes)", got, want)
				}
				return
			}
			got++
		case <-deadline:
			t.Fatalf("timed out after %d spans (want %d)", got, want)
		}
	}
}
