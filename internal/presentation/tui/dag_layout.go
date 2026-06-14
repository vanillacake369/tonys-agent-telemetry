package tui

// dag_layout.go owns the chain-aware 2D grid layout engine + the
// rune-grid drawing primitives that the DAG tab uses to render a trace
// as an n8n/airflow-style graph (boxes connected by elbows). Split out
// of tab_dag.go to isolate this 400-LOC algorithm from the surrounding
// state-machine + render-orchestration code.
//
// Responsibilities:
//   - renderGraph: the main layout pass (chain-aware column assignment,
//     windowing, box-size adaptation, per-row styling, cache key)
//   - drawBox / drawChainConnector / drawConnectorGroup: rune-grid
//     primitives that fill cells with box-drawing characters
//   - clipLinesToWidth: hard-cap fail-safe for deep chains
//   - gridPos / childRow: small types local to the layout pass
//
// The cache (d.graphCache + d.graphCacheKey on DAGTab) is invalidated
// by the state-machine helpers in tab_dag.go when navigation moves the
// cursor or search state changes; this file does not own invalidation.

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/telemetry"
	"github.com/vanillacake369/tonys-agent-telemetry/internal/shared/textutil"
)

// maxVisibleNodes caps how many spans are rendered at once. The grid +
// per-line lipgloss styling is O(N), so unbounded N freezes the UI on
// 5000+ span traces. The user navigates the full trace by sliding the
// window via j/k; cursor stays roughly 1/3 down the viewport.
const maxVisibleNodes = 50

