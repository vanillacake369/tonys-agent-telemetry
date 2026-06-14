package tui

import (
	"sort"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/telemetry"
)

// SpanCollectedMsg is sent by main.go for a single Span. Kept for the
// hot-path (live single events).
type SpanCollectedMsg struct {
	Span telemetry.Span
}

// SpanBatchMsg is sent by main.go for bursts of Spans (notably backfill
// from JSONL files containing thousands of records).
type SpanBatchMsg struct {
	Spans []telemetry.Span
}

// dagViewMode tracks which sub-view the DAG tab is showing. The user
// drills in (Enter / l) and out (Esc / h) through three levels:
//
//	traces  → graph    → span detail
//	(list)    (select)   (full attrs)
//	           ↕ g
//	         overview   (compact one-line-per-span tree)
//
// Inspired by k9s's master-detail navigation pattern.
type dagViewMode int

const (
	dagViewTraces dagViewMode = iota
	dagViewGraph
	dagViewSpan
	dagViewOverview // compact tree; g toggles between graph and overview
)

// DAGTab visualizes collected Spans as a navigable graph rather than the
// previous nested-stack indent tree.
type DAGTab struct {
	width, height int
	spans         []telemetry.Span

	mode dagViewMode

	// trace-list state
	traces      []traceEntry
	traceCursor int
	traceOffset int // scroll offset: index of first visible row

	// graph state (only meaningful when mode >= dagViewGraph)
	activeTrace string
	flatNodes   []*telemetry.SpanNode
	nodeCursor  int

	// graph render cache — invalidated when any of the cache-key fields
	// change (trace selected, spans added, cursor moved, panel resized).
	// Without this, large traces re-render on every keystroke and freeze
	// the UI thread for hundreds of ms.
	graphCache    string
	graphCacheKey string

	// overview mode state (mode=dagViewOverview)
	overviewLines  []overviewLine // pre-rendered per-line metadata
	overviewCursor int            // selected line index in overview

	// in-graph search state (mode=dagViewGraph)
	dagSearchInputting bool   // true while user is typing the search query
	dagSearchActive    bool   // true when a confirmed query is being applied
	dagSearchQuery     string // confirmed query (after Enter)
	dagSearchBuf       string // characters typed so far (before Enter)
	dagSearchMatches   []int  // flatNodes indices that match the query
	dagSearchIdx       int    // current position in dagSearchMatches (n/N nav)

	// flash message — shown briefly at the bottom (e.g. "yanked!")
	flash      string
	flashUntil time.Time
}

type traceEntry struct {
	TraceID   string
	System    string
	SpanCount int
	MaxDepth  int
	Status    string
	LastSeen  time.Time
}

// NewDAGTab returns an initialized DAGTab.
func NewDAGTab() *DAGTab { return &DAGTab{} }

// Spans returns the current accumulated span slice.
// This getter is required by AdvisorPipeline (ι-2) to read spans without
// reaching into DAGTab internals from app.go.
func (d *DAGTab) Spans() []telemetry.Span { return d.spans }

func (d *DAGTab) Init() tea.Cmd { return nil }

func (d *DAGTab) Update(msg tea.Msg) (TabModel, tea.Cmd) {
	switch msg := msg.(type) {
	case SpanCollectedMsg:
		d.spans = append(d.spans, msg.Span)
		d.spans = capSpans(d.spans, resolveSpanCap())
		d.rebuildTraces()
		d.refreshActiveGraph()
		return d, nil
	case SpanBatchMsg:
		d.spans = append(d.spans, msg.Spans...)
		// Cap AFTER appending so a single huge batch still respects the limit.
		d.spans = capSpans(d.spans, resolveSpanCap())
		d.rebuildTraces()
		d.refreshActiveGraph()
		return d, nil
	case tea.KeyMsg:
		return d.handleKey(msg)
	}
	return d, nil
}

