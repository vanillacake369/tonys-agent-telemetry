package tui

// dag_render.go owns the per-view render helpers for the DAG tab:
// the traces list, the graph header summary, the span-detail screens,
// the search bar, help banner, and flash. Each function consumes the
// DAGTab state owned by tab_dag.go and produces a string for App.View
// to forward to the terminal. Extracted from tab_dag.go to isolate
// presentation code from layout (dag_layout.go) and state-machine.

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/telemetry"
	"github.com/vanillacake369/tonys-agent-telemetry/internal/shared/textutil"
)

// renderTracesView is the top-level list (k9s-style table).
func (d *DAGTab) renderTracesView() string {
	headerStyle := lipgloss.NewStyle().Bold(true).Foreground(colorDim)
	cursorStyle := lipgloss.NewStyle().Foreground(colorPrimary).Bold(true)
	dimStyle := lipgloss.NewStyle().Foreground(colorDim)

	var sb strings.Builder

	// Help banner — always visible so users know the available actions.
	sb.WriteString(d.renderHelp([]helpKey{
		{"Enter", "open trace"}, {"/", "search"}, {"6", "trends"}, {"5", "this tab"},
	}))
	sb.WriteString("\n")

	// Column layout (80-col safe):
	// #(4) STATUS(9) PRV(4) TRACE(24) SPANS(7) DEPTH(7) LAST(8)  ≈ 63 + cursor(2)
	sb.WriteString(headerStyle.Render(fmt.Sprintf("%-4s %-9s %-3s %-24s %-7s %-7s %s",
		"#", "STATUS", "PRV", "TRACE", "SPANS", "DEPTH", "LAST")))
	sb.WriteString("\n")
	sb.WriteString(dimStyle.Render(strings.Repeat("─", min(d.width, 90))))
	sb.WriteString("\n")

	// Visible window: derive height from panel dimensions.
	// Header = 2 lines (column header + separator), footer = 2 lines
	// (help + flash / blank line) → reserve 4 lines total.
	visibleRows := d.height - 4
	if visibleRows < 1 {
		visibleRows = 1
	}
	winEnd := d.traceOffset + visibleRows
	if winEnd > len(d.traces) {
		winEnd = len(d.traces)
	}
	for i := d.traceOffset; i < winEnd; i++ {
		t := d.traces[i]
		cursor := "  "
		// ProviderBadge is styled; render the plain-text columns separately
		// so the overall row can still be highlighted by cursorStyle.
		badge := ProviderBadge(t.System)
		row := fmt.Sprintf("%-4d %-9s %s %-24s %-7d %-7d %s",
			i+1,
			statusIcon(t.Status),
			badge,
			shortID(t.TraceID),
			t.SpanCount,
			t.MaxDepth,
			t.LastSeen.Local().Format("15:04:05"),
		)
		if i == d.traceCursor {
			cursor = cursorStyle.Render("▶ ")
			row = cursorStyle.Render(row)
		}
		sb.WriteString(cursor + row + "\n")
	}
	if winEnd < len(d.traces) {
		sb.WriteString(dimStyle.Render(fmt.Sprintf("  … %d more\n", len(d.traces)-winEnd)))
	}
	sb.WriteString("\n")
	sb.WriteString(d.renderHelp([]helpKey{
		{"j/k", "navigate"}, {"enter/l", "open graph"}, {"g/G", "top/bottom"},
	}))
	sb.WriteString(d.renderFlash())
	// TODO(span-cap): surface "(cap active)" in the title when len(d.spans) == resolveSpanCap().
	// Deferred because adding the conditional string costs ~10 LOC of layout arithmetic.
	return RenderPanel(fmt.Sprintf("Agent DAG · %d traces · %d spans", len(d.traces), len(d.spans)),
		sb.String(), d.width, max(3, d.height), true)
}

