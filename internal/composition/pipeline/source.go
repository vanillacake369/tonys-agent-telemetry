package pipeline

import (
	"context"

	"github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/snapshot"
	"github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/telemetry"
)

// NewSpanSource is the single source of truth for "where do spans come
// from": either a replay file (snapshot.Player) or a live provider
// bootstrap (telemetry.Registry). The returned channel is closed when
// the source is exhausted (replay) or ctx is cancelled (both paths).
//
// Both main.go's TUI entry and EmitSignalsWorkflow.Run go through this
// function; the construction policy is owned in exactly one place.
//
// bootstrap may be nil — falls back to DefaultBootstrap(). cfg.BufSize
// <= 0 falls back to DefaultConfig().Source.BufSize.
func NewSpanSource(ctx context.Context, replayFile string, bootstrap *ProviderBootstrap, cfg SourceConfig) <-chan telemetry.Span {
	if cfg.BufSize <= 0 {
		cfg.BufSize = DefaultConfig().Source.BufSize
	}
	out := make(chan telemetry.Span, cfg.BufSize)
	if replayFile != "" {
		go func() {
			defer close(out)
			_ = snapshot.NewPlayer(replayFile).Run(ctx, out)
		}()
		return out
	}
	if bootstrap == nil {
		bootstrap = DefaultBootstrap()
	}
	reg := bootstrap.Registry()
	go func() {
		defer close(out)
		reg.StartAll(ctx, out)
	}()
	return out
}