func (d *DAGTab) handleKey(msg tea.KeyMsg) (TabModel, tea.Cmd) {
	switch d.mode {
	case dagViewTraces:
		return d.handleKeyTraces(msg)
	case dagViewGraph:
		return d.handleKeyGraph(msg)
	case dagViewSpan:
		return d.handleKeySpan(msg)
	case dagViewOverview:
		return d.handleKeyOverview(msg)
	}
	return d, nil
}

func (d *DAGTab) handleKeyTraces(msg tea.KeyMsg) (TabModel, tea.Cmd) {
	switch s := msg.String(); s {
	case "j", "down":
		if len(d.traces) > 0 && d.traceCursor < len(d.traces)-1 {
			d.traceCursor++
			d.clampTraceOffset()
		}
	case "k", "up":
		if d.traceCursor > 0 {
			d.traceCursor--
			d.clampTraceOffset()
		}
	case "enter", "l", "right":
		if len(d.traces) > 0 {
			d.activeTrace = d.traces[d.traceCursor].TraceID
			d.flatNodes = d.flattenTrace(d.activeTrace)
			d.nodeCursor = 0
			d.mode = dagViewGraph
		}
	case "g":
		d.traceCursor = 0
		d.clampTraceOffset()
	case "G":
		if len(d.traces) > 0 {
			d.traceCursor = len(d.traces) - 1
			d.clampTraceOffset()
		}
	}
	return d, nil
}

// clampTraceOffset adjusts traceOffset so traceCursor stays within the
// visible window. Window height is derived from d.height minus fixed
// header/footer reservations (2 header lines + 2 footer lines = 4).
func (d *DAGTab) clampTraceOffset() {
	visibleRows := d.height - 4
	if visibleRows < 1 {
		visibleRows = 1
	}
	// Scroll down: cursor past bottom of window.
	if d.traceCursor >= d.traceOffset+visibleRows {
		d.traceOffset = d.traceCursor - visibleRows + 1
	}
	// Scroll up: cursor above top of window.
	if d.traceCursor < d.traceOffset {
		d.traceOffset = d.traceCursor
	}
}

// TODO(refactor): cyclomatic complexity 26 (limit 25). Just over —
// would naturally drop below if the in-graph search input branch were
// extracted into handleSearchInputKey. Deferred until the next UX
// touch on the search affordance.
//
//nolint:gocyclo // see TODO above
func (d *DAGTab) handleKeyGraph(msg tea.KeyMsg) (TabModel, tea.Cmd) {
	// ── In-graph search input mode ──────────────────────────────────────────
	if d.dagSearchInputting {
		switch msg.Type {
		case tea.KeyEscape:
			// Cancel search without changing query.
			d.dagSearchInputting = false
			d.dagSearchBuf = ""
		case tea.KeyEnter:
			// Confirm query.
			d.dagSearchInputting = false
			d.dagSearchQuery = d.dagSearchBuf
			d.dagSearchBuf = ""
			d.dagSearchActive = d.dagSearchQuery != ""
			d.rebuildSearchMatches()
			d.dagSearchIdx = 0
			// Jump cursor to first match.
			if len(d.dagSearchMatches) > 0 {
				d.nodeCursor = d.dagSearchMatches[0]
			}
			// Invalidate render cache so highlights appear.
			d.graphCache = ""
			d.graphCacheKey = ""
		case tea.KeyBackspace, tea.KeyDelete:
			if len(d.dagSearchBuf) > 0 {
				r := []rune(d.dagSearchBuf)
				d.dagSearchBuf = string(r[:len(r)-1])
			}
		default:
			d.dagSearchBuf += msg.String()
		}
		return d, nil
	}

	switch s := msg.String(); s {
	case "j", "down":
		if d.nodeCursor < len(d.flatNodes)-1 {
			d.nodeCursor++
		}
	case "k", "up":
		if d.nodeCursor > 0 {
			d.nodeCursor--
		}
	case "enter", "l", "right":
		if len(d.flatNodes) > 0 {
			d.mode = dagViewSpan
		}
	case "esc", "h", "left":
		// If a search is active, clear it first. Second Esc goes back to traces.
		if d.dagSearchActive {
			d.dagSearchActive = false
			d.dagSearchQuery = ""
			d.dagSearchMatches = nil
			d.graphCache = ""
			d.graphCacheKey = ""
		} else {
			d.mode = dagViewTraces
		}
	case "/":
		// Enter search input mode.
		d.dagSearchInputting = true
		d.dagSearchBuf = d.dagSearchQuery // pre-fill with last query
	case "n":
		// Next match.
		if len(d.dagSearchMatches) > 0 {
			d.dagSearchIdx = (d.dagSearchIdx + 1) % len(d.dagSearchMatches)
			d.nodeCursor = d.dagSearchMatches[d.dagSearchIdx]
			d.graphCache = ""
			d.graphCacheKey = ""
		}
	case "N":
		// Previous match.
		if len(d.dagSearchMatches) > 0 {
			d.dagSearchIdx = (d.dagSearchIdx - 1 + len(d.dagSearchMatches)) % len(d.dagSearchMatches)
			d.nodeCursor = d.dagSearchMatches[d.dagSearchIdx]
			d.graphCache = ""
			d.graphCacheKey = ""
		}
	case "y":
		if len(d.flatNodes) > 0 {
			return d, d.yankCmd(d.flatNodes[d.nodeCursor].Span)
		}
	case "e":
		if len(d.flatNodes) > 0 {
			return d, d.editCmd(d.flatNodes[d.nodeCursor].Span)
		}
	case "g":
		// Toggle compact overview mode.
		d.overviewLines = buildOverviewLines(d.flatNodes)
		d.overviewCursor = 0
		d.mode = dagViewOverview
	case "r":
		// Failsafe: clear the render cache so the next View() recomputes.
		// Useful if a terminal-multiplexer pane resize was missed.
		d.graphCache = ""
		d.graphCacheKey = ""
	}
	return d, nil
}

