# Phase 1 — De-duplicate Utilities — Review Report

**Status:** Awaiting approval.
**Phase:** 1 of 8 (PHASE3_SPEC).
**Goal:** Eliminate the 4 duplicate utility symbols that block god-file splitting in Phase 2 and Phase 5. Establish `internal/textutil` as the leaf-level shared kernel.

## Changes

### Files added (2)
- `internal/textutil/textutil.go` — `TruncateRunes`, `TruncateRunesWithEllipsis`, `StripANSI`, `Clamp` (4 functions, 95 LOC including doc)
- `internal/textutil/textutil_test.go` — 4 table-driven test groups (24 sub-cases including UTF-8, edge cases, ANSI nested styles, OSC escape limitations)

### Files edited (15 production + 1 build)
- `internal/data/jsonl.go` — removed `truncate` definition, 3 call sites → `textutil.TruncateRunes`
- `internal/data/provider_codex.go` — 4 call sites → `textutil.TruncateRunes`
- `internal/data/provider_gemini.go` — 3 call sites → `textutil.TruncateRunes`
- `internal/tui/tab_dag.go` — removed 3 definitions (`truncate`, `clampInt`, `stripAnsiSeq`), 3 call sites (stripAnsi) → `textutil.StripANSI`
- `internal/tui/tab_dag_overview.go` — 2 call sites → `textutil.StripANSI`
- `internal/tui/layout.go` — removed `ClampInt` definition, 4 call sites → `textutil.Clamp`
- 9 tui test files (`layout_test`, `tab_dag_test`, `tab_dag_nav_test`, `tab_dag_scroll_test`, `tab_dag_ux_test`, `empty_state_test`, `dag_search_test`, `provider_badge_test`, `app_zero_span_test`) — call sites switched (truncate / ClampInt / stripAnsiSeq → textutil)
- `test/archtest/dependency_test.go` — kernel list adds `internal/textutil`; data exempted to allow textutil import; tui allowlist gains textutil
- `test/archtest/ssot_test.go` — duplicate function snapshot 4→0

### Files deleted
None (all changes via edit + deletion of in-file definitions).

### LOC delta
- Production code: −58 (removed 4 duplicate definitions from data/tui) + 95 (textutil) + 6 (3 new imports) ≈ **+43 net**, but **−4 duplicate symbols**
- Test code: +84 (textutil_test) + ~14 (sites switched, ≈ flat)
- Most call-site lines: same line count, only function name changed
- Migration touched 16 files (9 test + 7 production)

## Gates passed

- [x] `go build ./...` — clean
- [x] `gofmt -l .` — clean
- [x] `go vet ./...` — clean
- [x] `go test -count=1 ./...` — all PASS except pre-existing `signalstore` failure (same as Phase 0; unrelated)
- [x] `go test ./internal/textutil/...` — 24 sub-cases PASS
- [x] `go test ./test/archtest/...` — 13 fitness + SSoT tests PASS
- [x] `go test ./test/contract/...` — 4 contract tests PASS
- [x] **Phase-specific gate**: `grep -n "^func truncate\|^func ClampInt\|^func clampInt\|^func stripAnsiSeq" internal/data internal/tui` — only the textutil-local references remain (verified)
- [x] **Phase-specific gate**: SSoT snapshot for duplicates updated 4→0 — any regression triggers fail

## Migration map

| Old symbol | New symbol | Note |
|---|---|---|
| `data.truncate(s, n)` | `textutil.TruncateRunes(s, n)` | n runes, no marker — semantics preserved exactly |
| `tui.truncate(s, n)` | `textutil.TruncateRunesWithEllipsis(s, n)` | **Semantic change**: was byte-based; now rune-based + ellipsis. Only used in tests, so behavior change is safe. |
| `tui.stripAnsiSeq(s)` | `textutil.StripANSI(s)` | Identical CSI escape stripping logic |
| `tui.ClampInt(v, lo, hi)` | `textutil.Clamp(v, lo, hi)` | Identical logic; parameter names changed for clarity |
| `tui.clampInt(v, lo, hi)` | `textutil.Clamp(v, lo, hi)` | Was unused (0 call sites — verified by grep); removed entirely |

## Architectural changes

### `internal/textutil` is now a "leaf kernel"
A new tier in the dependency graph:
```
domain pkgs  →  shared kernel  →  textutil
            (telemetry, event,   (no internal
             control, data...)    imports at all)
```

