# PHASE3_SPEC — Domain-Driven Strangler Refactor

**Status:** Approved. Awaiting Phase 0 kickoff.
**Predecessor:** `PHASE2_SPEC.md`
**Strategy reference:** `PIVOT_PLAN.md` (2026Q2 v2) — Foundation hardening is now load-bearing for the recommender value layer.
**Approval cadence:** Phase-by-phase. Each phase ends with a structured review report; user reviews and signals approval before next phase starts.

---

## 0. Why this exists

Three independent expert audits (Go concurrency, DDD decomposition, SRP/SSoT) converged on the same root: **packages are split by horizontal layer (data / handler / tui / sink) instead of by business domain**. The result is:

1. `main.go` (405 LOC) is not a controller — it owns business policy: fan-out buffer sizing, batch timing, provider registration order, sink wiring, replay/live branching.
2. `internal/event/fifo.go` (204 LOC) mixes 4 responsibilities: lifecycle, reader, writer, wire parser. Contains a 66-LOC fat goroutine and a 4-level nested if-else.
3. `internal/data` (god-package) owns 3 domains: Session, Cost Accounting, and a Trace Topology leak (`DAGNode`, `ParseDAG`).
4. `internal/tui` owns 7 domains' presentation AND non-UI orchestration (`AdvisorPipeline`, `ForestCache`, `TrendsPersistence`, `session_id`).
5. 10 verified SSoT violations: duplicate `truncate`, `ClampInt` vs `clampInt` same package, dual pricing tables, dual DAG node models, `time.Now()` at 13 business sites with no clock interface, stringly-typed hook events at 7+ sites, etc.