// renderGraph draws the trace as a true 2D DAG with box nodes connected
// by L-shaped elbow connectors.
//
// Layout (n8n-style, not "col=depth"):
//
//	Single-child links stay in the SAME column → chain reads top-down,
//	  one node per row, like an n8n linear workflow.
//	Multi-child branches fan out to the next column → siblings stack
//	  vertically at col+1, parent's trunk fans into each.
//
// This avoids the diagonal staircase that pure col=depth produces for
// long Claude tool chains (which would overflow the terminal width
// after ~6 levels).
//
// TODO(refactor): cyclomatic complexity 71 (limit 25). Split positions /
// colorRanges computation from grid styling into separate helpers
// (renderGraphLayout + renderGraphStyle). Tracked as a P1 follow-up
// alongside the renderGraph O(M·N) optimisation in MEMORY.md.
//
//nolint:gocyclo // see TODO above
func (d *DAGTab) renderGraph(width int) string {
	if len(d.flatNodes) == 0 {
		return ""
	}

	// Cache hit: same trace, same cursor, same width, same search state → reuse last render.
	cacheKey := fmt.Sprintf("%s|n=%d|c=%d|w=%d|q=%s",
		d.activeTrace, len(d.flatNodes), d.nodeCursor, width, d.dagSearchQuery)
	if d.graphCache != "" && d.graphCacheKey == cacheKey {
		return d.graphCache
	}

	// Chain-aware layout. Walk the forest; a single-child link inherits
	// the parent's column (vertical chain), while a multi-child branch
	// pushes every child to col+1 (horizontal fanout, vertically stacked
	// by visit order).
	idSet := map[string]bool{}
	for _, n := range d.flatNodes {
		idSet[n.Span.SpanID] = true
	}
	var positions []gridPos
	posByID := make(map[string]int, len(d.flatNodes))
	maxCol := 0
	nextRow := 0
	var visit func(*telemetry.SpanNode, int)
	visit = func(n *telemetry.SpanNode, col int) {
		if col > maxCol {
			maxCol = col
		}
		positions = append(positions, gridPos{col: col, row: nextRow, node: n})
		posByID[n.Span.SpanID] = len(positions) - 1
		nextRow++
		switch len(n.Children) {
		case 0:
			// leaf
		case 1:
			visit(n.Children[0], col) // chain — same column
		default:
			for _, c := range n.Children {
				visit(c, col+1) // branch — all siblings to col+1
			}
		}
	}
	// Top-level roots: walk those whose parent isn't in this trace.
	for _, n := range d.flatNodes {
		if _, seen := posByID[n.Span.SpanID]; seen {
			continue
		}
		if n.Span.ParentSpanID == "" || !idSet[n.Span.ParentSpanID] {
			if len(positions) > 0 {
				nextRow++ // blank row between separate root subtrees
			}
			visit(n, 0)
		}
	}

	// Windowing: render only the chunk around the cursor. Cursor sits
	// at ~1/3 down the visible window so the user sees both context
	// above and what's coming below.
	totalNodes := len(positions)
	winStart := d.nodeCursor - maxVisibleNodes/3
	if winStart < 0 {
		winStart = 0
	}
	winEnd := winStart + maxVisibleNodes
	if winEnd > totalNodes {
		winEnd = totalNodes
		winStart = winEnd - maxVisibleNodes
		if winStart < 0 {
			winStart = 0
		}
	}
	windowPositions := positions[winStart:winEnd]
	if len(windowPositions) == 0 {
		return ""
	}
	// Re-anchor row indices so the window starts at row 0.
	baseRow := windowPositions[0].row
	winPosByID := make(map[string]int, len(windowPositions))
	for i := range windowPositions {
		windowPositions[i].row -= baseRow
		winPosByID[windowPositions[i].node.Span.SpanID] = i
	}
	positions = windowPositions
	posByID = winPosByID
	// Recompute maxCol within the window.
	maxCol = 0
	for _, p := range positions {
		if p.col > maxCol {
			maxCol = p.col
		}
	}

	// Box dimensions adapt to panel width. Lower bound is 8 chars so even
	// 6-deep DAGs fit in 80-col terminals; the label degrades gracefully
	// ("chat", "Bash", "Read"…) at this size and the dedicated span-detail
	// view (Enter) carries the full attribute set anyway. Also, hgap
	// shrinks alongside nodeW: a 22-char box needs a 4-char elbow to look
	// right, but a 9-char box can settle for a 2-char elbow without losing
	// the visual `─→`.
	const (
		nodeH      = 3
		vgap       = 1
		nodeWMin   = 8
		nodeWIdeal = 22
		hgapMax    = 4
		hgapMin    = 2
	)
	nodeW := nodeWIdeal
	hgap := hgapMax
	if width > 0 {
		fitCols := maxCol + 1
		// Try ideal first, then shrink box + gap together until the
		// natural grid width fits the panel.
		for nodeW > nodeWMin {
			gw := fitCols*nodeW + maxCol*hgap
			if gw <= width-2 { // -2 for the "  " cursor prefix
				break
			}
			nodeW--
			if nodeW <= 14 && hgap > hgapMin {
				hgap = hgapMin // collapse the elbow gap on tight layouts
			}
		}
	}
	pitchX := nodeW + hgap
	pitchY := nodeH + vgap

	// gridH must derive from the LAST occupied row (positions are sparse
	// when orphan-subtree gaps insert blank rows), not len(positions).
	maxRow := 0
	for _, p := range positions {
		if p.row > maxRow {
			maxRow = p.row
		}
	}
	gridW := (maxCol+1)*pitchX - hgap
	gridH := (maxRow+1)*pitchY - vgap
	if gridH < 1 {
		gridH = 1
	}

	// Allocate a 2D rune grid. Cells default to space; box / connector
	// drawing overwrites specific cells.
	grid := make([][]rune, gridH)
	for i := range grid {
		grid[i] = make([]rune, gridW)
		for j := range grid[i] {
			grid[i][j] = ' '
		}
	}

	// Draw boxes.
	for _, p := range positions {
		x := p.col * pitchX
		y := p.row * pitchY
		drawBox(grid, x, y, nodeW, nodeH, nodeLabel(p.node.Span))
	}

	// Draw connectors. Chain (single child, same col) gets a vertical line
	// between parent and child; branch (multi child or differing col) gets
	// the trunk-and-elbow group routing.
	for _, p := range positions {
		if len(p.node.Children) == 0 {
			continue
		}
		var kids []gridPos
		for _, c := range p.node.Children {
			if idx, ok := posByID[c.Span.SpanID]; ok {
				kids = append(kids, positions[idx])
			}
		}
		if len(kids) == 0 {
			continue
		}
		if len(kids) == 1 && kids[0].col == p.col {
			drawChainConnector(grid, p, kids[0], nodeW, nodeH, pitchX, pitchY)
		} else {
			drawConnectorGroup(grid, p, kids, nodeW, nodeH, pitchX, pitchY)
		}
	}

	// Convert grid to string, applying colors per row. We can't easily
	// color individual cells with lipgloss styles applied at conversion
	// time, so per-line styling is the practical balance: the user gets
	// readable graph + a cursor arrow on the selected row.
	cursorStyle := lipgloss.NewStyle().Foreground(colorPrimary).Bold(true)
	dimStyle := lipgloss.NewStyle().Foreground(colorDim)
	searchMatchStyle := lipgloss.NewStyle().Foreground(colorStatusError).Bold(true)

	// Which lines belong to which node's box? For each node, three lines.
	// StatusColor is the SSoT — no inline switch here.
	type rowColor struct {
		start, end int
		style      lipgloss.Style
		isMatch    bool // true when dagSearchActive and node matches query
	}
	colorRanges := []rowColor{}
	for _, p := range positions {
		y := p.row * pitchY
		style := lipgloss.NewStyle().Foreground(StatusColor(p.node.Span))
		// Also factor in duration: a "done" span that was very slow gets red.
		if p.node.Span.Status != "error" && !p.node.Span.EndTime.IsZero() {
			durMs := p.node.Span.Duration().Milliseconds()
			style = lipgloss.NewStyle().Foreground(DurationColor(durMs))
		}
		isMatch := d.dagSearchActive && MatchNode(p.node, d.dagSearchQuery)
		colorRanges = append(colorRanges, rowColor{start: y, end: y + nodeH, style: style, isMatch: isMatch})
	}

	// Show a window header so the user knows what's visible.
	var sb strings.Builder
	if totalNodes > maxVisibleNodes {
		hint := lipgloss.NewStyle().Foreground(colorDim).Italic(true).Render(
			fmt.Sprintf("Nodes %d – %d of %d  (j/k slides window)", winStart+1, winEnd, totalNodes))
		sb.WriteString(hint + "\n")
	}
	for y, row := range grid {
		// Determine if this row is part of the selected node's box.
		// The cursor index is global (into d.flatNodes); translate to
		// the local windowed positions array.
		selectedRow := false
		localCursor := d.nodeCursor - winStart
		if localCursor >= 0 && localCursor < len(positions) {
			sp := positions[localCursor]
			boxYStart := sp.row * pitchY
			if y >= boxYStart && y < boxYStart+nodeH {
				selectedRow = true
			}
		}

		// Check if this row belongs to a search-matching node.
		matchRow := false
		for _, cr := range colorRanges {
			if y >= cr.start && y < cr.end && cr.isMatch {
				matchRow = true
				break
			}
		}

		line := string(row)
		// Style: cursor arrow prefix on selected node's middle line.
		if selectedRow {
			line = cursorStyle.Render(line)
		} else if matchRow {
			line = searchMatchStyle.Render(line)
		} else {
			// Pick the style based on which node (if any) this row belongs to.
			var styled bool
			for _, cr := range colorRanges {
				if y >= cr.start && y < cr.end {
					line = cr.style.Render(line)
					styled = true
					break
				}
			}
			if !styled {
				// Pure connector row — dim styling.
				line = dimStyle.Render(line)
			}
		}

		// Cursor marker for the selected node's middle row.
		// Search match marker: "*" prefix on match node's middle row.
		if selectedRow {
			localCursor := d.nodeCursor - winStart
			if localCursor >= 0 && localCursor < len(positions) {
				sp := positions[localCursor]
				midY := sp.row*pitchY + nodeH/2
				if y == midY {
					line = cursorStyle.Render("▶ ") + line
				} else {
					line = "  " + line
				}
			} else {
				line = "  " + line
			}
		} else if matchRow {
			// Identify the middle row of each matching node for the * marker.
			for _, cr := range colorRanges {
				if y >= cr.start && y < cr.end && cr.isMatch {
					midY := cr.start + nodeH/2
					if y == midY {
						line = searchMatchStyle.Render("* ") + line
					} else {
						line = "  " + line
					}
					break
				}
			}
		} else {
			line = "  " + line
		}

		sb.WriteString(line)
		if y < len(grid)-1 {
			sb.WriteString("\n")
		}
	}
	rendered := sb.String()
	// Hard cap: even after dynamic nodeW, a deep chain can still exceed
	// the panel. Truncate every line so lipgloss never has to wrap our
	// box-drawing chars (which would garble the layout).
	if width > 0 {
		rendered = clipLinesToWidth(rendered, width)
	}
	d.graphCache = rendered
	d.graphCacheKey = cacheKey
	return rendered
}

