package telemetry

import (
	"context"
	"errors"
	"log"
	"sync"
)

// Registry holds a list of registered ProviderIngestors and dispatches
// detection + ingestion in registration order (which doubles as priority for
// port-collision resolution: register the more-specific detector first).
//
// Registry tracks every launched Ingest goroutine via the wg field so
// callers can Wait() on graceful shutdown — PHASE3 Phase 7 closure
// addressing the Go-audit F3 finding.
type Registry struct {
	mu       sync.RWMutex
	all      []ProviderIngestor
	detected []ProviderIngestor
	wg       sync.WaitGroup
	// logf surfaces an Ingest goroutine returning a non-cancellation
	// error. The original failure mode: a port-bind collision or other
	// unrecoverable startup error in OTLP/Ollama/vLLM exited silently
	// because StartAll did `_ = i.Ingest(...)`. Defaults to log.Printf
	// (visible under TAT_DEBUG=1); tests inject a capture closure.
	logf func(format string, args ...any)
}

// NewRegistry returns an empty Registry.
func NewRegistry() *Registry { return &Registry{logf: log.Printf} }

// Register adds an ingestor to the registry. Must be called before StartAll.
func (r *Registry) Register(i ProviderIngestor) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.all = append(r.all, i)
}

// StartAll runs Detect on every registered ingestor in registration order.
// For each one that reports detected, launches its Ingest in a tracked
// goroutine writing to out. Returns when all Detect calls have completed;
// the launched goroutines run until ctx is cancelled or their Ingest
// returns naturally.
func (r *Registry) StartAll(ctx context.Context, out chan<- Span) {
	r.mu.Lock()
	candidates := append([]ProviderIngestor(nil), r.all...)
	r.mu.Unlock()

	var detected []ProviderIngestor
	for _, ing := range candidates {
		if ing.Detect(ctx) {
			detected = append(detected, ing)
			r.wg.Add(1)
			go func(i ProviderIngestor) {
				defer r.wg.Done()
				if err := i.Ingest(ctx, out); err != nil &&
					!errors.Is(err, context.Canceled) &&
					!errors.Is(err, context.DeadlineExceeded) {
					r.logf("telemetry: provider %s ingest exited with error: %v",
						i.ProviderID(), err)
				}
			}(ing)
		}
	}

	r.mu.Lock()
	r.detected = detected
	r.mu.Unlock()
}

// Wait blocks until every Ingest goroutine launched by StartAll has
// returned. Callers that need graceful shutdown should cancel ctx first
// then Wait — typically `defer cancel(); reg.Wait()`.
func (r *Registry) Wait() {
	r.wg.Wait()
}

// Detected returns a snapshot of currently active ingestors (those for which
// Detect returned true in the most recent StartAll).
func (r *Registry) Detected() []ProviderIngestor {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append([]ProviderIngestor(nil), r.detected...)
}
