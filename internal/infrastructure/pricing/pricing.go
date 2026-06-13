// Package pricing is the single source of truth for LLM model pricing.
// It replaces the dual sources in `internal/data/cost.go` (ModelPricing)
// and `internal/control/policy.go` (ModelPrice), which Phase 3 audit
// flagged as an SSoT violation.
//
// Both Cost Accounting (retrospective per-session) and Policy
// Enforcement (live per-call budget) read rates from here. The package
// has no internal dependencies — it is a leaf kernel.
package pricing

// Rates is per-million-token pricing (USD) for one model. Field names
// match the GenAI semconv categories so wiring to span attributes is
// straightforward.
type Rates struct {
	InputPerM      float64
	OutputPerM     float64
	CacheReadPerM  float64
	CacheWritePerM float64
}

// Table maps model name → rates.
type Table map[string]Rates

// Default returns the canonical pricing table compiled into the binary.
// Sources:
//
//	https://docs.anthropic.com/en/docs/about-claude/models
//	https://platform.openai.com/docs/pricing
//
// Callers may override entries (e.g. from policy.toml) but the
// in-memory default starts from here.
func Default() Table {
	return Table{
		// Claude models
		"claude-opus-4-6":   {InputPerM: 15.0, OutputPerM: 75.0, CacheReadPerM: 1.5, CacheWritePerM: 18.75},
		"claude-sonnet-4-6": {InputPerM: 3.0, OutputPerM: 15.0, CacheReadPerM: 0.3, CacheWritePerM: 3.75},
		"claude-haiku-4-5":  {InputPerM: 0.8, OutputPerM: 4.0, CacheReadPerM: 0.08, CacheWritePerM: 1.0},
		// OpenAI models (Codex uses GPT-5)
		"gpt-5":   {InputPerM: 2.0, OutputPerM: 8.0, CacheReadPerM: 0.5, CacheWritePerM: 0.0},
		"gpt-4.1": {InputPerM: 2.0, OutputPerM: 8.0, CacheReadPerM: 0.5, CacheWritePerM: 0.0},
		"o3":      {InputPerM: 2.0, OutputPerM: 8.0, CacheReadPerM: 0.5, CacheWritePerM: 0.0},
		// Gemini models (no token data available, approximate)
		"gemini-2.5-pro": {InputPerM: 1.25, OutputPerM: 10.0, CacheReadPerM: 0.315, CacheWritePerM: 0.0},
	}
}

// fallbackModel is used when a model is missing from the table.
// Pricing-wise it is a "middle of the road" choice — biased to avoid
// undercharging.
const fallbackModel = "claude-sonnet-4-6"

// Calculate returns the estimated USD cost for the given token counts
// using rates from table (or fallback rates if model is missing). The
// table receiver is explicit so callers can override defaults for
// tests or policy-driven price models.
func (t Table) Calculate(model string, input, output, cacheRead, cacheWrite int) float64 {
	r, ok := t[model]
	if !ok {
		r = t[fallbackModel]
	}
	return (float64(input)*r.InputPerM +
		float64(output)*r.OutputPerM +
		float64(cacheRead)*r.CacheReadPerM +
		float64(cacheWrite)*r.CacheWritePerM) / 1_000_000
}

// CalculateDefault is a convenience for callers that want the default
// pricing table without instantiating one.
func CalculateDefault(model string, input, output, cacheRead, cacheWrite int) float64 {
	return Default().Calculate(model, input, output, cacheRead, cacheWrite)
}
