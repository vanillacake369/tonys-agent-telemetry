package pricing

import "testing"

func TestCalculate_KnownModel(t *testing.T) {
	got := CalculateDefault("claude-sonnet-4-6", 1_000_000, 1_000_000, 0, 0)
	want := 18.0 // 1M input × $3 + 1M output × $15
	if got != want {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestCalculate_UnknownModelFallsBackToSonnet(t *testing.T) {
	got := CalculateDefault("totally-made-up-model-2099", 1_000_000, 0, 0, 0)
	want := 3.0 // sonnet input rate
	if got != want {
		t.Errorf("fallback rate wrong: got %v, want %v", got, want)
	}
}

func TestCalculate_AllFourCategories(t *testing.T) {
	got := CalculateDefault("claude-opus-4-6", 100_000, 200_000, 50_000, 25_000)
	// 100k×15 + 200k×75 + 50k×1.5 + 25k×18.75 = 1.5 + 15 + 0.075 + 0.469
	want := 17.044
	if got < want-0.001 || got > want+0.001 {
		t.Errorf("got %v, want approx %v", got, want)
	}
}

func TestCalculate_ZeroTokens(t *testing.T) {
	if got := CalculateDefault("claude-opus-4-6", 0, 0, 0, 0); got != 0 {
		t.Errorf("zero tokens should produce 0 cost, got %v", got)
	}
}
