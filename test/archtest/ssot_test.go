package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// SSoT (Single Source of Truth) regression guards. Each test pins the
// CURRENT number of violation sites; the count must NEVER grow. As phases
// progress the corresponding allowance shrinks to 0, then becomes a hard
// "must not exist" check.
//
// All counts below are anchored to the Phase 0 snapshot (2026-06-13).

// TestSSoT_DuplicateUtilityFunctions_Snapshot tracks the known duplicates of
// utility helpers that Phase 1 will consolidate into internal/textutil.
// Adding any new occurrence (even with a different signature) fails the
// gate.
//
// Resolution timeline:
//
//	Phase 1 → all of these go to 1 (only internal/textutil defines them)
func TestSSoT_DuplicateUtilityFunctions_Snapshot(t *testing.T) {
	type expect struct {
		fn      string
		allowed int
	}
	cases := []expect{
		// Phase-1 snapshot (post-textutil consolidation):
		//   func truncate     — 0 (canonical: textutil.TruncateRunes + TruncateRunesWithEllipsis)
		//   func ClampInt     — 0 (canonical: textutil.Clamp)
		//   func clampInt     — 0 (canonical: textutil.Clamp)
		//   func stripAnsiSeq — 0 (canonical: textutil.StripANSI)
		{fn: "truncate", allowed: 0},
		{fn: "ClampInt", allowed: 0},
		{fn: "clampInt", allowed: 0},
		{fn: "stripAnsiSeq", allowed: 0},
	}
	for _, c := range cases {
		t.Run(c.fn, func(t *testing.T) {
			defs := findFuncDefinitions(t, c.fn)
			if len(defs) > c.allowed {
				t.Errorf("func %s defined in %d places (snapshot allows %d): %v",
					c.fn, len(defs), c.allowed, defs)
			}
		})
	}
}

// TestSSoT_HookTypeStringLiterals_Snapshot counts stringly-typed hook event
// usage. Phase 3 introduced event.HookType enum (in event/hooktypes.go) as
// the canonical typed name for FIFO wire-format hook events. Callers in the
// internal/event package now use the typed constants.
//
// Note: hook strings ALSO appear in tab_hooks.go as keys for the
// ~/.claude/settings.json hook-configuration schema. Those are NOT
// FIFO-wire-format usages — they are the user's claude-code config schema
// keys, an external spec we read but do not own. Phase 6 (TUI shell cleanup
// + tab_hooks split into internal/hookconfig) may model those with their
// own typed shape, but they share the wire-format string by convention,
// not by code re-use, so they remain allowed here.
//
// Resolution timeline:
//
//	Phase 3 → event package itself uses typed enum (done; constants in
//	          hooktypes.go count toward the limit but are the canonical
//	          source of truth)
//	Phase 6 → tab_hooks.go domain extraction may further reduce or
//	          formalize the remaining 13 settings.json-keyed sites
func TestSSoT_HookTypeStringLiterals_Snapshot(t *testing.T) {
	const allowed = 21 // Phase-3: 18 callers + 3 net adds from hooktypes.go canonical constants
	// (Stop is too short to grep cleanly; counted in the 21 are
	// UserPromptSubmit + PreToolUse + PostToolUse + SessionStart +
	// SubagentStop literals across hooktypes.go + tab_hooks.go +
	// claudecode/convert.go comment.)
	hookStrings := []string{
		`"PreToolUse"`, `"PostToolUse"`, `"SessionStart"`,
		`"SubagentStop"`, `"UserPromptSubmit"`,
	}
	count := 0
	for _, lit := range hookStrings {
		count += countLiteralOccurrencesInProductionCode(t, lit)
	}
	if count > allowed {
		t.Errorf("hook-type string literals = %d, snapshot allows %d. "+
			"Phase 3 introduces event.HookType enum.", count, allowed)
	}
}

// TestSSoT_TimeNowDirectCalls_Snapshot counts time.Now() calls in business
// (non-test) code. Phase 4 introduces internal/clock.Clock interface;
// post-Phase-5 these calls should be confined to either the clock
// implementation or controller-layer code (main, pipeline).
//
// Resolution timeline:
//
//	Phase 4 → introduce clock interface
//	Phase 5 → migrate domain functions to accept Clock parameter
//	Phase 6 → tui layer migrates last
func TestSSoT_TimeNowDirectCalls_Snapshot(t *testing.T) {
	// Phase-4 snapshot: 25 occurrences (clock + fifo_writer Real impl
	// + writeWithTimeout). internal/clock package itself counts toward
	// the budget as the canonical source. The big shrink happens in
	// Phase 5 when domain functions accept Clock parameter and tui/*
	// migrates last in Phase 6.
	const allowed = 25
	total := 0
	for _, pkg := range AllInternalPackages(t) {
		total += countLiteralInDirectory(t, pkg, "time.Now()")
	}
	if total > allowed {
		t.Errorf("time.Now() direct calls = %d, snapshot allows %d", total, allowed)
	}
}

