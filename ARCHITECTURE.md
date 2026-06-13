# Architecture — tonys-agent-telemetry

This document is the **single page** that maps what each package owns and which
interfaces glue them together. Read this before reading any individual file.

## 1. Layered overview

```
┌──────────────────────────────────────────────────────────────────────────┐
│  ENTRY (controller, thin)                                                │
│  main.go · version.go · usage.go                                         │
│  Owns:  flag parse → choose route (--version / --help / --emit-signals / │
│         TUI) → compose pipeline objects → tea.Program.Run                │
└──────────────────────────────────────────────────────────────────────────┘
                  │ depends on
                  ▼
┌──────────────────────────────────────────────────────────────────────────┐
│  CONTROLLER HELPERS (internal/pipeline)                                  │
│  Config · FanOut · TUIBatcher · ProviderBootstrap · SinkRouter ·         │
│  EmitSignalsWorkflow · NewSpanSource                                     │
│  Owns:  buffer sizes, fan-out policy, batch timing, drop policy,         │
│         provider-list order, replay-vs-live decision.                    │
└──────────────────────────────────────────────────────────────────────────┘
                  │ uses
                  ▼
┌──────────────────────────────────────────────────────────────────────────┐
│  DOMAIN (7 bounded contexts — each is one business concept end-to-end)   │
│                                                                          │
│  session/        — user × agent run.  Session, Turn, FileChange,        │
│                    ToolCall, DiscoverAllSessions, ParseSession*          │
│                                                                          │
│  cost/           — tokens → USD.  SessionCost, CostSummary, Calculate,   │
│                    DiscoverAllCosts, Summarize                           │
│                                                                          │
│  trace/          — Span → Forest.  Span, SpanNode, BuildForests          │
│                                                                          │
│  skilladvisory/  — DAG signals → catalog recommendation.  Signal,        │
│                    CatalogItem, Recommendation, Extract, Engine          │
│                                                                          │
│  policy/         — runtime governance.  Policy, Engine, BudgetStore,     │
│                    DenialLog                                             │
│                                                                          │
│  hookconfig/     — ~/.claude/settings.json schema.  Config, Group,       │
│                    Entry, Load                                           │
│                                                                          │
│  longitudinal/   — time-series signal aggregation.  Bucket, Store,       │
│                    Aggregate, BuildLiveSnapshots                         │
└──────────────────────────────────────────────────────────────────────────┘
                  │ built on
                  ▼
┌──────────────────────────────────────────────────────────────────────────┐
│  SHARED KERNEL (utility leaves — zero internal deps, anyone can import)  │
│  telemetry · event · pricing · clock · appconfig · parallelmap ·         │
│  textutil · platform                                                     │
└──────────────────────────────────────────────────────────────────────────┘
                  ▲
                  │ consumes
┌──────────────────────────────────────────────────────────────────────────┐
│  PROVIDERS (live ingest — write into the Span channel)                   │
│  provider/claudecode · provider/otlp · provider/vllm · provider/ollama   │
└──────────────────────────────────────────────────────────────────────────┘
                  │
                  ▼ Span via channel
┌──────────────────────────────────────────────────────────────────────────┐
│  SINKS (consume Spans for downstream effect)                             │
│  sink/otlp (forward) · snapshot (record / replay)                        │
└──────────────────────────────────────────────────────────────────────────┘

┌──────────────────────────────────────────────────────────────────────────┐
│  PRESENTATION (internal/tui)                                             │
│  Bubble Tea shell.  App + TabModel implementations.                      │
│  Reads domain types; produces strings.  Owns NO business policy.         │
└──────────────────────────────────────────────────────────────────────────┘
```

**Dependency direction** is strictly downward in this diagram. The
`test/archtest/` suite enforces it at build time — see §5.

## 2. Interface ↔ implementation map

This is the **complete** list of behavioural contracts in the codebase. Every
row lists who consumes the interface (the contract owner) and the concrete
type(s) that satisfy it (verified by `var _ Interface = (*Impl)(nil)` compile-
time assertions in the implementation files).

