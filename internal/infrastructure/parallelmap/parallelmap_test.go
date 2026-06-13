package parallelmap

import (
	"sort"
	"sync/atomic"
	"testing"
)

func TestRun_SquaresInts(t *testing.T) {
	in := []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}
	got := Run(in, 4, func(n int) int { return n * n })
	sort.Ints(got)
	want := []int{1, 4, 9, 16, 25, 36, 49, 64, 81, 100}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("position %d: got %d, want %d", i, got[i], want[i])
		}
	}
}

func TestRun_EmptyJobs(t *testing.T) {
	got := Run([]int{}, 4, func(n int) int { return n })
	if len(got) != 0 {
		t.Errorf("empty jobs returned %d results, want 0", len(got))
	}
}

func TestRun_WorkersExceedsJobs(t *testing.T) {
	in := []int{1, 2}
	got := Run(in, 10, func(n int) int { return n })
	if len(got) != 2 {
		t.Errorf("got %d results, want 2", len(got))
	}
}

func TestRun_AllJobsExecuted(t *testing.T) {
	const N = 1000
	in := make([]int, N)
	for i := range in {
		in[i] = i
	}
	var count atomic.Int64
	Run(in, 8, func(n int) int {
		count.Add(1)
		return n
	})
	if got := count.Load(); got != N {
		t.Errorf("executed %d jobs, want %d", got, N)
	}
}

func TestRun_ZeroWorkers_FallsBackToOne(t *testing.T) {
	got := Run([]int{1, 2, 3}, 0, func(n int) int { return n })
	if len(got) != 3 {
		t.Errorf("got %d results, want 3", len(got))
	}
}