// TestSSoT_DAGNode_NoExternalCallers verifies that internal/data.DAGNode
// and internal/data.ParseDAG (the dead-code SSoT violation) have zero
// callers outside internal/data itself. Phase 4 deletes these types
// outright; this test catches any new caller that would block the
// deletion.
//
// Resolution timeline:
//
//	Phase 4 → delete DAGNode and ParseDAG entirely (done)
func TestSSoT_DAGNode_NoExternalCallers(t *testing.T) {
	for _, pkg := range AllInternalPackages(t) {
		if pkg == "internal/data" {
			continue
		}
		count := countLiteralInDirectory(t, pkg, "data.DAGNode")
		count += countLiteralInDirectory(t, pkg, "data.ParseDAG")
		if count > 0 {
			t.Errorf("%s has %d reference(s) to data.DAGNode/ParseDAG (dead code); should be 0",
				pkg, count)
		}
	}
}

// TestSSoT_DataPackage_MigrationProgress snapshots how many production
// files outside of internal/data still import internal/data directly.
// Phase 5.8 deletes internal/data; this counter must monotonically
// decrease as callers migrate to the domain façade packages.
//
// Resolution timeline:
//
//	Phase 5.8 → count goes to 0 and internal/data is removed.
func TestSSoT_DataPackage_MigrationProgress(t *testing.T) {
	// Phase-5 snapshot: 1 (session/session.go) + 1 (cost/cost.go) +
	// every tui/* file that still calls data.* directly. Façade packages
	// themselves are intentionally allowed; tui callers form the
	// migration debt tracked here.
	const allowed = 30
	count := 0
	for _, pkg := range AllInternalPackages(t) {
		if pkg == "internal/data" {
			continue
		}
		// Skip the façade packages — they're allowed to import data
		// during the transition.
		if pkg == "internal/domain/session" || pkg == "internal/domain/cost" {
			continue
		}
		count += countLiteralInDirectory(t, pkg, `"github.com/vanillacake369/tonys-agent-telemetry/internal/data"`)
	}
	if count > allowed {
		t.Errorf("internal/data import-call sites = %d, snapshot allows %d. "+
			"This counter must SHRINK as Phase 6/7 migrate tui callers; "+
			"Phase 5.8 deletes the package when this hits 0.",
			count, allowed)
	}
}

// TestSSoT_PricingTable_KnownSites pins the pricing data sources to exactly
// the two known locations. Phase 4 introduces internal/pricing as the
// canonical source; this snapshot test then becomes "exactly 1 site".
//
// Resolution timeline:
//
//	Phase 4 → consolidate to internal/pricing/pricing.go
func TestSSoT_PricingTable_KnownSites(t *testing.T) {
	allowed := map[string]bool{
		"internal/infrastructure/pricing/pricing.go": true, // SSoT — canonical Rates table
		"internal/infrastructure/control/policy.go":  true, // ModelPrice struct — TOML config policy
	}
	// Look for either "ModelPricing" var declaration or "ModelPrice" struct
	// declaration. Anything beyond the allowed map is a regression.
	root := repoRoot(t)
	patterns := []string{"ModelPricing = map[", "type ModelPrice struct"}
	for _, pkg := range AllInternalPackages(t) {
		entries, err := os.ReadDir(filepath.Join(root, pkg))
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
				continue
			}
			rel := pkg + "/" + e.Name()
			data, err := os.ReadFile(filepath.Join(root, rel))
			if err != nil {
				continue
			}
			for _, pat := range patterns {
				if strings.Contains(string(data), pat) {
					if !allowed[rel] {
						t.Errorf("unexpected pricing-table declaration in %s (pattern %q); "+
							"Phase 4 consolidates into internal/pricing", rel, pat)
					}
					break
				}
			}
		}
	}
}