| Interface | Defined in | Method signatures | Implementations |
|---|---|---|---|
| `telemetry.ProviderIngestor` | `internal/telemetry/ingestor.go` | `ProviderID() string` · `Detect(ctx) bool` · `Ingest(ctx, out chan<- Span) error` | `provider/claudecode.Ingestor` · `provider/otlp.Ingestor` · `provider/vllm.Ingestor` · `provider/ollama.Ingestor` |
| `tui.TabModel` | `internal/tui/app.go` | `Init() tea.Cmd` · `Update(msg) (TabModel, tea.Cmd)` · `View() string` · `SetSize(w,h) TabModel` | `tui.SessionsTab` · `tui.SkillsTab` · `tui.CostTab` · `tui.HooksTab` · `tui.DAGTab` · `tui.ControlTab` · `tui.TrendsTab` · `tui.PlaceholderTab` |
| `tui.SpanProvider` | `internal/tui/span_provider.go` | `Spans() []telemetry.Span` | `*tui.DAGTab` (compile-time asserted) |
| `tui.SkillsView` | `internal/tui/skills_view.go` | `CatalogItems() []catalog.Item` · `LocalSkillNames() []string` | `tui.SkillsTab` (compile-time asserted, value + pointer) |
| `clock.Clock` | `internal/clock/clock.go` | `Now() time.Time` | `clock.Real` (prod) · `clock.Fixed` (test) · `clock.Manual` (test, advance-able) |
| `data.Provider` | `internal/data/provider.go` | `Name() ProviderName` · `Detect() bool` · `DiscoverSessions() []*Session` | `data.ClaudeProvider` · `data.CodexProvider` · `data.GeminiProvider` |
| `catalog.Fetcher` | `internal/catalog/fetcher.go` | `Fetch(ctx) ([]Item, error)` | `*catalog.HTTPFetcher` (compile-time asserted) |

Patterns to look for in code:

- **Consumer-side interface**: every interface above is declared by the package
  that *uses* it, not by the package that implements it. This is the Go
  idiom — the implementation file does not import the interface, it satisfies
  it structurally. (e.g. `provider/claudecode.Ingestor` does not import
  `telemetry.ProviderIngestor`; it just has the matching methods.)
- **Compile-time satisfaction proof**: implementers carry a one-line guard:
  ```go
  var _ telemetry.ProviderIngestor = (*Ingestor)(nil)
  ```
  Grep this pattern to find every guaranteed implementation.

## 3. Pipeline data flow

The Span produced by a provider takes this path:

```
provider.Ingest(ctx, out)
    │
    ▼
chan<- telemetry.Span  (cap = pipeline.Config.Source.BufSize = 256)
    │
    ▼
pipeline.FanOut.Split(ctx, in)  → dispatcher goroutine
    │
    ├──→ tuiHand    → worker → tuiCh    → pipeline.TUIBatcher.Run → tea.Program.Send(tui.SpanBatchMsg)
    ├──→ exportHand → worker → exportCh → pipeline.SinkRouter → sink/otlp.Exporter.Run (or drain)
    └──→ recordHand → worker → recordCh → pipeline.SinkRouter → snapshot.Recorder.Run (or drain)
```

**Lossless invariant**: TUI + snapshot branches are blocking sends; data
integrity > liveness.

**Drop policy**: the export branch uses `pipeline.Drop` by default — if the
remote OTLP endpoint stalls, spans are dropped on that branch only and
counted via `FanOut.DroppedExportSpans()`. TUI + snapshot remain lossless
regardless. (Verified by `TestFanOut_DropMode_TUIAndSnapshotLossless`.)

## 4. Where each role lives now (with file:line anchors)

### Controller (the thin layer)
- `main.go` — `main()` 60 LOC composition
- `version.go` — `resolveVersion()`
- `usage.go` — `printUsage()`

### Pipeline policy (controller helpers)
- `internal/pipeline/config.go:1-100` — every tunable knob (BufSize 4096, FlushInterval 100ms, MaxBatch 512, LiveWindow 5s, OTLPDropPolicy)
- `internal/pipeline/fanout.go:1-150` — `FanOut.Split` + drop-counter
- `internal/pipeline/batcher.go:1-80` — `TUIBatcher.Run` (callback-based, no tui import)
- `internal/pipeline/bootstrap.go:1-55` — `ProviderBootstrap` (single registration site)
- `internal/pipeline/sinkrouter.go:1-65` — `SinkRouter.Wire` (drain pattern consolidated)
- `internal/pipeline/source.go:1-45` — `NewSpanSource` (replay-vs-live single decision)
- `internal/pipeline/emitsignals.go:1-100` — `EmitSignalsWorkflow.Run`

### Domain (each package is one bounded context — see `doc.go` in each)
- `internal/session/` — Session domain (currently façade over `internal/data`; 5.8 dissolves data)
- `internal/cost/` — Cost Accounting domain (façade + canonical `Calculate`)
- `internal/trace/` — Trace Topology domain (façade over `telemetry`)
- `internal/skilladvisory/` — Skill Advisory domain (groups catalog + signal + recommender + skill)
- `internal/policy/` — Policy Enforcement domain (façade over `control`)
- `internal/hookconfig/` — Hook Configuration domain (real extraction — types live here)
- `internal/longitudinal/` — Longitudinal Trends domain (façade over `trends` + `signalstore`)

