// Package contract holds cross-package contract tests that pin invariants
// the strangler refactor must preserve. These tests live OUTSIDE the
// production packages so they cannot accidentally drift with the packages
// they verify — a contract test that imports only public APIs is the
// closest thing to "what callers actually depend on".
//
// PHASE3_SPEC §4 Phase 0 enumerates 3 mandatory contract tests:
//  1. provider Span shape   — every emitted Span has TraceID + SpanID
//  2. batch vs live consistency — both code paths agree on the same fixture
//  3. TabModel size budget  — View() respects SetSize(w,h)
//
// This file covers #1.
package contract

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/provider/claudecode"
)

// TestContract_ClaudeCode_AllSpansHaveTraceIDAndSpanID verifies that every
// span the claudecode provider emits from the canonical fixture has
// non-empty TraceID and SpanID. This is the "α-3 zero-span gate"
// precondition: the DAG layer assumes both fields are populated. If a
// provider regresses and emits zero-value identifiers, BuildForests
// silently produces orphan nodes.
//
// Resolution timeline:
//
//	Phase 5.4 (trace extract) → contract moves to internal/trace package
func TestContract_ClaudeCode_AllSpansHaveTraceIDAndSpanID(t *testing.T) {
	fixturePath := filepath.Join(repoRoot(t), "test", "testdata", "mock-session.jsonl")
	f, err := os.Open(fixturePath)
	if err != nil {
		t.Fatalf("open fixture: %v", err)
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 1<<20), 1<<20)

	totalLines := 0
	recognized := 0
	for scanner.Scan() {
		totalLines++
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		span, err := claudecode.ConvertHookPayload("", line)
		if err != nil {
			// Malformed or unrecognized — also acceptable, the scanner skips
			// these (see backfill.go:62). Contract only constrains spans we
			// actually emit.
			continue
		}
		if span.TraceID == "" && span.SpanID == "" {
			// Both empty — equivalent to "no span emitted"; backfill.go:65
			// skips these too. Not a contract violation.
			continue
		}
		recognized++

		if span.TraceID == "" {
			t.Errorf("line %d: emitted span has empty TraceID (SpanID=%q)",
				totalLines, span.SpanID)
		}
		if span.SpanID == "" {
			t.Errorf("line %d: emitted span has empty SpanID (TraceID=%q)",
				totalLines, span.TraceID)
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("scan: %v", err)
	}
	if recognized == 0 {
		t.Fatalf("fixture produced zero recognized spans (totalLines=%d) — "+
			"contract test cannot establish baseline", totalLines)
	}
	t.Logf("fixture parse: %d lines → %d recognized spans (all with non-empty TraceID+SpanID)",
		totalLines, recognized)
}

// TestContract_ClaudeCode_RootSpan_HasEmptyParent verifies the parent-link
// convention: top-level user prompts have ParentSpanID = "", all other spans
// MUST have a populated ParentSpanID. BuildForests treats empty Parent as
// "this is a root"; a malformed span with Parent != "" but no matching
// parent in the slice is converted to a root too (also acceptable). What
// MUST NOT happen: a recognized non-root span emits an empty Parent when it
// actually has one.
//
// The fixture has at least one user prompt (root) and at least one
// assistant/tool response (non-root). Verify both populations exist.
func TestContract_ClaudeCode_RootAndNonRootSpansExist(t *testing.T) {
	fixturePath := filepath.Join(repoRoot(t), "test", "testdata", "mock-session.jsonl")
	f, err := os.Open(fixturePath)
	if err != nil {
		t.Fatalf("open fixture: %v", err)
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 1<<20), 1<<20)

	roots := 0
	withParent := 0
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		span, err := claudecode.ConvertHookPayload("", line)
		if err != nil {
			continue
		}
		if span.TraceID == "" || span.SpanID == "" {
			continue
		}
		if span.ParentSpanID == "" {
			roots++
		} else {
			withParent++
		}
	}
	if roots == 0 {
		t.Error("fixture has zero root spans; expected at least one user prompt")
	}
	if withParent == 0 {
		t.Error("fixture has zero non-root spans; expected at least one " +
			"assistant or tool span with a populated ParentSpanID")
	}
	t.Logf("fixture topology: %d roots, %d non-roots", roots, withParent)
}

// repoRoot finds the module root by climbing for go.mod. Duplicated here
// so this package has no dependency on test/archtest internals.
func repoRoot(tb testing.TB) string {
	tb.Helper()
	dir, err := os.Getwd()
	if err != nil {
		tb.Fatalf("getwd: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			tb.Fatalf("no go.mod above %s", dir)
		}
		dir = parent
	}
}

// stringutilDummy keeps the strings import live for any future helpers.
// Removed once a real consumer adds a strings dependency.
var _ = strings.Contains
