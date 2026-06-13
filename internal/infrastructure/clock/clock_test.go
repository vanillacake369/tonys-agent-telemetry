package clock

import (
	"testing"
	"time"
)

func TestReal_NonZero(t *testing.T) {
	r := Real{}
	if r.Now().IsZero() {
		t.Error("Real.Now() returned zero time")
	}
}

func TestFixed_AlwaysSame(t *testing.T) {
	ref := time.Date(2026, 6, 13, 12, 0, 0, 0, time.UTC)
	f := Fixed{T: ref}
	for i := 0; i < 5; i++ {
		if !f.Now().Equal(ref) {
			t.Errorf("call %d returned %v, want %v", i, f.Now(), ref)
		}
	}
}

func TestManual_AdvanceAndSet(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	m := NewManual(start)
	if !m.Now().Equal(start) {
		t.Errorf("start: got %v, want %v", m.Now(), start)
	}
	m.Advance(time.Hour)
	if got, want := m.Now(), start.Add(time.Hour); !got.Equal(want) {
		t.Errorf("after advance: got %v, want %v", got, want)
	}
	m.Set(time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC))
	if m.Now().Year() != 2027 {
		t.Errorf("after set: got year %d, want 2027", m.Now().Year())
	}
}