### Shared kernel (zero internal deps)
- `internal/telemetry/` — `Span`, `SpanNode`, `Forest`, `BuildForests`, `Registry`, `ProviderIngestor` interface
- `internal/event/` — FIFO transport (5 files: hooktypes / fifo_lifecycle / fifo_reader / fifo_writer / wire)
- `internal/pricing/` — model rates table + `Calculate`
- `internal/clock/` — `Clock` interface + Real/Fixed/Manual impls
- `internal/appconfig/` — env-var SSoT
- `internal/parallelmap/` — generic worker pool
- `internal/textutil/` — `TruncateRunes`, `StripANSI`, `Clamp`
- `internal/platform/` — terminal / clipboard / browser

### Presentation (`internal/tui/`)
- `tui/app.go` — App + Update routing (interface-only; no concrete tab casts after Phase 6)
- `tui/tab_*.go` — one file per tab implementing `TabModel`
- Non-UI orchestration that still lives here (`AdvisorPipeline`, `ForestCache`, `TrendsPersistence`) is **legacy debt** — moves to its respective domain pkg as Phase 6 follow-up

## 5. Boundaries enforced by `test/archtest/`

| Rule | Source |
|---|---|
| Kernel packages have ZERO internal imports (except leaf-kernel exemptions) | `TestKernelPackages_HaveNoInternalImports` |
| Analytics + façade packages have explicit bounded import allowlists | `TestAnalyticsPackages_HaveBoundedImports` |
| Provider packages may only import `telemetry` (+ shared provider helpers) | `TestProviderPackages_OnlyImportTelemetry` |
| Sink packages may only import `telemetry` | `TestSinkPackages_OnlyImportTelemetry` |
| `internal/tui` cannot GROW its import set past Phase-0 snapshot | `TestTUI_DoesNotGrowItsImports` |
| Future domain packages cannot cross-import each other | `TestFutureDomainPackages_NoCrossDomainImports` |
| No internal package may import `main` | `TestNoInternalPackage_ImportsMain` |
| SSoT: no new duplicate utility functions, magic numbers, business funcs in main | `TestSSoT_*` (8 snapshots) |

A failed archtest is a refactor regression. The right fix is to revisit the
move, not relax the rule.

## 6. Conventions

- **Receiver style**: TabModel implementations use value receivers (Bubble Tea
  convention — Update returns the model). Stateful types with goroutine
  ownership (`FanOut`, `FIFOReader`, `Registry`) use pointer receivers.
- **Channel ownership**: the goroutine that creates a channel closes it. The
  pipeline package documents this contract per call site.
- **Context propagation**: `ctx` is the first parameter. Cancellation is
  honoured at every select.
- **Error handling**: domain functions return `(T, error)`. The pipeline
  layer logs and drops where appropriate (e.g. snapshot recorder init
  failure). Panics live only in tests.
- **Time**: `clock.Clock` interface for any time-sensitive logic that needs
  deterministic tests. Direct `time.Now()` is tracked by
  `TestSSoT_TimeNowDirectCalls_Snapshot` and shrinks over phases.

## 7. How to find a thing

| Question | Answer |
|---|---|
| Where is the buffer size for the span channel set? | `pipeline.Config.Source.BufSize` (and `Source.BufSize` in `pipeline/config.go`) |
| Which provider produces a Span with which fields? | Each `provider/<name>/convert.go` |
| What happens when the OTLP exporter is unreachable? | `pipeline.FanOut.dispatch` with `OTLPDropPolicy=Drop`; counter via `DroppedExportSpans()` |
| What does a Hook event look like as it crosses the FIFO? | `event/wire.go::Event` + `event/hooktypes.go` enum |
| Where is the pricing table? | `internal/pricing/pricing.go::Default()` |
| How are sessions discovered on disk? | `internal/session.DiscoverAllSessions` (currently delegates to `data.DiscoverAllSessions`) |
| How do I add a new Tab? | Implement `tui.TabModel`, add to `App.tabs` map in `NewApp` |
| How do I add a new provider? | Implement `telemetry.ProviderIngestor` + add to `pipeline.DefaultBootstrap()` |
| How do I add a new env var? | Add field to `appconfig.Config`, parse in `appconfig.Load` |
