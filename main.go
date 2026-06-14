package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"syscall"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/term"

	"github.com/vanillacake369/tonys-agent-telemetry/internal/composition/pipeline"
	"github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/event"
	"github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/telemetry"
	"github.com/vanillacake369/tonys-agent-telemetry/internal/presentation/tui"
)

func main() {
	exportURL := flag.String("otlp-export", os.Getenv("TAT_OTLP_EXPORT"),
		"Forward collected spans to a remote OTLP/JSON URL (e.g. http://tempo:4318/v1/traces).")
	snapshotFile := flag.String("snapshot-record", os.Getenv("TAT_SNAPSHOT_RECORD"),
		"Append every collected span to this JSONL file for later replay/debug.")
	replayFile := flag.String("replay", "",
		"Read spans from this JSONL file instead of starting live providers.")
	emitSignals := flag.Bool("emit-signals", false,
		"Extract behavioral signals from ingested spans, write JSON array to stdout, then exit (no TUI).")

	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "--version", "-v":
			fmt.Printf("tonys-agent-telemetry %s\n", resolveVersion())
			return
		case "--help", "-h":
			printUsage()
			return
		}
	}
	flag.Parse()

	cfg := pipeline.DefaultConfig()

	if *emitSignals {
		// Silence provider/library logs so stdout is pure JSON.
		log.SetOutput(io.Discard)
		os.Exit(pipeline.NewEmitSignalsWorkflow(cfg.EmitSignals, *replayFile, nil, nil, nil).Run())
	}

	// Suppress log output during TUI — stderr corrupts the alt screen.
	// Use --debug flag or TAT_DEBUG=1 to enable logging to a file.
	if os.Getenv("TAT_DEBUG") == "1" {
		f, err := os.OpenFile("/tmp/tat-debug.log", os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
		if err == nil {
			log.SetOutput(f)
			defer f.Close()
		}
	} else {
		log.SetOutput(io.Discard)
	}

	if !term.IsTerminal(os.Stdout.Fd()) {
		fmt.Fprintln(os.Stderr, "tonys-agent-telemetry: stdout is not a terminal (TUI requires a tty)")
		os.Exit(1)
	}

	if err := event.CreateFIFO(); err == nil {
		defer event.RemoveFIFO()
	}

	telCtx, telCancel := context.WithCancel(context.Background())
	defer telCancel()

	spans := pipeline.NewSpanSource(telCtx, *replayFile, nil, cfg.Source)

	fan := pipeline.NewFanOut(cfg.FanOut)
	tuiCh, exportCh, recordCh := fan.Split(telCtx, spans)

	pipeline.NewSinkRouter(*exportURL, *snapshotFile).Wire(telCtx, exportCh, recordCh)

	p := tea.NewProgram(tui.NewApp(), tea.WithAltScreen())

	batcher := pipeline.NewTUIBatcher(cfg.Batcher)
	go batcher.Run(telCtx, tuiCh, func(batch []telemetry.Span) {
		p.Send(tui.SpanBatchMsg{Spans: batch})
	})

	// SIGTERM/SIGHUP: gracefully ask Bubbletea to quit so the terminal is
	// restored cleanly (alt-screen exit + raw mode reset). Without this, a
	// kill or SSH disconnect leaves the terminal in a corrupted state.
	// SIGINT is handled internally by Bubbletea.
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(sigCh)
	go func() {
		<-sigCh
		p.Quit()
	}()

	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}
