# Phase 0 — Invariant Lock-in — Review Report

**Status:** Awaiting approval.
**Phase:** 0 of 8 (PHASE3_SPEC).
**Goal:** Build the safety net before any code moves. Architectural fitness tests, baseline benchmarks, SSoT regression guards, contract tests. **Zero production code touched.**

## Changes

### Files added (8)
- `test/archtest/loader.go` — go/parser-based import graph reader (no external deps)
- `test/archtest/dependency_test.go` — 6 fitness rules: kernel pkgs, analytics import bounds, provider/sink scope, TUI snapshot, future-domain forbidden imports, no-main-import
- `test/archtest/ssot_test.go` — 7 SSoT regression guards (duplicate utils, hook strings, time.Now sites, DAGNode callers, pricing table, main.go business funcs, 4096 literal)
- `test/bench/baseline.txt` — 5 locked baseline numbers + 110% budgets, methodology notes, phase ownership map
- `internal/telemetry/tree_bench_test.go` — `BenchmarkBuildForests_5000Spans` (chain + branching variants)
- `internal/event/fifo_bench_test.go` — `BenchmarkFIFO_1000Events` (end-to-end writer→reader roundtrip)
- `test/contract/provider_span_shape_test.go` — contract #1 (every emitted Span has TraceID + SpanID) + bonus topology check
- `test/contract/batch_live_consistency_test.go` — contract #2 (batch ParseSessionHeader vs live ConvertHookPayload agree on sessionID)
- `test/contract/tabmodel_size_budget_test.go` — contract #3 (View() ≤ h lines × ≤ w cols, with known-violation snapshot)
- `PHASE3_SPEC.md` — the 8-phase plan (committed in previous turn)

### Files edited (2)
- `main.go` — **untouched**
- `main_test.go` — appended `BenchmarkSplitChannel_72kSpans` (+39 LOC); existing tests + itoa helper unchanged
- `Makefile` — added `archtest`, `bench-baseline`, `bench-check` targets and `.PHONY` entries (+26 LOC)

### Files deleted
None.

### LOC delta
- Production code: +0
- Test code: +1014 (archtest 491 + contract 287 + benches 197 + main_test bench 39)
- Docs: +447 (PHASE3_SPEC.md)
- Build: +26 (Makefile)

## Baseline numbers (locked in `test/bench/baseline.txt`)

```
hardware: darwin/arm64 Apple M4

benchmark                                                  ns/op       budget(110%)
internal/tui/BenchmarkRenderGraph_5000Spans                1723921     1896313
internal/telemetry/BenchmarkBuildForests_5000Spans         694402      763842
internal/telemetry/BenchmarkBuildForests_5000Spans_Branching   631937      695131
./BenchmarkSplitChannel_72kSpans                           64262162    70688378
internal/event/BenchmarkFIFO_1000Events                    53595400    58954940
```

## Gates passed

