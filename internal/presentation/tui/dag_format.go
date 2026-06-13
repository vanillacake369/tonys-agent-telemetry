package tui

// dag_format.go owns the small pure-function formatters used by the DAG
// tab's render paths: status icons, short IDs, token counts, tree stats.
// Extracted from tab_dag.go to keep that file focused on state + render
// orchestration and to make these formatters trivially testable.

import (
	"fmt"

	"github.com/charmbracelet/lipgloss"

	"github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/telemetry"
)

// statusIcon renders a status string with the canonical SSoT color from colors.go.
func statusIcon(status string) string {
	s := telemetry.Span{Status: status}
	c := StatusColor(s)
	switch status {
	case "running":
		return lipgloss.NewStyle().Foreground(c).Render("▶ running")
	case "error":
		return lipgloss.NewStyle().Foreground(c).Render("✗ error")
	default:
		return lipgloss.NewStyle().Foreground(c).Render("✓ done")
	}
}

// shortID returns the first 8 chars of a SpanID/TraceID followed by … when
// the original exceeds 12 chars; otherwise returns the input unchanged.
func shortID(id string) string {
	if len(id) <= 12 {
		return id
	}
	return id[:8] + "…"
}

// treeStats counts spans + max depth in a tree.
func treeStats(node *telemetry.SpanNode) (count, depth int) {
	if node == nil {
		return 0, 0
	}
	count = 1
	maxChild := 0
	for _, c := range node.Children {
		cc, cd := treeStats(c)
		count += cc
		if cd > maxChild {
			maxChild = cd
		}
	}
	depth = 1 + maxChild
	return
}

// nodeLabel returns a short, human-readable label for a span. Prefers
// semantic info (tool/operation + token totals) over the long opaque ID.
func nodeLabel(s telemetry.Span) string {
	tool := s.Attrs["gen_ai.tool.name"]
	op := s.Attrs["gen_ai.operation.name"]
	var head string
	switch {
	case tool != "":
		head = tool
	case op != "":
		head = op
	default:
		head = "span"
	}
	if s.InputTokens > 0 || s.OutputTokens > 0 {
		return fmt.Sprintf("%s %s", head, fmtTokens(s.InputTokens, s.OutputTokens))
	}
	return fmt.Sprintf("%s %s", head, shortID(s.SpanID))
}

// fmtTokens renders an input/output pair compactly (uses k suffix for ≥1000).
func fmtTokens(in, out int) string {
	return compactInt(in) + "/" + compactInt(out)
}

func compactInt(n int) string {
	if n >= 1000 {
		if n >= 100000 {
			return fmt.Sprintf("%dk", n/1000)
		}
		return fmt.Sprintf("%.1fk", float64(n)/1000)
	}
	return fmt.Sprintf("%d", n)
}
