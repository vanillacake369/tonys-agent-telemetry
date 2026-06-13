// Package parallelmap provides a generic bounded worker pool that
// replaces four hand-rolled copies of the same pattern (one in
// internal/data/session.go, one in internal/data/cost.go, two in
// internal/data/provider_codex.go).
//
// Usage:
//
//	results := parallelmap.Run(jobs, 4, func(j Job) Result { ... })
//
// The function preserves NO ordering — results come back as workers
// finish — matching the original ad-hoc implementations which all used
// channel-of-results drained into a slice. If you need ordering, call
// the function with index-tracking job/result types.
package parallelmap

import "sync"

// Run applies fn to every element of jobs across `workers` goroutines
// and returns the collected results. Results are unordered. Workers
// are capped at len(jobs) so small jobs slices do not spawn idle
// goroutines.
func Run[J any, R any](jobs []J, workers int, fn func(J) R) []R {
	if len(jobs) == 0 {
		return nil
	}
	if workers <= 0 {
		workers = 1
	}
	if workers > len(jobs) {
		workers = len(jobs)
	}

	jobCh := make(chan J, len(jobs))
	for _, j := range jobs {
		jobCh <- j
	}
	close(jobCh)

	resultCh := make(chan R, len(jobs))
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			for j := range jobCh {
				resultCh <- fn(j)
			}
		}()
	}
	wg.Wait()
	close(resultCh)

	out := make([]R, 0, len(jobs))
	for r := range resultCh {
		out = append(out, r)
	}
	return out
}