// renderGraphView gives the FULL panel width to the graph. Selected-node
// info is a single header line — the dedicated span-detail mode (Enter
// from graph view) shows full attributes, so there's no value in
// permanently consuming 40% of the screen for a right pane.
//
// This change was driven by user feedback: the right pane was squeezing
// the graph so much that every box got truncated with '›' clip markers,
// leaving wide empty padding on the right side.
func (d *DAGTab) renderGraphView() string {
	if len(d.flatNodes) == 0 {
		return RenderEmptyState("(no spans in this trace)", d.width, d.height)
	}

	// All inner content goes to the graph. d.width - 2 reserves room for
	// the surrounding panel border.
	contentBudget := d.width - 2
	if contentBudget < 20 {
		contentBudget = 20
	}

	// Header line: shows selected node summary inline, not in a side pane.
	header := d.renderSelectedSummary(contentBudget)

	graph := d.renderGraph(contentBudget)

	// Help banner: include g:overview so users discover the new mode.
	searchKeys := []helpKey{{"j/k", "select"}, {"enter/l", "detail"}, {"g", "overview"},
		{"y", "yank"}, {"e", "edit"}, {"/", "search"}, {"n/N", "next/prev match"},
		{"Esc", "back to list"}}
	graphViewBanner := lipgloss.NewStyle().Foreground(colorDim).Render(
		"Graph view · g: overview · /: search match · n/N: next/prev match · Esc: back to list")
	help := graphViewBanner + "\n" + d.renderHelp(searchKeys)

	searchBar := d.renderDAGSearchBar(contentBudget)
	body := header + "\n\n" + graph + "\n\n" + help + searchBar + d.renderFlash()

	return RenderPanel(
		fmt.Sprintf("Trace %s · %d nodes", shortID(d.activeTrace), len(d.flatNodes)),
		body,
		d.width, max(3, d.height), true)
}

// renderSelectedSummary returns a one-line summary of the currently-
// selected span. Trimmed to fit width so it never causes overflow.
func (d *DAGTab) renderSelectedSummary(width int) string {
	if d.nodeCursor >= len(d.flatNodes) {
		return ""
	}
	s := d.flatNodes[d.nodeCursor].Span
	labelStyle := lipgloss.NewStyle().Foreground(colorDim)
	valStyle := lipgloss.NewStyle().Foreground(colorText).Bold(true)

	parts := []string{
		labelStyle.Render("span:") + " " + valStyle.Render(shortID(s.SpanID)),
		labelStyle.Render("system:") + " " + valStyle.Render(s.System),
	}
	if s.Model != "" {
		parts = append(parts, labelStyle.Render("model:")+" "+valStyle.Render(s.Model))
	}
	if s.InputTokens > 0 || s.OutputTokens > 0 {
		parts = append(parts, labelStyle.Render("tokens:")+" "+valStyle.Render(fmtTokens(s.InputTokens, s.OutputTokens)))
	}
	if tool := s.Attrs["gen_ai.tool.name"]; tool != "" {
		parts = append(parts, labelStyle.Render("tool:")+" "+valStyle.Render(tool))
	}
	line := strings.Join(parts, "  ·  ")
	// Hard clip so a long model name can't blow up the header.
	if w := len([]rune(textutil.StripANSI(line))); w > width {
		// Aggressive truncate: keep ANSI styling intact for the visible
		// prefix is too fiddly; just truncate to plain runes.
		plain := []rune(textutil.StripANSI(line))
		line = string(plain[:width-1]) + "›"
	}
	return line
}

// renderSpanView is the full-screen detail of a selected span.
func (d *DAGTab) renderSpanView() string {
	if d.nodeCursor >= len(d.flatNodes) {
		d.mode = dagViewGraph
		return d.renderGraphView()
	}
	s := d.flatNodes[d.nodeCursor].Span
	body := d.renderSpanFull(s)
	help := d.renderHelp([]helpKey{
		{"y", "yank JSON"}, {"e", "edit copy in \\$EDITOR"}, {"esc/h", "back to graph"},
	})
	return RenderPanel(
		fmt.Sprintf("Span %s · %s", shortID(s.SpanID), s.System),
		body+"\n\n"+help+d.renderFlash(),
		d.width, max(3, d.height), true)
}


// (renderSelectedSpanCompact removed — dead code since the graph view
// dropped its right pane in favour of the inline header summary.)

