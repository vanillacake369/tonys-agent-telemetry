// Package textutil holds small, dependency-free string and integer helpers
// that multiple internal packages share. It is part of the PHASE3 shared
// kernel: any internal package may import it, but it must not import any
// other internal package. This boundary is enforced by
// test/archtest/dependency_test.go::TestKernelPackages_HaveNoInternalImports.
//
// Phase 1 of PHASE3_SPEC consolidates the following Phase-0 duplicates here:
//
//	internal/data/jsonl.go::truncate           → TruncateRunes
//	internal/tui/tab_dag.go::truncate          → TruncateRunesWithEllipsis
//	internal/tui/tab_dag.go::stripAnsiSeq      → StripANSI
//	internal/tui/layout.go::ClampInt           → Clamp
//	internal/tui/tab_dag.go::clampInt          → Clamp (same semantics)
package textutil

import (
	"strings"
	"unicode/utf8"
)

// TruncateRunes returns the first n runes of s. If s already fits in n
// runes, it is returned unchanged. No ellipsis is appended. Use
// TruncateRunesWithEllipsis if you want a visual marker.
//
// Rune-based (not byte-based) so UTF-8 multibyte characters cannot be
// cut mid-rune.
func TruncateRunes(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	runes := []rune(s)
	return string(runes[:n])
}

// TruncateRunesWithEllipsis returns the first n runes of s with "…"
// appended when truncation occurred. If s already fits in n runes, it
// is returned unchanged (no ellipsis added). When n <= 0, returns "".
//
// The ellipsis counts as one rune of visual width but is appended after
// the n-rune prefix, so the total displayed length is n+1 runes. Callers
// that need strict total width should reserve a rune of budget for the
// marker before calling.
func TruncateRunesWithEllipsis(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	runes := []rune(s)
	return string(runes[:n]) + "…"
}

// StripANSI removes ANSI CSI escape sequences (ESC[ ... <0x40-0x7e>) from s.
// Used by render-comparison tests and by truncation-by-visual-width logic
// that cannot trust styled string lengths. Does NOT handle non-CSI escapes
// (OSC, DCS, etc.), which are not produced by lipgloss in this codebase.
func StripANSI(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	i := 0
	for i < len(s) {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			j := i + 2
			for j < len(s) && (s[j] < 0x40 || s[j] > 0x7e) {
				j++
			}
			if j < len(s) {
				j++
			}
			i = j
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

// Clamp returns v clamped to the inclusive range [lo, hi]. If lo > hi the
// result is undefined (callers must pass a valid range).
func Clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