Earlier "phase1 S2 lesson" (don't touch `internal/data`) was a symptom of this — the package can't be partially moved because 3 domains share private types. The fix is not to avoid touching it; it's to **separate the domains first**, then the moves become safe.

---

## 1. Bounded contexts (target domain model)

| # | Context | Aggregate root | Owns |
|---|---|---|---|
| 1 | Session | `Session` (sessionID, project) | Turn, FileChange, ToolCall, ParseSessionHeader, DiscoverSessions, Resume |
| 2 | Cost Accounting | `SessionCost` | ModelStats, ToolStat, ParseSessionCost, Summarize, DiscoverAllCosts |
| 3 | Trace Topology | `Forest` / `SpanNode` | Span, BuildForests, BuildTrees, ForestCache, grid layout, DAG search |
| 4 | Skill Advisory | `Recommendation` | Catalog Item, Signal, Recommender, AdvisorPipeline, local Skill registry |
| 5 | Policy Enforcement | `Policy` / `Engine` | BudgetStore, DenialLog, PreToolUse/PostToolUse decisions |
| 6 | Hook Configuration | `HooksConfig` | HookGroup, HookEntry, StatusLineConfig |
| 7 | Longitudinal Trends | `Bucket` / `SessionSnapshot` | Aggregate, Persistence, signalstore |

Shared kernel (cross-context primitives):
- `internal/telemetry.Span` (or merged into `internal/trace`)
- `internal/event` — FIFO transport
- `internal/platform` — OS adapters
- `internal/pricing` (new) — single source for model rates
- `internal/clock` (new) — Clock interface
- `internal/appconfig` (new) — env/flag resolution
- `internal/parallelmap` (new) — generic worker pool

---

## 2. Target architecture

```
internal/
├── session/
├── cost/
├── trace/                  ← absorbs telemetry/ + tui/{forest_cache,span_cap,dag_search,span_provider} + tab_dag grid layout
├── skilladvisory/
│   ├── catalog/
│   ├── signal/
│   ├── recommender/
│   ├── registry/           ← was internal/skill
│   └── pipeline.go         ← was tui/advisor_pipeline.go
├── policy/                 ← renamed from control
├── hookconfig/
├── longitudinal/
│   ├── trends/
│   ├── store/              ← was signalstore
│   └── persistence.go      ← was tui/trends_persistence.go
│
├── pipeline/               ← new "thin controller" layer
│   ├── config.go           ← BufSize, FlushInterval, MaxBatch SSoT
│   ├── fanout.go           ← splitChannel → FanOut
│   ├── batcher.go          ← runTUIBatcher → TUIBatcher
│   ├── bootstrap.go        ← ProviderBootstrap (unified provider list)
│   ├── emitsignals.go      ← runEmitSignals → workflow
│   └── sinkrouter.go       ← drain x3 + optional sink branching
│
├── pricing/                ← extracted from data/cost.go + control/policy.go
├── clock/                  ← Clock interface
├── appconfig/              ← env/flag SSoT
├── parallelmap/            ← generic worker pool helper
├── textutil/               ← truncate/stripAnsi/Clamp single source
│
├── tui/                    ← pure Bubbletea shell, no domain logic
│   ├── app.go              ← thin router, interface-only
│   └── tab_*.go            ← rendering + key handling, no business logic
│
└── event/
    ├── hooktypes.go        ← HookType enum (SSoT)
    ├── fifo_lifecycle.go   ← Create/Remove/PID
    ├── fifo_reader.go      ← FIFOReader.Run(ctx)
    ├── fifo_writer.go      ← Writer.Write(deadline)
    └── wire.go             ← parseLine
```

Target `main.go` (~60 LOC, real controller):
```go
func main() {
    cfg := appconfig.LoadFromFlagsAndEnv()
    if cfg.ShowVersion { ... return }
    if cfg.EmitSignals { pipeline.EmitSignalsWorkflow(cfg).Run(); return }
    bus := event.MustCreateFIFO(); defer bus.Close()
    src := pipeline.NewSource(cfg)
    fan := pipeline.NewFanOut(cfg.Pipeline)
    tuiCh, exportCh, recordCh := fan.Split(ctx, src.Spans())
    pipeline.NewSinkRouter(cfg).Wire(ctx, exportCh, recordCh)
    pipeline.NewTUIBatcher(cfg.Batcher).Run(ctx, tuiCh, p.Send)
    p := tea.NewProgram(tui.NewApp(bus), tea.WithAltScreen())
    handleSignals(p)
    p.Run()
}
```

---

## 3. SSoT inventory (10 verified violations to fix)

| # | What | Current locations | Fix target |
|---|---|---|---|
| 1 | `truncate` (different semantics) | `data/jsonl.go:99`, `tui/tab_dag.go:1397` | `internal/textutil` |
| 2 | `ClampInt` vs `clampInt` (same package) | `tui/layout.go:36`, `tui/tab_dag.go:1039` | `internal/textutil` |
| 3 | `stripAnsi` (prod vs test) | `tui/tab_dag.go:1018`, `tab_dag_shapes_test.go:29` | `internal/textutil` |
| 4 | Pricing table dual sources | `data/cost.go:27-38`, `control/policy.go (ModelPrice)` | `internal/pricing` |
| 5 | DAG node dual model | `data.DAGNode` (callers 0), `telemetry.SpanNode` (live) | delete `DAGNode` |
| 6 | `4096` literal at 2 sites | `main.go:218`, `main.go:324` | `pipeline.Config.BufSize` |
| 7 | Provider registration duplicated | `main.go:143-148`, `main.go:229-238` | `pipeline.ProviderBootstrap` |
| 8 | Hook type strings (no enum) | `fifo.go:22`, `tab_hooks.go:190+193+200+261+263`, `convert.go:36`, tests | `event.HookType` enum |
| 9 | `time.Now()` direct at 13+ sites | signal/extractor, control/{engine,budget}, tui/*, signalstore, trends, providers, skill/cache | `internal/clock.Clock` interface injected |
| 10 | `TONYS_CATALOG_MIN` env resolved at 2 sites | `tui/tab_skills.go:712`, `catalog/threshold.go:38` | `internal/appconfig` |

Repeated boilerplate (5):
- `for range ch {}` drain × 3 in main.go → `pipeline.SinkRouter`
- Worker-pool 4 copies → `internal/parallelmap`
- 5-source fan-out × 2 in skill/fetcher → `errgroup` or named helper
- Replay-player wrapper × 2 in main.go → `pipeline.NewSource`
- Inline `select { case x: case <-ctx.Done() }` × 24 production sites → accepted as Go idiom; no abstraction

---

## 4. Phase plan

Each phase ends with a **review report** (see §6) and waits for user approval. No PRs; the change set lives on the working branch.

### Phase 0 — Invariant lock-in (no code moves, ~2 days)
**Goal:** Build the safety net before any move. Architectural fitness tests, baseline benchmarks, SSoT regression guards.

Changes:
- New: `internal/archtest/` — fitness tests using `go list -deps` or `depguard` style assertions
  - rule_no_session_imports_cost
  - rule_no_cost_imports_session
  - rule_no_domain_imports_tui
  - rule_no_tui_imports_concrete_tab (interface only)
- New: `test/bench/` — 4 baseline benchmarks committed with their baseline numbers:
  - `BenchmarkRenderGraph_5000Spans`
  - `BenchmarkBuildForests_5000Spans`
  - `BenchmarkSplitChannel_72kSpans`
  - `BenchmarkFIFO_1000Events`
- New: `internal/archtest/ssot_test.go` — magic number / duplicate symbol regression checks
- New: contract tests (3) — provider Span shape contract, batch-vs-live consistency, TabModel size budget

Review focus:
- Are the fitness rules expressive enough? Any boundary I'd want enforced that's missing?
- Are baseline benchmarks running on realistic data shapes?
- SSoT guard: does it produce false positives I don't want to suppress?

**Gate:** All new tests pass on current code (ground truth). `make test`, `-race`, smoke.sh green.

---

### Phase 1 — De-duplicate utilities (compile-blocker resolution, ~0.5 day)
**Goal:** Eliminate the duplicate symbols that block god-file splitting.

Changes:
- New: `internal/textutil/{truncate,strip,clamp,shortid}.go`
- Edit: `internal/data/jsonl.go`, `internal/tui/tab_dag.go`, `internal/tui/layout.go` — call sites switched
- Delete: duplicate definitions (with shim if cross-package callers exist)

Review focus:
- `truncate`'s semantics differ between data and tui — which became canonical? Why?
- Did stripAnsi normalization actually match production behavior?

**Gate:** `grep -n "func truncate\|func stripAnsi\|func ClampInt\|func clampInt" internal/` shows only `internal/textutil/`. All tests pass.

---

### Phase 2 — Controller cleanup (main.go shrink, ~3-4 days)
**Goal:** main.go becomes a real ~60-LOC controller. All business policy moves into `internal/pipeline`.

Changes:
- New: `internal/pipeline/config.go` — `Config{Pipeline: FanOutConfig{BufSize}, Batcher: BatcherConfig{FlushInterval, MaxBatch}}`. Constants `4096`, `100ms`, `512` live here only.
- New: `internal/pipeline/fanout.go` — `FanOut.Split(ctx, in) (tuiCh, exportCh, recordCh)`. **Independent goroutine per branch**; OTLP branch has drop-counter metric.
- New: `internal/pipeline/batcher.go` — `TUIBatcher.Run(ctx, in, send)`.
- New: `internal/pipeline/bootstrap.go` — `ProviderBootstrap.Default()` returns ordered providers; used by both TUI mode and emit-signals.
- New: `internal/pipeline/sinkrouter.go` — `SinkRouter.Wire(ctx, exportCh, recordCh)` handles all 3 drain-or-attach branches.
- New: `internal/pipeline/emitsignals.go` — `EmitSignalsWorkflow.Run()` absorbs `runEmitSignals` (73 LOC).
- Edit: `main.go` — 405 LOC → ~60 LOC.

Review focus:
- FanOut: independent goroutines change ordering — TUI may see span N before export does. Is that acceptable? (Contract test should pin invariant.)
- OTLP drop-counter: what's the metric format / where surfaced? Phase 8 might wire it to a TUI badge.
- Bootstrap: provider order is "claudecode, otlp, vllm, ollama". Hardcoded list — should it be data-driven from config? Defer to Phase 4 appconfig?
- main.go: is anything left in main that should still move out? (signal handler? debug log setup?)

**Gate:** `wc -l main.go` ≤ 80. `pipeline` package has 90%+ unit coverage including channel scenarios (block, drain, ctx-cancel). Smoke + benchmarks within 110% baseline.

---

### Phase 3 — event package SRP + HookType enum (~2-3 days)
**Goal:** fifo.go's 4 responsibilities → 4 files. Hook type strings → enum.

Changes:
- New: `internal/event/hooktypes.go` — `type HookType string` + 6 constants.
- Edit: `Event.HookType` field type changes `string` → `HookType`. All 7+ stringly-typed sites updated.
- New: `internal/event/fifo_lifecycle.go` — `CreateFIFO`, `RemoveFIFO`, PID logic. `createFIFOImpl`'s 4-level nested if → guard-clause sequence.
- New: `internal/event/fifo_reader.go` — `type FIFOReader struct{path string}`; `Run(ctx) <-chan Event` is 6 LOC delegating to `openFIFOWithCtx` and `scanLines` helpers. 66-LOC fat goroutine eliminated.
- New: `internal/event/fifo_writer.go` — `type Writer struct{}`; timeout via `os.File.SetDeadline`, no inner goroutine.
- New: `internal/event/wire.go` — `parseLine`.
- Delete: `internal/event/fifo.go`.

Review focus:
- `FIFOReader.Run` returning `<-chan Event` keeps the public contract identical?
- Writer's `SetDeadline` approach: does it correctly interrupt a blocked write on a non-readable FIFO? (Add test.)
- HookType enum: do any external systems write hook strings the FIFO must accept verbatim (i.e., need unknown-string fallback)?

**Gate:** `wc -l internal/event/fifo.go` = 0. Reader integration test: 1000 events writer→reader, `-race` clean, no goroutine leak. `grep -rn '"PreToolUse"\|"PostToolUse"\|"SessionStart"\|"SubagentStop"' internal/ main.go` returns 0 (only `event/hooktypes.go`).

---

### Phase 4 — SSoT shared kernel (~2-3 days)
**Goal:** Single source for pricing, time, config, parallel worker pattern.

Changes:
- New: `internal/pricing/pricing.go` — `Pricing.Calculate(model, input, output, cacheR, cacheW) float64`, pricing table.
- Edit: `internal/data/cost.go` — `CalculateCost` becomes shim to `pricing.Calculate`.
- Edit: `internal/control/budget.go`, `policy.go` — switch to `pricing.Pricing`, remove `ModelPrice` dup.
- New: `internal/clock/clock.go` — `type Clock interface{ Now() time.Time }`, `Real{}`, `Fake{}`. Domain function signatures gain `clk Clock` parameter (gradual rollout, default `Real{}` at top-level call site).
- New: `internal/appconfig/appconfig.go` — `Config.Get()` returns parsed env+flags. Single resolver for all 8 env vars listed in `printUsage`.
- Edit: All `os.Getenv` business call sites switched to `appconfig.Get()`.
- New: `internal/parallelmap/parallelmap.go` — `ParallelMap[J,R](jobs []J, workers int, fn func(J) R) []R`. Generic worker pool.
- Edit: 4 worker-pool copies (`data/session.go:88`, `data/cost.go:215`, `data/provider_codex.go:94,136`) switched.
- Delete: `internal/data/model.go::DAGNode` and `internal/data/jsonl.go::ParseDAG` (zero external callers per audit).

Review focus:
- `Clock` injection: which domain functions get it Phase 4 vs Phase 5? (Recommendation: only inject in functions that move in Phase 5; old TUI sites keep `time.Now()` until they move.)
- `pricing.Pricing`: should pricing rates be loadable from `policy.toml` (already a runtime config for control)? Or stay as code constant?
- `appconfig`: env vars currently re-read on every call (e.g., resolveSpanCap in hot path). After consolidation, do we cache at startup or re-read? (Recommend cache; document.)
- `parallelmap` generic signature: is `func(J) R` enough or do we need `func(J) (R, error)`?

**Gate:** `grep "internal/data\.CalculateCost\|control.ModelPrice" internal/ main.go` returns 0 (except shim). `grep "os.Getenv" internal/ | grep -v appconfig | grep -v _test.go` ≤ 0. `parallelmap` 4 call sites confirmed. `DAGNode`/`ParseDAG` removed cleanly.

---

### Phase 5 — Domain extraction (leaf-first, ~7-10 days, 8 sub-steps)
**Goal:** 7 domains in their own packages. `internal/data` deleted at the end.

Order matters: dependency-graph leaves first. Each step is a separate review cycle.

#### 5.1 — Hook Configuration (~0.5 day)
- New: `internal/hookconfig/{config,parser}.go` — `HooksConfig`, `HookGroup`, `HookEntry`, `StatusLineConfig`, `Load() (HooksConfig, error)`.
- Edit: `internal/tui/tab_hooks.go` — types extracted, file becomes thin wrapper.
- Smallest domain, validates the pattern.

#### 5.2 — Session (~2 days)
- New: `internal/session/{session,turn,filechange,parse,discover}.go`.
- Move: `data/session.go`, `data/jsonl.go` (minus ParseDAG which was deleted in 4), `data/model.go(Session, Agent)`, `tui/session_id.go`, `data/provider.go` + `provider_claude.go` + `provider_codex.go` + `provider_gemini.go`.
- `internal/data` shim with re-exports for callers not yet migrated.

#### 5.3 — Cost Accounting (~1 day)
- New: `internal/cost/{cost,parse,summarize}.go`.
- Move: `data/cost.go`, `data/model.go(SessionCost, CostSummary, ModelStats, ToolStat)`.
- Already depends on `internal/pricing` (Phase 4).
- Decision: Cost gets its own JSONL scanner reading the fields it needs (cohesion > DRY with Session's parser).

#### 5.4 — Trace Topology (~2 days)
- New: `internal/trace/{span,node,forest,build,layout,search,cache}.go`.
- Merge `internal/telemetry/` into here (or keep telemetry as thin Span type alias).
- Move: `tui/forest_cache.go`, `tui/span_cap.go`, `tui/dag_search.go`, `tui/span_provider.go`, `tab_dag.go`'s grid layout (`renderGraph`'s layout algorithm portion, ~308 LOC, NOT the lipgloss styling).
- `trace/layout` returns coordinate/character grid; styling stays in `tui/dag_render.go`.

#### 5.5 — Skill Advisory (~1.5 days)
- New: `internal/skilladvisory/` with sub-packages `catalog`, `signal`, `recommender`, `registry`, plus `pipeline.go`.
- Move: existing `internal/catalog`, `internal/signal`, `internal/recommender`, `internal/skill` → sub-packages.
- Move: `tui/advisor_pipeline.go` → `skilladvisory/pipeline.go`.
- This re-groups by domain without splitting existing tested code.

#### 5.6 — Policy Enforcement (~0.5 day)
- Rename: `internal/control` → `internal/policy`.
- Update: all import paths.
- Pricing dependency already routes through Phase 4's `internal/pricing`.

#### 5.7 — Longitudinal Trends (~1 day)
- New: `internal/longitudinal/{trends,store,persistence}.go`.
- Move: `internal/trends/`, `internal/signalstore/`, `tui/trends_persistence.go`.

#### 5.8 — Delete `internal/data` (~0.5 day)
- Verify: `grep -r "internal/data" internal/ main.go` returns 0.
- Delete: the entire `internal/data` package.
- Architectural fitness test gains a rule: `package data must not exist`.

Review focus (per step):
- Are the public symbols of the new package's `package_test.go` covering its contract? Phase 0's contract tests should still pass against the moved code.
- Did any unexported type need exporting? Why? (May indicate an over-eager extraction.)
- Did the move surface a hidden import cycle? (Fix shape: extract the shared type to a new package or to shared kernel.)

**Gate (per step):** All architectural fitness rules pass. Smoke + benchmarks within 110%. Per-domain unit tests added (or moved with the code) pass. `internal/data` LOC monotonically decreasing each step. After 5.8: `internal/data` doesn't exist.

---

### Phase 6 — TUI shell cleanup (~3-4 days)
**Goal:** `tui/` becomes pure Bubbletea shell. No concrete type casts. No business logic in `App.Update`. God-files split.

Changes:
- New: `tui/skills_iface.go` — `type SkillsView interface { CatalogItems() []skilladvisory.Item; LocalSkillNames() []string }`. `var _ SkillsView = (*SkillsTab)(nil)`.
- Edit: `tui/app.go:432` — concrete cast `(*SkillsTab)` → interface `SkillsView`.
- Edit: `App.Update` — `SpanBatchMsg` handler delegates to `App.onSpansArrived(spans)`; advisor trigger logic moves to a reactive handler.
- Edit: `App.Update` — `TrendsFlushTickMsg` handler delegates to `longitudinal.Persistence.OnTick(span, ...)`.
- Edit: `tui/tab_dag.go` (post-Phase 5.4 residue) — split into `dag_view.go` (mode state machine + key handling) and `dag_render.go` (string composition).
- Edit: `tui/tab_skills.go` 918 LOC — split into `tab_skills_search.go`, `tab_skills_catalog.go`, `tab_skills_readme.go`, `tab_skills_wizard.go`.
- Edit: lipgloss style hoist — 181 `NewStyle()` sites; hot path (renderGraph, drawBox, renderTracesView, renderGraphView, tab_skills row render) priority.

Review focus:
- `SkillsView` interface: are method signatures minimal? Any leaking unnecessary types?
- `onSpansArrived`: is the advisor trigger logic still debounced? Is it testable independently of Bubbletea?
- Lipgloss hoist: does any hoisted style depend on terminal state (color mode) that changes at runtime? If yes, use `func() lipgloss.Style` getter or `sync.OnceValue` reset on terminal-event.
- Each split file should have a single responsibility; verify by re-reading and asking "what's the one reason this would change?"

**Gate:** No `tabs[...].(*concreteType)` cast in `App.Update`. `wc -l tui/tab_dag.go` ≤ 400, `tab_skills.go` ≤ 350. `renderGraph` benchmark ≥ 30% improvement vs Phase 0 baseline.

---

### Phase 7 — Concurrency closure (~1-2 days)
**Goal:** Fix the latent concurrency bugs identified by the Go audit.

Changes:
- Edit: `tui/app.go::Init` — FIFO context init moved to `NewApp()` constructor (fixes value-receiver leak where `fifoCancel` was always nil).
- Edit: `internal/telemetry.Registry::StartAll` — add `sync.WaitGroup`, expose `Wait()`. main.go's shutdown sequence ordered explicitly.
- Edit: `internal/policy/budget.go` (formerly `control/budget.go`) — `os.WriteFile` → temp file + `os.Rename` (atomic).
- Edit: any remaining `os.Getenv` hot-path sites → `sync.OnceValue` or `appconfig` cache (most should be done by Phase 4).
- Add: `signal.Stop(sigCh)` + `defer` in main signal handler (prevents goroutine leak on never-firing signal).

Review focus:
- WaitGroup ordering: provider goroutines must drain before `spans` channel closes, before fan-out closes downstream. Diagram the shutdown sequence.
- App.Init fix: does the FIFO subscription Cmd survive across the App-value-replacement that happens after Init? (If not, the bus needs to be owned outside App.)
- Atomic write: does the test cover crash-mid-rename? (Use `os.LinkAt` semantics aren't directly available; document.)

**Gate:** `-race` clean across full repo. App lifecycle integration test: start → ingest 1000 spans → SIGTERM → all goroutines exit within 2s. No "fifo cancel was nil" path possible.

---

### Phase 8 — QA gate consolidation (~1-2 days)
**Goal:** Make all gates load-bearing in CI.

Changes:
- Edit: `Makefile` — `make bench-check` compares against Phase 0 baseline file; fails on 10%+ regression.
- Edit: `test/smoke.sh` — adds 3 contract tests from Phase 0, emit-signals smoke, architectural fitness check.
- New: `.github/workflows/ci.yml` (or whatever convention) — `-race` on full repo, `bench-check`, `architectural-fitness-test` all gating.
- Edit: PIVOT_PLAN.md Beta gate definition — link to architectural fitness rules.

Review focus:
- Does smoke.sh now run in <60s? If not, what's slow?
- Are there benchmarks I want to add given what changed in 1-7?
- Is there a way to surface OTLP drop-counter (from Phase 2) in the TUI for ops visibility?

**Gate:** CI green. Smoke passes. All baselines updated and committed as new reference.

---

## 5. Pre-mortem (high-risk scenarios)

1. **Phase 5.2/5.3 — `rawMessage` cross-package break.** Session JSONL parser and Cost JSONL parser share private types. Mitigation: Cost gets its own scanner.
2. **Phase 4.2 — Clock injection ripples across 13 sites.** Mitigation: only domain functions that move in Phase 5 get Clock parameter; legacy TUI sites keep `time.Now()` until their domain extracts.
3. **Phase 5.4 — Trace package picks up lipgloss dependency.** Mitigation: `trace/layout` returns grid/coordinates only; coloring stays in `tui/dag_render.go`.
4. **Phase 2.2 — FanOut independent goroutines break ordering.** Currently sequential (tui → export → record). Mitigation: contract test pins ordering invariant; if broken, OTLP becomes only drop-policy branch.
5. **Phase 3.3 — FIFOReader split breaks reconnect.** Mitigation: existing `fifo_test.go` reconnect scenario must pass post-split.
6. **Phase 5 vs PIVOT_PLAN Phase 1 catalog ingest collision.** Mitigation: Skill Advisory extraction (5.5) must complete before catalog ingest implementation begins, or after.

---

## 6. Review report format (per phase)

At the end of each phase, the report posted for user review will include:

```
## Phase N — <Title> — Review Report

### Changes
- Files added: <list>
- Files edited: <list with one-line summary>
- Files deleted: <list>
- LOC delta: +X -Y

### Gates passed
- [ ] Architectural fitness (specific rules added)
- [ ] make test
- [ ] go test -race ./...
- [ ] test/smoke.sh
- [ ] bench ≤ 110% baseline (specific numbers)
- [ ] Phase-specific gate: <e.g. "main.go ≤ 80 LOC">

### Review focus (please verify)
1. <top concern>
2. <second concern>
3. <third concern>

### Open questions
- <decisions deferred to user>

### Next phase preview
- Phase N+1 will <one line>. Approval signal: reply "go phase N+1" or equivalent.
```

User reviews, asks questions, and approves (or sends back). Only on approval does Phase N+1 start.

---

## 7. Time estimate (solo work)

| Phase | Task | Estimate |
|---|---|---|
| 0 | Invariant lock-in | 2 days |
| 1 | Utility de-dup | 0.5 day |
| 2 | main.go controller | 3-4 days |
| 3 | event SRP + HookType | 2-3 days |
| 4 | SSoT shared kernel | 2-3 days |
| 5 | Domain extraction (8 sub-steps) | 7-10 days |
| 6 | TUI shell cleanup | 3-4 days |
| 7 | Concurrency closure | 1-2 days |
| 8 | QA gates CI | 1-2 days |
| **Total** | | **21-30 days** = **4-6 weeks** |

Phase boundaries are review checkpoints. Solo developer pace; multi-agent parallelization within a phase is possible but not assumed.

---

## 8. Open questions to settle before Phase 0

None — all decisions made during planning are in this doc. If new questions arise during Phase 0, they'll be raised in the Phase 0 review report.

---

**Awaiting Phase 0 kickoff approval.**