// renderSpanFull renders all known fields and attributes of a span.
func (d *DAGTab) renderSpanFull(s telemetry.Span) string {
	titleStyle := lipgloss.NewStyle().Bold(true).Foreground(colorPrimary)
	labelStyle := lipgloss.NewStyle().Foreground(colorDim)
	valStyle := lipgloss.NewStyle().Foreground(colorText)

	var sb strings.Builder
	sb.WriteString(titleStyle.Render("Identity"))
	sb.WriteString("\n")
	sb.WriteString(fmt.Sprintf("%s %s\n", labelStyle.Render("  trace_id "), valStyle.Render(s.TraceID)))
	sb.WriteString(fmt.Sprintf("%s %s\n", labelStyle.Render("  span_id  "), valStyle.Render(s.SpanID)))
	sb.WriteString(fmt.Sprintf("%s %s\n", labelStyle.Render("  parent   "), valStyle.Render(s.ParentSpanID)))
	sb.WriteString("\n")

	sb.WriteString(titleStyle.Render("GenAI"))
	sb.WriteString("\n")
	sb.WriteString(fmt.Sprintf("%s %s\n", labelStyle.Render("  system   "), valStyle.Render(s.System)))
	sb.WriteString(fmt.Sprintf("%s %s\n", labelStyle.Render("  model    "), valStyle.Render(s.Model)))
	sb.WriteString(fmt.Sprintf("%s %d / %d\n", labelStyle.Render("  tokens   "), s.InputTokens, s.OutputTokens))
	sb.WriteString(fmt.Sprintf("%s %s\n", labelStyle.Render("  status   "), valStyle.Render(s.Status)))
	sb.WriteString("\n")

	sb.WriteString(titleStyle.Render("Timing"))
	sb.WriteString("\n")
	if !s.StartTime.IsZero() {
		sb.WriteString(fmt.Sprintf("%s %s\n", labelStyle.Render("  start    "), valStyle.Render(s.StartTime.Local().Format(time.RFC3339))))
	}
	if !s.EndTime.IsZero() {
		sb.WriteString(fmt.Sprintf("%s %s\n", labelStyle.Render("  end      "), valStyle.Render(s.EndTime.Local().Format(time.RFC3339))))
		if d := s.Duration(); d > 0 {
			sb.WriteString(fmt.Sprintf("%s %s\n", labelStyle.Render("  duration "), valStyle.Render(d.String())))
		}
	}
	sb.WriteString("\n")

	sb.WriteString(titleStyle.Render("Attributes"))
	sb.WriteString("\n")
	keys := make([]string, 0, len(s.Attrs))
	for k := range s.Attrs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		sb.WriteString(fmt.Sprintf("  %s %s\n",
			labelStyle.Render(fmt.Sprintf("%-28s", k)),
			valStyle.Render(s.Attrs[k])))
	}
	return sb.String()
}

type helpKey struct{ k, d string }

func (d *DAGTab) renderHelp(keys []helpKey) string {
	keyStyle := lipgloss.NewStyle().Foreground(colorSuccess).Bold(true)
	descStyle := lipgloss.NewStyle().Foreground(colorDim)
	var parts []string
	for _, kp := range keys {
		parts = append(parts, keyStyle.Render("<"+kp.k+">")+" "+descStyle.Render(kp.d))
	}
	return strings.Join(parts, "  ")
}

// renderDAGSearchBar renders the "/" search prompt + active query info
// at the bottom of the graph view.
//
// Three states:
//   - Typing:          /<buf>_
//   - Confirmed/match: /<query>  match X of Y  (n/N navigate · Esc clear)
//   - Confirmed/empty: /<query>  no matches  (Esc clear)
func (d *DAGTab) renderDAGSearchBar(width int) string {
	if d.dagSearchInputting {
		prompt := lipgloss.NewStyle().Foreground(colorPrimary).Bold(true).Render("/")
		cursor := lipgloss.NewStyle().Foreground(colorPrimary).Render("_")
		return "\n" + prompt + d.dagSearchBuf + cursor
	}
	if d.dagSearchActive && d.dagSearchQuery != "" {
		style := lipgloss.NewStyle().Foreground(colorStatusInfo)
		var bar string
		if len(d.dagSearchMatches) > 0 {
			bar = fmt.Sprintf("/%s  match %d of %d  (n/N navigate · Esc clear)",
				d.dagSearchQuery, d.dagSearchIdx+1, len(d.dagSearchMatches))
		} else {
			bar = fmt.Sprintf("/%s  no matches  (Esc clear)", d.dagSearchQuery)
		}
		return "\n" + style.Render(bar)
	}
	return ""
}

func (d *DAGTab) renderFlash() string {
	if d.flash == "" || time.Now().After(d.flashUntil) {
		return ""
	}
	style := lipgloss.NewStyle().Foreground(colorSuccess).Italic(true)
	return "\n" + style.Render(d.flash)
}
