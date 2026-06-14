package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"

	internalsignal "github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/signal"
	"github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/skill"
	"github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/telemetry"
)

// drainSpansChannel reads every span on ch and returns them as a slice.
// capHint pre-allocates the result so large replays don't pay log₂(N)
// growth-reallocation passes. The hint is advisory: a smaller hint is
// still correct (append grows on demand) and a larger hint just trades
// memory for speed.
func drainSpansChannel(ch <-chan telemetry.Span, capHint int) []telemetry.Span {
	if capHint < 0 {
		capHint = 0
	}
	out := make([]telemetry.Span, 0, capHint)
	for sp := range ch {
		out = append(out, sp)
	}
	return out
}

// EmitSignalsWorkflow encapsulates the --emit-signals headless run:
// ingest spans (replay file or live providers for a brief window),
// build the forest, scan local skills, extract signals, encode as JSON
// to a writer.
//
// Replaces main.go::runEmitSignals.
type EmitSignalsWorkflow struct {
	cfg        EmitSignalsConfig
	replayFile string
	bootstrap  *ProviderBootstrap
	out        io.Writer
	errOut     io.Writer
}

// NewEmitSignalsWorkflow constructs a workflow. Pass replayFile="" to
// run in live mode. bootstrap=nil falls back to DefaultBootstrap().
// out defaults to os.Stdout; errOut defaults to os.Stderr.
func NewEmitSignalsWorkflow(cfg EmitSignalsConfig, replayFile string, bootstrap *ProviderBootstrap, out, errOut io.Writer) *EmitSignalsWorkflow {
	d := DefaultConfig().EmitSignals
	if cfg.LiveWindow <= 0 {
		cfg.LiveWindow = d.LiveWindow
	}
	if cfg.BufSize <= 0 {
		cfg.BufSize = d.BufSize
	}
	if bootstrap == nil {
		bootstrap = DefaultBootstrap()
	}
	if out == nil {
		out = os.Stdout
	}
	if errOut == nil {
		errOut = os.Stderr
	}
	return &EmitSignalsWorkflow{cfg: cfg, replayFile: replayFile, bootstrap: bootstrap, out: out, errOut: errOut}
}

// Run executes the workflow synchronously and returns an exit code
// (0 success, 1 on JSON encode error). Callers in main() pass the
// return value to os.Exit; callers in tests can assert on it.
//
// Note: this function does NOT touch the process-global logger. The
// caller is responsible for silencing log output before invocation if
// JSON-on-stdout cleanliness matters (main.go does this).
func (w *EmitSignalsWorkflow) Run() int {
	ingestCtx, ingestCancel := context.WithCancel(context.Background())
	defer ingestCancel()

	// Live mode applies a time-bounded ctx so providers don't run
	// forever; replay paths exhaust naturally and ignore the cap.
	sourceCtx := ingestCtx
	if w.replayFile == "" {
		var timeoutCancel context.CancelFunc
		sourceCtx, timeoutCancel = context.WithTimeout(ingestCtx, w.cfg.LiveWindow)
		defer timeoutCancel()
	}
	spansCh := NewSpanSource(sourceCtx, w.replayFile, w.bootstrap, SourceConfig{BufSize: w.cfg.BufSize})

	allSpans := drainSpansChannel(spansCh, w.cfg.BufSize)

	forest := telemetry.BuildForests(allSpans)

	opts := internalsignal.DefaultExtractOpts()
	if localSkills, err := skill.ScanLocal(); err == nil {
		names := make([]string, 0, len(localSkills))
		for _, s := range localSkills {
			names = append(names, s.Name)
		}
		opts.InstalledSkills = names
	}

	signals := internalsignal.Extract(forest, opts)
	if signals == nil {
		signals = []internalsignal.Signal{}
	}

	enc := json.NewEncoder(w.out)
	enc.SetIndent("", "  ")
	if err := enc.Encode(signals); err != nil {
		_, _ = fmt.Fprintf(w.errOut, "tonys-agent-telemetry: --emit-signals encode error: %v\n", err)
		return 1
	}
	return 0
}