// clipLinesToWidth truncates each line to the given char limit, appending
// a "›" marker when content was clipped. Visible whitespace is preserved
// so the box alignment within the visible region still reads correctly.
func clipLinesToWidth(s string, max int) string {
	if max <= 0 {
		return s
	}
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		plain := textutil.StripANSI(line)
		if len([]rune(plain)) <= max {
			continue
		}
		// Truncate the plain form, append marker. For lines that contain
		// lipgloss ANSI sequences this loses styling on the truncated
		// portion — acceptable because clip is the fail-safe path.
		runes := []rune(plain)
		lines[i] = string(runes[:max-1]) + "›"
	}
	return strings.Join(lines, "\n")
}

// drawBox writes a 3-row box border + label into the grid starting at (x, y).
// Box layout:
//
//	┌──────────────┐
//	│ <label>      │
//	└──────────────┘
func drawBox(grid [][]rune, x, y, w, h int, label string) {
	if y+h > len(grid) || x+w > len(grid[0]) {
		return
	}
	// Borders.
	grid[y][x] = '┌'
	grid[y][x+w-1] = '┐'
	grid[y+h-1][x] = '└'
	grid[y+h-1][x+w-1] = '┘'
	for j := x + 1; j < x+w-1; j++ {
		grid[y][j] = '─'
		grid[y+h-1][j] = '─'
	}
	for i := y + 1; i < y+h-1; i++ {
		grid[i][x] = '│'
		grid[i][x+w-1] = '│'
	}
	// Label (one row at vertical center).
	labelY := y + h/2
	labelRunes := []rune(" " + label)
	max := w - 2
	if len(labelRunes) > max {
		labelRunes = append(labelRunes[:max-1], '…')
	}
	for i, r := range labelRunes {
		grid[labelY][x+1+i] = r
	}
}