- [x] `go vet ./...` — clean
- [x] `gofmt -l .` — clean
- [x] `make archtest` — 6 fitness rules + 7 SSoT guards = 13 tests, all PASS
- [x] `go test ./test/contract/...` — 4 contract tests PASS (1 known-violation snapshot lock-in)
- [x] `go test ./test/bench/... ./internal/telemetry/... ./internal/event/... .` — bench compile + smoke PASS
- [x] **Phase-specific gate**: `main.go` untouched (Phase 0 invariant — no code moves)
- [x] **Phase-specific gate**: every existing test still compiles and passes (except one pre-existing failure, see open question #2)

## Review focus (please verify)

### 1. The TUI snapshot allowlist locks in a 12-package import set
`test/archtest/dependency_test.go::TestTUI_DoesNotGrowItsImports` pins exactly the 12 internal packages `internal/tui` currently imports. Any Phase 1-5 change that introduces a NEW import (e.g. a refactor that pulls in a fresh package without removing an old one) fails this test.

**Trade-off:** if Phase 5's domain extraction requires `tui` to import `internal/session` BEFORE we remove `internal/data`, the test fails until the swap is complete. The Phase 5 PR review must check this rule and update it as part of the same change set. Documented in the test's comment.

**Decision needed:** is "fails until atomic" acceptable, or should the rule be loosened to "≤ 12" instead of an exact allowlist?

### 2. Pre-existing test failure in `internal/signalstore`
`TestStore_LoadRange_IncludesArchivedRotations` fails on this branch AND on `origin/main` (verified by stashing my changes and re-running). This is unrelated to Phase 0 work and was already broken before this branch started. **Not blocking Phase 0** but is a latent issue for Phase 5.7 (longitudinal/store extraction).

**Decision needed:** investigate-and-fix in Phase 0 (out of scope but easy), or leave as known-failure and address in Phase 5.7?

### 3. The SkillsTab 80x24 known-violation snapshot
`test/contract/tabmodel_size_budget_test.go` discovered a real budget violation: `SkillsTab` at 80x24 overflows width by up to 14 chars (line 19 width=82, line 21 width=94 — catalog footer + advisor placeholder don't wrap). I snapshotted this as `knownViolations[{maxWidthOver: 14, maxHeightOver: 0}]` so the test passes but locks the violation against growth. Phase 6 fixes it; the snapshot then shrinks to `{0, 0}`.

**Decision needed:** OK as-is, or should I file a separate issue and fix it in Phase 0 since it's a small isolated bug? (My recommendation: leave snapshotted — Phase 0 is invariant-locking, not fixing.)

### 4. Hook string baseline = 18, not 9
My initial guess for `TestSSoT_HookTypeStringLiterals_Snapshot` allowance was 9; actual count is 18. I updated the snapshot to 18. The discrepancy is because some hook strings appear multiple times in the same file (e.g. `tab_hooks.go` has icon + description + group maps each keyed by the same string). Phase 3 still resolves all 18 → 0 outside `event/hooktypes.go`.

**Verify:** does the 18 baseline match your expectation? Worth checking before Phase 3 starts (you might prefer a more granular per-string snapshot).

## Open questions

1. **OTLP drop-counter format** (deferred to Phase 2): when `pipeline.FanOut` switches to drop-policy for the OTLP branch, the drop counter needs a surface. Stdlib `expvar`? Custom prom-style export? A bubbletea badge? Decision required before Phase 2 lands.
2. **`internal/data` shim policy during Phase 5**: PHASE3_SPEC says shims allowed during transition then deleted at 5.8. But the snapshot test `TestTUI_DoesNotGrowItsImports` allows `internal/data`. Confirm: shim re-exports keep that import valid; OR each Phase 5.x sub-step updates the snapshot list to remove `internal/data` as callers migrate.

## Next phase preview

**Phase 1 — De-duplicate utilities** (~0.5 day).

Creates `internal/textutil/` and consolidates the 4 duplicated symbols (`truncate`, `ClampInt`, `clampInt`, `stripAnsiSeq`) into one source. This is the compile-blocker unlock for Phase 2 + Phase 5 god-file splits.

Concretely:
- New: `internal/textutil/{truncate,ansi,clamp,shortid}.go`
- Edit: `internal/data/jsonl.go::truncate`, `internal/tui/tab_dag.go::truncate`, `internal/tui/layout.go::ClampInt`, `internal/tui/tab_dag.go::clampInt`, `internal/tui/tab_dag.go::stripAnsiSeq` — call sites switched to textutil
- Delete: the duplicate definitions
- Update: `TestSSoT_DuplicateUtilityFunctions_Snapshot` allowances → 1 (only textutil defines them)

**Approval signal to start Phase 1:** reply with "go phase 1" or equivalent.

If you want to discuss any of the 4 review-focus items first or have me adjust anything in the safety net, ask before approval.

---

**Awaiting your review.**