// rebuildSearchMatches populates d.dagSearchMatches with the flatNodes
// indices that match the current dagSearchQuery.
func (d *DAGTab) rebuildSearchMatches() {
	d.dagSearchMatches = nil
	for i, n := range d.flatNodes {
		if MatchNode(n, d.dagSearchQuery) {
			d.dagSearchMatches = append(d.dagSearchMatches, i)
		}
	}
}

func (d *DAGTab) handleKeySpan(msg tea.KeyMsg) (TabModel, tea.Cmd) {
	switch s := msg.String(); s {
	case "esc", "h", "left":
		d.mode = dagViewGraph
	case "y":
		if len(d.flatNodes) > 0 {
			return d, d.yankCmd(d.flatNodes[d.nodeCursor].Span)
		}
	case "e":
		if len(d.flatNodes) > 0 {
			return d, d.editCmd(d.flatNodes[d.nodeCursor].Span)
		}
	}
	return d, nil
}

// SetSize implements TabModel. Resets the render cache so the next View()
// reflows the graph for the new dimensions — critical for tmux/zellij
// pane resizes which arrive as WindowSizeMsg → propagateSize → SetSize.
func (d *DAGTab) SetSize(width, height int) TabModel {
	if width != d.width || height != d.height {
		d.graphCache = ""
		d.graphCacheKey = ""
	}
	d.width = width
	d.height = height
	return d
}

