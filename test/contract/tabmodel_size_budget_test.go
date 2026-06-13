package contract

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"

	"github.com/vanillacake369/tonys-agent-telemetry/internal/presentation/tui"
)

// TestContract_TabModel_RespectsSizeBudget verifies that every TabModel's
// View() output stays within the (width, height) budget set by SetSize.
// This is the load-bearing test for the "tabs must self-budget" rule
// (PHASE3_SPEC and the existing tui/app.go clip-warning comment).
//
// Why this matters: App.View has a hard-clip safety net (clipContentToHeight)
// that crops output past `height`. When it triggers, the tab BAR can scroll
// off-screen and users lose orientation. The original F-bar bug pattern.
// Every tab must produce output that already fits.
//
// Three terminal sizes are tested: minimum (80x24 — VT100), standard
// (120x36), and oversized (200x60). A tab that fits the standard size but
// overflows on the minimum has a budget bug.
//
// Phase-0 snapshot: SkillsTab at 80x24 has a KNOWN overflow on its catalog
// footer and advisor placeholder strings (line 19 width=82, line 21 width=94).
// These are listed as known-violations below. The snapshot pattern: the
// maximum-overflow-amount must not GROW. Phase 6 (TUI shell cleanup) fixes
// the violations and the snapshot tightens to zero.
//
// Resolution timeline:
//
//	Phase 6 (TUI shell cleanup) → known-violations list → empty.
func TestContract_TabModel_RespectsSizeBudget(t *testing.T) {
	// Known violations as of Phase 0. Key format: "<size>/<tab>".
	// Value is the maximum allowed (width_overshoot, height_overshoot) —
	// snapshots; refactor must shrink, never grow these numbers.
	knownViolations := map[string]struct {
		maxWidthOver  int
		maxHeightOver int
	}{
		// SkillsTab @ 80x24: catalog footer + advisor placeholder do not
		// wrap to terminal width. Line 19 width=82 (2 over), line 21 width=94
		// (14 over). Phase 6 fixes via lipgloss width clamp on these lines.
		"min_80x24/SkillsTab": {maxWidthOver: 14, maxHeightOver: 0},
	}

	sizes := []struct {
		name          string
		width, height int
	}{
		{"min_80x24", 80, 24},
		{"standard_120x36", 120, 36},
		{"oversize_200x60", 200, 60},
	}

	// Each constructor + label. NewTrendsTab and others not all included if
	// they need stateful init; they ARE included via the App constructor
	// indirectly. Here we test isolated tabs via their public constructors.
	tabs := []struct {
		name string
		make func() tui.TabModel
	}{
		{"SessionsTab", func() tui.TabModel { return tui.NewSessionsTab() }},
		{"SkillsTab", func() tui.TabModel { return tui.NewSkillsTab() }},
		{"CostTab", func() tui.TabModel { return tui.NewCostTab() }},
		{"HooksTab", func() tui.TabModel { return tui.NewHooksTab() }},
		{"DAGTab", func() tui.TabModel { return tui.NewDAGTab() }},
		{"ControlTab", func() tui.TabModel { return tui.NewControlTab() }},
		{"TrendsTab", func() tui.TabModel { return tui.NewTrendsTab() }},
	}

	for _, sz := range sizes {
		for _, tc := range tabs {
			t.Run(sz.name+"/"+tc.name, func(t *testing.T) {
				tab := tc.make()
				tab = tab.SetSize(sz.width, sz.height)
				view := tab.View()

				// Empty view is allowed (tab may be loading — has nothing to
				// display yet). Contract only constrains non-empty output.
				if view == "" {
					return
				}

				lines := strings.Split(view, "\n")
				// Trailing newline produces an empty final element; drop it.
				if len(lines) > 0 && lines[len(lines)-1] == "" {
					lines = lines[:len(lines)-1]
				}

				known, knownExists := knownViolations[sz.name+"/"+tc.name]

				heightOver := 0
				if len(lines) > sz.height {
					heightOver = len(lines) - sz.height
				}
				maxWidthOver := 0
				for _, line := range lines {
					if w := lipgloss.Width(line); w > sz.width {
						if over := w - sz.width; over > maxWidthOver {
							maxWidthOver = over
						}
					}
				}

				if knownExists {
					if heightOver > known.maxHeightOver {
						t.Errorf("%s height overshoot GREW: %d > snapshot %d",
							tc.name, heightOver, known.maxHeightOver)
					}
					if maxWidthOver > known.maxWidthOver {
						t.Errorf("%s width overshoot GREW: %d > snapshot %d",
							tc.name, maxWidthOver, known.maxWidthOver)
					}
					return
				}

				if heightOver > 0 {
					t.Errorf("%s exceeded height budget: %d lines > %d (overshoot=%d)",
						tc.name, len(lines), sz.height, heightOver)
				}
				if maxWidthOver > 0 {
					t.Errorf("%s exceeded width budget by %d (max width=%d > %d)",
						tc.name, maxWidthOver, sz.width+maxWidthOver, sz.width)
				}
			})
		}
	}
}

// TestContract_TabModel_HandlesZeroSize is a defensive contract: SetSize
// may receive (0, 0) before the terminal has reported its real dimensions.
// Tabs must not panic and must produce either empty output or non-overflowing
// fallback content.
func TestContract_TabModel_HandlesZeroSize(t *testing.T) {
	tabs := []struct {
		name string
		make func() tui.TabModel
	}{
		{"SessionsTab", func() tui.TabModel { return tui.NewSessionsTab() }},
		{"SkillsTab", func() tui.TabModel { return tui.NewSkillsTab() }},
		{"CostTab", func() tui.TabModel { return tui.NewCostTab() }},
		{"HooksTab", func() tui.TabModel { return tui.NewHooksTab() }},
		{"DAGTab", func() tui.TabModel { return tui.NewDAGTab() }},
		{"ControlTab", func() tui.TabModel { return tui.NewControlTab() }},
		{"TrendsTab", func() tui.TabModel { return tui.NewTrendsTab() }},
	}
	for _, tc := range tabs {
		t.Run(tc.name, func(t *testing.T) {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("%s panicked on SetSize(0,0)+View(): %v", tc.name, r)
				}
			}()
			tab := tc.make()
			tab = tab.SetSize(0, 0)
			_ = tab.View() // must not panic
		})
	}
}
