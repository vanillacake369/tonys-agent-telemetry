package trace

import "time"

// Span is the canonical, provider-agnostic telemetry record and the
// fundamental value object of the Trace Topology bounded context.
// Field names follow OpenTelemetry GenAI semantic conventions where
// stable; provider-specific or experimental data lives in Attrs so the
// struct stays stable as the spec evolves.
//
// DDD note: Span is the entity that providers normalize INTO. Every
// telemetry source (Claude Code, OTLP receiver, vLLM, Ollama) maps its
// native format into Span on the way in. The Trace Topology aggregate
// is constructed from a stream of Spans by BuildForests.
type Span struct {
	// OTel identity
	TraceID      string // groups all spans in one logical session/agent run
	SpanID       string // unique per LLM call or tool invocation
	ParentSpanID string // empty for root spans

	// OTel GenAI semconv (gen_ai.*)
	System       string // "anthropic" | "openai" | "ollama" | "vllm" | "langgraph" | ...
	Model        string // gen_ai.request.model
	InputTokens  int    // gen_ai.usage.input_tokens
	OutputTokens int    // gen_ai.usage.output_tokens

	// Timing
	StartTime time.Time
	EndTime   time.Time

	// Lifecycle
	Status string // "running" | "done" | "error"

	// Extension. Use OTel semconv keys where applicable, e.g.:
	//   "code.filepath", "vcs.ref.head.name",
	//   "gen_ai.operation.name", "gen_ai.tool.name", "error.type".
	Attrs map[string]string
}

// Duration returns EndTime.Sub(StartTime). Returns 0 for spans that
// have not completed (EndTime is zero).
func (s Span) Duration() time.Duration {
	if s.EndTime.IsZero() {
		return 0
	}
	return s.EndTime.Sub(s.StartTime)
}