// rebuildTraces aggregates per-trace metadata from the current span slice.
// Cheap O(N) walk; called after each batch arrives.
// Spans with an empty TraceID or SpanID are skipped — they cannot be grouped
// into a meaningful trace and would produce blank rows in the trace list.
func (d *DAGTab) rebuildTraces() {
	idx := make(map[string]*traceEntry)
	for _, s := range d.spans {
		if s.TraceID == "" || s.SpanID == "" {
			continue // reject zero-value / malformed spans (α-3 safety gate)
		}
		t, ok := idx[s.TraceID]
		if !ok {
			t = &traceEntry{TraceID: s.TraceID, System: s.System, Status: "done"}
			idx[s.TraceID] = t
		}
		t.SpanCount++
		if s.System != "" && t.System == "" {
			t.System = s.System
		}
		if s.Status == "running" && t.Status != "error" {
			t.Status = "running"
		}
		if s.Status == "error" {
			t.Status = "error"
		}
		if s.StartTime.After(t.LastSeen) {
			t.LastSeen = s.StartTime
		}
	}
	// MaxDepth from trees.
	trees := telemetry.BuildTrees(d.spans)
	for traceID, root := range trees {
		if entry, ok := idx[traceID]; ok {
			_, d := treeStats(root)
			entry.MaxDepth = d
		}
	}

	traces := make([]traceEntry, 0, len(idx))
	for _, t := range idx {
		traces = append(traces, *t)
	}
	sort.SliceStable(traces, func(i, j int) bool {
		ti := traces[i].LastSeen
		tj := traces[j].LastSeen
		if ti.IsZero() != tj.IsZero() {
			return !ti.IsZero()
		}
		return ti.After(tj)
	})
	d.traces = traces
	if d.traceCursor >= len(d.traces) {
		d.traceCursor = 0
	}
}

// refreshActiveGraph re-flattens the active trace so the graph view
// reflects spans that arrived after the user drilled in. Without this,
// d.flatNodes captured at drill-in time stays stale until the user
// escapes and re-enters — making live ingest invisible mid-trace.
//
// nodeCursor is clamped to the new bound so cursors past end of the
// post-refresh slice snap to the last node rather than panicking on
// View(). If activeTrace disappeared from the trace set (theoretical;
// cap eviction), flatNodes ends up nil and cursor resets to 0.
func (d *DAGTab) refreshActiveGraph() {
	if d.activeTrace == "" {
		return
	}
	d.flatNodes = d.flattenTrace(d.activeTrace)
	if d.nodeCursor >= len(d.flatNodes) {
		d.nodeCursor = len(d.flatNodes) - 1
	}
	if d.nodeCursor < 0 {
		d.nodeCursor = 0
	}
}

// flattenTrace returns the spans of one trace in depth-first order so the
// graph view can address each by its row index for cursor navigation.
// Uses BuildForests so traces with multiple orphan roots are fully visible
// (BuildTrees would silently keep only one root per trace).
func (d *DAGTab) flattenTrace(traceID string) []*telemetry.SpanNode {
	traceSpans := make([]telemetry.Span, 0)
	for _, s := range d.spans {
		if s.TraceID == traceID {
			traceSpans = append(traceSpans, s)
		}
	}
	forests := telemetry.BuildForests(traceSpans)
	var out []*telemetry.SpanNode
	var walk func(n *telemetry.SpanNode)
	walk = func(n *telemetry.SpanNode) {
		if n == nil {
			return
		}
		out = append(out, n)
		for _, c := range n.Children {
			walk(c)
		}
	}
	for _, root := range forests[traceID] {
		walk(root)
	}
	return out
}

// yankCmd writes the span JSON to the clipboard via pbcopy / xclip /
// wl-copy. The flash message confirms the operation.
// (IO side-effects extracted to dag_io.go — yankCmd, editCmd,
// buildEditCommand, clipboardCopy, flashMsg.)

func (d *DAGTab) View() string {
	if d.width == 0 {
		return ""
	}
	if len(d.spans) == 0 {
		content := RenderProviderEmptyState()
		return RenderPanel("Agent DAG · waiting for spans", content, d.width, max(3, d.height), true)
	}

	switch d.mode {
	case dagViewTraces:
		return d.renderTracesView()
	case dagViewGraph:
		return d.renderGraphView()
	case dagViewSpan:
		return d.renderSpanView()
	case dagViewOverview:
		return d.renderOverviewView()
	}
	return ""
}

// (Format helpers extracted to dag_format.go — statusIcon, shortID,
// treeStats, nodeLabel, fmtTokens, compactInt.)
