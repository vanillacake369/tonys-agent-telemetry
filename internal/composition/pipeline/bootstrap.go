package pipeline

import (
	"github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/provider/claudecode"
	"github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/provider/ollama"
	"github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/provider/otlp"
	"github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/provider/vllm"
	"github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/telemetry"
)

// ProviderBootstrap centralizes the default provider list. Both the
// TUI entry point and the --emit-signals workflow need the same set
// of providers in the same priority order (port-collision is resolved
// by registration sequence in telemetry.Registry). Owning the list in
// one place eliminates the SSoT duplication that lived in main.go's
// two provider-registration blocks.
type ProviderBootstrap struct {
	providers []telemetry.ProviderIngestor
}

// NewBootstrap returns a ProviderBootstrap that exposes exactly the given
// providers, in order. Useful when callers need to substitute a subset or
// a fake (test doubles, deterministic replays). For the canonical
// production set use DefaultBootstrap instead.
func NewBootstrap(providers ...telemetry.ProviderIngestor) *ProviderBootstrap {
	out := make([]telemetry.ProviderIngestor, len(providers))
	copy(out, providers)
	return &ProviderBootstrap{providers: out}
}

// DefaultBootstrap returns a ProviderBootstrap with the four canonical
// providers in priority order: claudecode (no port), otlp (port 4318
// if free), vllm (probe :8000), ollama (probe :11434).
//
// Replaces the duplicate four-line blocks at main.go:143-148 and
// main.go:229-238.
func DefaultBootstrap() *ProviderBootstrap {
	return &ProviderBootstrap{
		providers: []telemetry.ProviderIngestor{
			claudecode.New(),
			otlp.New(),
			vllm.New(),
			ollama.New(),
		},
	}
}

// Providers returns the ordered provider list. Returned slice is a
// copy so callers cannot mutate the bootstrap's internal state.
func (b *ProviderBootstrap) Providers() []telemetry.ProviderIngestor {
	out := make([]telemetry.ProviderIngestor, len(b.providers))
	copy(out, b.providers)
	return out
}

// Registry returns a telemetry.Registry populated with the bootstrap's
// providers, ready to call StartAll on.
func (b *ProviderBootstrap) Registry() *telemetry.Registry {
	reg := telemetry.NewRegistry()
	for _, p := range b.providers {
		reg.Register(p)
	}
	return reg
}
