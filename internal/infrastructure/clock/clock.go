// Package clock provides a `time.Now()` abstraction for deterministic
// testing of time-sensitive code. PHASE3 Phase 4 introduces this kernel;
// Phase 5 (domain extraction) and Phase 6 (TUI shell cleanup) migrate
// existing time.Now() call sites to the Clock interface.
//
// Adoption strategy:
//   - Domain function signatures gain `clk Clock` parameter when they
//     extract into their new home package.
//   - main.go and pipeline.* pass `clock.Real{}` at the top of the call
//     graph.
//   - Tests pass `clock.Fixed{T: ...}` or `clock.Manual{}` for full
//     determinism.
//
// Both `Real` and `Fixed`/`Manual` are zero-value-friendly so a missing
// Clock parameter cannot crash a caller — `var c Clock = Real{}` works.
package clock

import (
	"sync"
	"time"
)

// Clock is the abstraction. Now must be safe for concurrent calls.
type Clock interface {
	Now() time.Time
}

// Real returns the wall clock. Use this in production code paths.
type Real struct{}

// Now returns the system time.
func (Real) Now() time.Time { return time.Now() }

// Compile-time satisfaction proofs — Real / Fixed / Manual all satisfy
// the Clock contract. Documented in ARCHITECTURE.md §2.
var (
	_ Clock = Real{}
	_ Clock = Fixed{}
	_ Clock = (*Manual)(nil)
)

// Fixed always returns the same instant. Use in tests that assert on
// deterministic timestamps.
type Fixed struct {
	T time.Time
}

// Now returns the configured fixed instant.
func (f Fixed) Now() time.Time { return f.T }

// Manual returns a clock the test controls. Initial time is set via
// NewManual; tests advance by calling Advance.
type Manual struct {
	mu sync.Mutex
	t  time.Time
}

// NewManual returns a clock starting at t.
func NewManual(t time.Time) *Manual {
	return &Manual{t: t}
}

// Now returns the current manual time.
func (m *Manual) Now() time.Time {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.t
}

// Advance moves the clock forward by d. Negative values move backward.
func (m *Manual) Advance(d time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.t = m.t.Add(d)
}

// Set jumps the clock to t exactly.
func (m *Manual) Set(t time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.t = t
}