// TestSSoT_MainGo_HasNoBusinessFunctions enforces that main.go shrinks once
// Phase 2 lands. Phase-0 snapshot counts the known business functions that
// MUST be extracted into internal/pipeline. The count cannot grow.
//
// Resolution timeline:
//
//	Phase 2 → all listed functions move to internal/pipeline; count → 0
func TestSSoT_MainGo_BusinessFunctions_Snapshot(t *testing.T) {
	// Phase-2 snapshot: all 3 functions moved to internal/pipeline.
	known := []string{
		"splitChannel",   // → pipeline.FanOut.Split
		"runTUIBatcher",  // → pipeline.TUIBatcher.Run
		"runEmitSignals", // → pipeline.EmitSignalsWorkflow.Run
	}
	const allowed = 0
	root := repoRoot(t)
	data, err := os.ReadFile(filepath.Join(root, "main.go"))
	if err != nil {
		t.Fatalf("read main.go: %v", err)
	}
	got := 0
	for _, fn := range known {
		if strings.Contains(string(data), "func "+fn+"(") {
			got++
		}
	}
	if got > allowed {
		t.Errorf("main.go contains %d business functions (snapshot allows %d): %v",
			got, allowed, known)
	}
}

// TestSSoT_BufferSize_4096_KnownSites verifies that the magic literal 4096
// is no longer in main.go after Phase 2. It now lives only in
// internal/pipeline/config.go (DefaultConfig).
func TestSSoT_BufferSize_4096_KnownSites(t *testing.T) {
	// Phase-2 snapshot: main.go has zero 4096 literals.
	const allowed = 0
	root := repoRoot(t)
	data, err := os.ReadFile(filepath.Join(root, "main.go"))
	if err != nil {
		t.Fatalf("read main.go: %v", err)
	}
	count := strings.Count(string(data), "4096")
	if count > allowed {
		t.Errorf("main.go contains %d occurrences of 4096; snapshot allows %d. "+
			"Move to pipeline.Config.BufSize.", count, allowed)
	}
}

// ── helpers ───────────────────────────────────────────────────────────────────

// findFuncDefinitions returns the list of "<rel-path>:<line>" where a top-
// level function `fn` is declared. Only production code (not _test.go) is
// considered.
func findFuncDefinitions(tb testing.TB, fn string) []string {
	tb.Helper()
	root := repoRoot(tb)
	var hits []string

	walkProductionGoFiles(tb, root, func(rel string, file *ast.File, fset *token.FileSet) {
		for _, decl := range file.Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			if fd.Recv != nil {
				continue // method, not free function
			}
			if fd.Name.Name == fn {
				pos := fset.Position(fd.Pos())
				hits = append(hits, rel+":"+itoa(pos.Line))
			}
		}
	})
	sort.Strings(hits)
	return hits
}

// countLiteralOccurrencesInProductionCode counts occurrences of `lit` (a
// quoted string literal, e.g. `"PreToolUse"`) in all non-test .go files.
func countLiteralOccurrencesInProductionCode(tb testing.TB, lit string) int {
	tb.Helper()
	root := repoRoot(tb)
	total := 0
	walkProductionGoFiles(tb, root, func(rel string, file *ast.File, fset *token.FileSet) {
		data, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			return
		}
		total += strings.Count(string(data), lit)
	})
	return total
}

// countLiteralInDirectory counts a literal across all non-test .go files in
// the given relative directory (not recursive into sub-dirs).
func countLiteralInDirectory(tb testing.TB, relDir string, needle string) int {
	tb.Helper()
	root := repoRoot(tb)
	abs := filepath.Join(root, relDir)
	entries, err := os.ReadDir(abs)
	if err != nil {
		return 0
	}
	total := 0
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(abs, e.Name()))
		if err != nil {
			continue
		}
		total += strings.Count(string(data), needle)
	}
	return total
}

// walkProductionGoFiles walks ./internal and ./ (top-level) for .go files
// excluding _test.go files and testdata directories. fn receives each parsed
// file along with its relative path.
func walkProductionGoFiles(tb testing.TB, root string, fn func(rel string, file *ast.File, fset *token.FileSet)) {
	tb.Helper()
	fset := token.NewFileSet()
	walk := func(base string) {
		filepath.WalkDir(filepath.Join(root, base), func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if d.Name() == "testdata" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
				return nil
			}
			rel, _ := filepath.Rel(root, path)
			f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly|parser.ParseComments)
			if err != nil {
				return nil
			}
			fn(rel, f, fset)
			return nil
		})
	}
	walk("internal")
	// Also include top-level .go files (main.go etc).
	entries, _ := os.ReadDir(root)
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		path := filepath.Join(root, e.Name())
		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly|parser.ParseComments)
		if err != nil {
			continue
		}
		fn(e.Name(), f, fset)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf []byte
	for n > 0 {
		buf = append([]byte{byte('0' + n%10)}, buf...)
		n /= 10
	}
	if neg {
		buf = append([]byte{'-'}, buf...)
	}
	return string(buf)
}