`textutil` may NOT import any other internal package — enforced by `TestKernelPackages_HaveNoInternalImports/internal/textutil` (sub-test added).

### Kernel rule loosened for `internal/data`
The kernel rule "0 internal imports" now exempts `internal/textutil` for `internal/data` only. Documented inline in the test. `internal/data` is scheduled for deletion in Phase 5.8; this exemption goes away with the package.

### TUI allowlist grew by 1
`internal/tui` allowlist: 12 → 13 packages. Added `internal/textutil`. Will shrink back as Phase 5/6 progresses.

## Review focus (please verify)

### 1. `tui.truncate` semantic change (byte → rune)
The old `tui.truncate` used `len(s) <= n` (byte length) and `s[:n] + "…"` (byte slice). The new `textutil.TruncateRunesWithEllipsis` uses rune count. The old behavior would CORRUPT UTF-8 multibyte characters if it cut mid-rune; the new behavior is safe. Since all callers were in test files passing ASCII strings (error messages with rendered tab content), behavior is equivalent in practice but stricter in edge cases.

**Verify:** is the change to rune-based safer-but-semantically-different acceptable? (My recommendation: yes — byte-based truncation of UTF-8 was a latent bug.)

### 2. `internal/data` now imports `internal/textutil`
This breaks the previous "data has zero internal imports" invariant. The archtest rule was updated to exempt this single import. Two ways to think about it:

(a) Pragmatic: data is going away in Phase 5.8 anyway; a temporary kernel→leaf-kernel coupling is OK.
(b) Strict: textutil should be packaged INSIDE data until data is dissolved, then moved out.

I chose (a). It avoids creating throwaway code (data-local copy) that will be deleted in 12 weeks. The archtest comment documents the exemption.

**Verify:** approve (a), or prefer (b)?

### 3. tui test files all rely on `textutil` for assertions
9 test files now import textutil. The contract is "tests may use textutil freely" — same as `internal/lipgloss`. This is normal.

**Verify:** no objection.

### 4. `clampInt` (lowercase, tab_dag.go) was a dead symbol
0 call sites confirmed via grep. Deleting it is risk-free. Mentioning so you can audit my claim.

**Verify:** run `git diff internal/tui/tab_dag.go | grep clampInt` to confirm only the definition vanished — no call site disappeared.

## Benchmarks

Not re-run for this phase. textutil is used in **non-hot** paths: data parsing (off TUI thread) and test code. RenderGraph / BuildForests / SplitChannel / FIFO do not touch textutil in this phase. The PHASE3_SPEC bench-baseline target stays valid; no regression expected.

If you want a re-measurement before approval, I can run `make bench-baseline` (~3-5 min).

## Open questions

1. **Phase 2 entry point**: should `internal/pipeline` be created in a single PR (FanOut + Batcher + Bootstrap + SinkRouter + EmitSignalsWorkflow + config all together), or step by step? The original PHASE3_SPEC §4 listed 7 sub-steps under Phase 2. Recommendation: single phase, multiple commits within the phase, one review report at the end.

2. **Pre-existing `signalstore` failure**: still in place. Phase 0's Open Question #2 — defer to Phase 5.7 or fix now? Either way, smoke.sh ignores it. Same recommendation as Phase 0.

## Next phase preview

**Phase 2 — Controller cleanup (main.go shrink)** (~3-4 days).

Creates `internal/pipeline` and reduces `main.go` from 405 LOC → ~60 LOC.

Concretely:
- New: `internal/pipeline/{config,fanout,batcher,bootstrap,sinkrouter,emitsignals}.go`
- Edit: `main.go` — calls the new types instead of inlining business logic
- Move: `splitChannel`, `runTUIBatcher`, `runEmitSignals` definitions into the new pipeline types
- Update: archtest's TUI allowlist may shrink if pipeline takes over a TUI dep (e.g. SpanBatchMsg send wrapping)
- Update: SSoT snapshot — `4096` literal allowance 2→0, business-functions-in-main-go 3→0

Phase 2 also addresses the splitChannel concurrency concern from the Go audit (sequential blocking sends → independent goroutines with OTLP drop-counter), so it's a substantial behavior change. The contract test for ordering must explicitly pin the invariant BEFORE Phase 2.2.

**Approval signal to start Phase 2:** reply with "go phase 2" or equivalent.

If you want me to change anything in Phase 1 before approval — undo a migration, adjust the textutil API, expand the textutil tests — say so.

---

**Awaiting your review.**