// gridPos is the layout position of a node in the 2D graph grid.
type gridPos struct {
	col, row int
	node     *telemetry.SpanNode
}

// drawChainConnector draws the simple vertical link used when a parent has
// exactly one child and the child sits in the same column (a "chain"
// link, top to bottom). Single ▼ arrow head replaces the inter-box gap.
func drawChainConnector(grid [][]rune, parent, child gridPos, nodeW, nodeH, pitchX, pitchY int) {
	mid := parent.col*pitchX + nodeW/2
	yStart := parent.row*pitchY + nodeH // first row below parent box
	yEnd := child.row * pitchY          // first row of child box
	if yStart >= len(grid) || mid >= len(grid[0]) {
		return
	}
	for y := yStart; y < yEnd-1; y++ {
		grid[y][mid] = '│'
	}
	if yEnd-1 >= 0 && yEnd-1 < len(grid) {
		grid[yEnd-1][mid] = '▼'
	}
}

// childRow is the y-coordinate + col of a node, used internally by
// drawConnectorGroup to sort children top-to-bottom for clean trunk routing.
type childRow struct {
	y, col int
}

// drawConnectorGroup draws a trunk from `parent`'s right edge that branches
// to each child's left edge. The trunk uses ┬ at the top (parent row),
// │ down the column, ├ at each non-last child branch, and └ at the last.
// Each branch ends with → pointing into the child's left edge.
func drawConnectorGroup(grid [][]rune, parent gridPos, kids []gridPos, nodeW, nodeH, pitchX, pitchY int) {
	// Parent's right-edge midpoint.
	pMidY := parent.row*pitchY + nodeH/2
	pRightX := parent.col*pitchX + nodeW
	if pRightX+1 >= len(grid[0]) {
		return
	}
	// Trunk column = 2 chars right of parent.
	trunkX := pRightX + 1

	// Step right one ─ between parent and trunk.
	if pMidY < len(grid) && pRightX < len(grid[0]) {
		grid[pMidY][pRightX] = '─'
	}

	// Compute child Y positions and total trunk span.
	var rows []childRow
	for _, k := range kids {
		rows = append(rows, childRow{y: k.row*pitchY + nodeH/2, col: k.col})
	}
	// Sort by y so the trunk is drawn linearly.
	sortChildRows(rows)
	lastY := rows[len(rows)-1].y

	// Top of trunk on parent's row.
	if len(rows) == 1 && rows[0].y == pMidY {
		// Same row — flat arrow.
		grid[pMidY][trunkX] = '─'
	} else {
		grid[pMidY][trunkX] = '┬'
		// Vertical line down to last child.
		for y := pMidY + 1; y <= lastY; y++ {
			if y < len(grid) {
				grid[y][trunkX] = '│'
			}
		}
	}

	// For each child: branch off the trunk at the child's row.
	for i, cr := range rows {
		ch := cr.y
		if ch < len(grid) {
			if i == len(rows)-1 {
				grid[ch][trunkX] = '└'
			} else if ch != pMidY {
				grid[ch][trunkX] = '├'
			}
		}
		// Horizontal from trunkX+1 to child's left edge - 1.
		childLeftX := cr.col * pitchX
		for x := trunkX + 1; x < childLeftX-1; x++ {
			if x < len(grid[0]) && ch < len(grid) {
				grid[ch][x] = '─'
			}
		}
		if childLeftX-1 >= 0 && childLeftX-1 < len(grid[0]) && ch < len(grid) {
			grid[ch][childLeftX-1] = '→'
		}
	}
}

// sortChildRows performs a tiny in-place sort by y ascending. Kept local
// to avoid the sort import here (already imported elsewhere — but the
// trivial implementation is clearer than wiring sort.Slice).
func sortChildRows(rows []childRow) {
	for i := 1; i < len(rows); i++ {
		for j := i; j > 0 && rows[j-1].y > rows[j].y; j-- {
			rows[j-1], rows[j] = rows[j], rows[j-1]
		}
	}
}
