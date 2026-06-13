package tui

import (
	"context"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/event"
	"github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/signal"
	"github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/signalstore"
	"github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/telemetry"
	"github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/trends"
)

// autoRefreshInterval is the period between automatic data refreshes.
const autoRefreshInterval = 30 * time.Second

// AutoRefreshMsg triggers a background refresh of session/cost data.
type AutoRefreshMsg struct{}

// Tab represents the active tab in the TUI.
type Tab int

const (
	TabSessions Tab = iota
	TabSkills
	TabCost
	TabHooks
	TabDAG
	TabControl
	TabTrends
)

// tabNames maps each Tab constant to its display label.
var tabNames = map[Tab]string{
	TabSessions: "Sessions",
	TabSkills:   "Skills",
	TabCost:     "Cost",
	TabHooks:    "Hooks",
	TabDAG:      "DAG",
	TabControl:  "Control",
	TabTrends:   "Trends",
}

// tabOrder defines the left-to-right display order of the NUMBERED tabs
// (1-6) — the ones reachable via Tab/Shift+Tab cycling and direct number
// keys. Control is intentionally NOT in this slice: it's a special
// governance tab accessed via Ctrl+G only, separate from the normal
// cycle. renderTabBar appends "^G:Control" after iterating tabOrder.
//
// SSoT: adding a new NUMBERED tab requires editing this slice and the
// const block above. Adding a special-keybinding tab (like Control)
// requires touching renderTabBar's tabDefs and the key handler.
var tabOrder = []Tab{TabSessions, TabSkills, TabCost, TabHooks, TabDAG, TabTrends}

// cycleTab returns the tab `delta` steps from `current` in tabOrder, wrapping.
// delta = +1 advances, delta = -1 goes back. Used by NextTab/PrevTab.
//
// If the user is currently on a tab outside tabOrder (i.e. TabControl
// reached via Ctrl+G), Tab/Shift+Tab returns them to the start of the
// numbered cycle rather than refusing to navigate.
func cycleTab(current Tab, delta int) Tab {
	idx := -1
	for i, t := range tabOrder {
		if t == current {
			idx = i
			break
		}
	}
	if idx == -1 {
		// Current tab is outside the cycle (e.g. TabControl via Ctrl+G).
		// Treat the cycle as starting one before TabSessions so that
		// pressing Tab lands on TabSessions and Shift+Tab lands on the
		// last numbered tab.
		if delta >= 0 {
			return tabOrder[0]
		}
		return tabOrder[len(tabOrder)-1]
	}
	n := len(tabOrder)
	next := (idx + delta + n) % n
	return tabOrder[next]
}

// TabModel is the interface that every tab sub-model must implement.
//
// Contract (hard-enforced by App.View via clipContentToHeight):
//
//   - View() MUST return a string whose visible row count does not exceed
//     the height most recently passed to SetSize. Returning more rows
//     causes the App to drop the bottom rows of the tab's output so the
//     tab bar and outer border stay on-screen — the data shown to the
//     user will be silently truncated. Treat any clip-warning seen in
//     test output as a real bug.
//   - View() MUST NOT return any line wider than the width most recently
//     passed to SetSize. Wider lines wrap and consume extra rows.
//   - SetSize returns the updated model (value-receiver implementations
//     must return their updated copy so the caller can store it).
//
// This contract exists because the user's terminal cannot render rows
// past `height`. If a tab overflows, the user's terminal crops the top,
// hiding the tab bar — that was the F-bar bug pattern. App.View now
// hard-clips at the safety net but tabs SHOULD also self-budget so
// nothing important is lost.
type TabModel interface {
	Init() tea.Cmd
	Update(msg tea.Msg) (TabModel, tea.Cmd)
	View() string
	SetSize(width, height int) TabModel
}

// SearchFocusMsg is sent to a tab to tell it to focus its search input.
type SearchFocusMsg struct{}

// SearchBlurMsg is sent to a tab to tell it to blur its search input.
type SearchBlurMsg struct{}

// App is the root Bubble Tea model managing tab switching.
type App struct {
	activeTab     Tab
	tabs          map[Tab]TabModel
	keys          KeyMap
	width         int
	height        int
	searchFocused bool // when true, key events pass directly to the active tab
	whichKey      WhichKeyOverlay
	detailView    *DetailView        // non-nil when detail overlay is open
	fifoEvents    <-chan event.Event // nil when FIFO is not active
	fifoCtx       context.Context    // owns the lifecycle of fifo goroutines
	fifoCancel    context.CancelFunc
	// advisor is the debounced extract→recommend pipeline. It is updated
	// on every SpanBatchMsg / SpanCollectedMsg after routing to TabDAG.
	advisor *AdvisorPipeline

	// trendsPersistence drives the periodic signal extraction and persistence
	// to the signal store. Ticked by TrendsFlushTickMsg every FlushInterval.
	trendsPersistence *TrendsPersistence

	// sessionID is the project-scoped identifier used when persisting signals.
	// Derived from the working directory at App construction via ResolveSessionID().
	sessionID string

	// forestCache is shared by the advisor and trends pipelines so BuildForests
	// + Extract are called at most once per span-buffer generation.
	forestCache *ForestCache
}

const (
	tabBarHeight    = 1
	statusBarHeight = 1
	// outerBorderHeight accounts for top+bottom border lines of the outer frame.
	outerBorderHeight = 2
	// outerBorderWidth accounts for left+right border chars of the outer frame.
	outerBorderWidth = 2
)

// NewApp creates and returns an initialised App with placeholder tab models.
// PHASE3 Phase 7: FIFO context lifecycle moved out of Init (which receives a
// value-copy and could not retain its assignments) into the constructor so
// the live App always has a non-nil fifoCancel when ListenForEvents is
// active. This fixes the silent goroutine leak in the legacy code path.
func NewApp() App {
	keys := DefaultKeyMap()
	tabs := map[Tab]TabModel{
		TabSessions: NewSessionsTab(),
		TabSkills:   NewSkillsTab(),
		TabCost:     NewCostTab(),
		TabHooks:    NewHooksTab(),
		TabDAG:      NewDAGTab(),
		TabControl:  NewControlTab(),
		TabTrends:   NewTrendsTab(),
	}
	store, err := signalstore.NewStore()
	if err != nil {
		// Persistence failures are non-fatal: the TUI still works, trends just
		// won't accumulate. Log to stderr and use a no-op nil store guard.
		// trendsPersistence is nil-safe via the flush guard in FlushCmd.
		store = nil
	}
	var persistence *TrendsPersistence
	if store != nil {
		persistence = NewTrendsPersistence(store)
	}

	// Wire FIFO at construction time so fifoCancel is set on the live App
	// (Init's value-copy assignment was lost).
	var (
		fifoCtx    context.Context
		fifoCancel context.CancelFunc
		fifoEvts   <-chan event.Event
	)
	if info, err := os.Stat(event.DefaultFIFOPath); err == nil && info.Mode()&os.ModeNamedPipe != 0 {
		fifoCtx, fifoCancel = context.WithCancel(context.Background())
		fifoEvts = event.ReadFIFO(fifoCtx)
	}

	return App{
		activeTab:         TabSessions,
		tabs:              tabs,
		keys:              keys,
		searchFocused:     false,
		advisor:           NewAdvisorPipeline(),
		trendsPersistence: persistence,
		sessionID:         ResolveSessionID(),
		forestCache:       NewForestCache(),
		fifoCtx:           fifoCtx,
		fifoCancel:        fifoCancel,
		fifoEvents:        fifoEvts,
	}
}

func (a App) Init() tea.Cmd {
	var cmds []tea.Cmd
	for _, m := range a.tabs {
		if cmd := m.Init(); cmd != nil {
			cmds = append(cmds, cmd)
		}
	}

	// FIFO wiring happens in NewApp (Phase 7). Init only schedules the
	// ListenForEvents subscription if a live FIFO is attached.
	if a.fifoEvents != nil && a.fifoCtx != nil {
		cmds = append(cmds, event.ListenForEvents(a.fifoCtx, a.fifoEvents))
	}

	// Start auto-refresh polling.
	cmds = append(cmds, tea.Tick(autoRefreshInterval, func(time.Time) tea.Msg {
		return AutoRefreshMsg{}
	}))

	// Schedule the first periodic trends flush tick.
	if a.trendsPersistence != nil {
		cmds = append(cmds, a.trendsPersistence.NextTick())
	}

	return tea.Batch(cmds...)
}

func (a App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	// ── Detail overlay intercepts everything when open ──
	if a.detailView != nil {
		switch msg := msg.(type) {
		case tea.WindowSizeMsg:
			a.width = msg.Width
			a.height = msg.Height
			a = a.propagateSize()
			a.detailView.SetSize(a.width, a.height)
			return a, nil
		case tea.KeyMsg:
			if msg.Type == tea.KeyCtrlC {
				return a, tea.Quit
			}
			if key.Matches(msg, a.keys.Escape) || key.Matches(msg, a.keys.Quit) {
				a.detailView = nil
				return a, nil
			}
			dv, cmd := a.detailView.Update(msg)
			a.detailView = &dv
			return a, cmd
		case DetailLoadedMsg:
			dv, cmd := a.detailView.Update(msg)
			a.detailView = &dv
			return a, cmd
		default:
			dv, cmd := a.detailView.Update(msg)
			a.detailView = &dv
			return a, cmd
		}
	}

	// ── Lifecycle + cross-cutting messages (handled here, not delegated) ──
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		a.width = msg.Width
		a.height = msg.Height
		a = a.propagateSize()
		return a, nil

	case event.EventMsg:
		// Forward real-time events to the active tab and keep listening.
		updated, cmd := a.tabs[a.activeTab].Update(msg)
		a.tabs[a.activeTab] = updated
		var listenCmd tea.Cmd
		if a.fifoEvents != nil && a.fifoCtx != nil {
			listenCmd = event.ListenForEvents(a.fifoCtx, a.fifoEvents)
		}
		return a, tea.Batch(cmd, listenCmd)

	case tea.QuitMsg:
		// Cancel the FIFO context so its goroutines unblock and exit
		// instead of leaking past process shutdown.
		if a.fifoCancel != nil {
			a.fifoCancel()
		}
		return a, nil

	case event.FIFOClosedMsg:
		a.fifoEvents = nil
		return a, nil

	case AutoRefreshMsg:
		updatedApp, cmd := a.handleAutoRefresh()
		return updatedApp, cmd

	case OpenDetailMsg:
		dv := NewDetailView(msg.Session, a.width, a.height, msg.Query)
		a.detailView = &dv
		return a, dv.Init()

	case tea.KeyMsg:
		newApp, cmd, handled := a.handleKeyMsg(msg)
		if handled {
			return newApp, cmd
		}
		// Fall-through: delegate to active tab.
		updated, cmd := newApp.tabs[newApp.activeTab].Update(msg)
		newApp.tabs[newApp.activeTab] = updated
		return newApp, cmd
	}

	// ── Typed-message routing table (see app_routing.go) ──
	// CRITICAL: any tab whose Init() returns a load Cmd must have its
	// load-response type listed in routeTypedMsg, otherwise the message
	// lands on whatever tab happens to be active at startup and gets
	// silently dropped. The "Hooks/Control/DAG don't load until refresh"
	// bug was exactly this.
	if newApp, cmd, handled := a.routeTypedMsg(msg); handled {
		return newApp, cmd
	}

	// Unknown messages go to active tab only.
	updated, cmd := a.tabs[a.activeTab].Update(msg)
	a.tabs[a.activeTab] = updated
	return a, cmd
}

func (a App) View() string {
	if a.width == 0 {
		// Not yet sized — render a minimal placeholder to avoid blank screen.
		return renderTabBar(a.activeTab, 80) + "\n" + a.tabs[a.activeTab].View()
	}

	// Inner width/height: subtract outer border chars.
	innerW := max(0, a.width-outerBorderWidth)

	tabBar := renderTabBar(a.activeTab, innerW)

	// Hard-clip the tab's rendered output to the available content height.
	// Without this safety net, a tab whose View() overflows pushes the
	// outer border down, which the user's terminal then crops at the top —
	// hiding the tab bar. See TabModel contract docs.
	rawContent := a.tabs[a.activeTab].View()
	rawContent = clipContentToHeight(rawContent, a.contentHeight())

	content := ContentStyle.
		Width(innerW).
		Height(a.contentHeight()).
		Render(rawContent)
	statusBar := a.renderStatusBar(innerW)

	inner := strings.Join([]string{tabBar, content, statusBar}, "\n")

	// Switch outer border color based on mode: primary (bright) in SEARCH mode.
	outerStyle := OuterBorderStyle
	if a.searchFocused {
		outerStyle = outerStyle.BorderForeground(colorPrimary)
	}

	full := outerStyle.
		Width(innerW).
		Render(inner)

	// Render the detail overlay on top of everything.
	if a.detailView != nil {
		return a.detailView.View()
	}

	// Render the which-key overlay centered on top of the full view.
	if a.whichKey.visible {
		a.whichKey.width = a.width
		a.whichKey.height = a.height
		overlay := a.whichKey.View()
		return lipgloss.Place(
			a.width, a.height,
			lipgloss.Center, lipgloss.Center,
			overlay,
			lipgloss.WithWhitespaceForeground(colorDim),
		)
	}

	return full
}

// contentHeight returns the number of rows available for tab content.
// It subtracts the tab bar, status bar, and the two outer border rows.
func (a App) contentHeight() int {
	h := a.height - tabBarHeight - statusBarHeight - outerBorderHeight
	if h < 0 {
		return 0
	}
	return h
}

// clipContentToHeight is the App-level safety net for the TabModel
// contract. If a tab's View() returns more rows than the available
// content height, drop the BOTTOM rows so the tab bar (which is rendered
// above this content) and the outer border below stay visible. The user
// loses some tab content but never loses navigation chrome.
//
// Returns the original string unchanged when content already fits.
func clipContentToHeight(s string, maxH int) string {
	if maxH <= 0 {
		return ""
	}
	lines := strings.Split(s, "\n")
	if len(lines) <= maxH {
		return s
	}
	return strings.Join(lines[:maxH], "\n")
}

// propagateSize distributes the current terminal dimensions to every tab model.
func (a App) propagateSize() App {
	cw := max(0, a.width-outerBorderWidth)
	ch := a.contentHeight()
	for tab, m := range a.tabs {
		a.tabs[tab] = m.SetSize(cw, ch)
	}
	return a
}

// loadTrendsCmd returns a tea.Cmd that reads the signal store, folds in live
// span data from the DAG tab, aggregates the last DefaultLookbackDays of
// buckets, and sends TrendsLoadedMsg.
//
// The live path ensures users with historical sessions see data immediately
// on first open of the Trends tab, before the 5-minute TrendsFlushTickMsg
// has fired. Persisted snapshots and live-derived snapshots are merged before
// aggregation so neither source is preferred over the other.
func (a App) loadTrendsCmd() tea.Cmd {
	// Capture span snapshot here on the main goroutine (safe: value copy).
	var liveSpans []telemetry.Span
	if dagTab, ok := a.tabs[TabDAG].(SpanProvider); ok {
		spans := dagTab.Spans()
		liveSpans = make([]telemetry.Span, len(spans))
		copy(liveSpans, spans)
	}
	store := a.trendsPersistenceStore()
	return func() tea.Msg {
		to := trends.RoundedNow()
		from := to.Add(-time.Duration(trends.DefaultLookbackDays) * 24 * time.Hour)

		// 1. Persisted snapshots from the store.
		var persisted []signalstore.SessionSnapshot
		if store != nil {
			var err error
			persisted, err = store.LoadRange(from, to)
			if err != nil {
				persisted = nil
			}
		}

		// 2. Live snapshots from the current span buffer.
		live := trends.BuildLiveSnapshots(liveSpans, signal.DefaultExtractOpts())

		// 3. Merge + aggregate.
		all := append(persisted, live...)
		buckets := trends.Aggregate(all, from, to, trends.DefaultBucketDuration)
		return TrendsLoadedMsg{Buckets: buckets}
	}
}

// trendsPersistenceStore returns the underlying *signalstore.Store if persistence
// is configured, or nil otherwise. This is the single access point so tests can
// override the App struct and get nil-safe behaviour.
func (a App) trendsPersistenceStore() *signalstore.Store {
	if a.trendsPersistence == nil {
		return nil
	}
	return a.trendsPersistence.store
}

// tabHints returns the context-sensitive hint string for the active tab.
func (a App) tabHints() string {
	switch a.activeTab {
	case TabSessions:
		return "v:view  ↵:resume  f:fork  y:copy  r:refresh"
	case TabSkills:
		return "↵:analyze  o:open  s:sort  y:copy  r:refresh"
	case TabCost:
		return "r:refresh"
	case TabHooks:
		return "r:refresh"
	case TabDAG:
		return "↑↓:scroll  pgup/pgdn:page"
	case TabControl:
		return "r:refresh  e:edit policy  c:clear denials"
	case TabTrends:
		return "sparkline:signal counts  lookback:30d"
	}
	return ""
}

// renderTabBar returns the tab bar string for the given active tab and total width.
// Uses k9s/btop-style numbered tabs: "1:Sessions │ 2:Skills │ 3:Cost │ 4:Hooks │ 5:DAG │ ^G:Control"
func renderTabBar(active Tab, width int) string {
	tabDefs := []struct {
		num string
		tab Tab
	}{
		{"1", TabSessions},
		{"2", TabSkills},
		{"3", TabCost},
		{"4", TabHooks},
		{"5", TabDAG},
		{"6", TabTrends},
		{"^G", TabControl},
	}

	var parts []string
	for i, td := range tabDefs {
		label := td.num + ":" + tabNames[td.tab]
		var rendered string
		if td.tab == active {
			// Prepend a single-char dot indicator to the active tab.
			rendered = ActiveTabStyle.Render("●" + label)
		} else {
			// Pad with one space so width matches the active "●" prefix.
			rendered = InactiveTabStyle.Render(" " + label)
		}
		if i < len(tabDefs)-1 {
			rendered += TabSeparatorStyle.Render(tabSeparator)
		}
		parts = append(parts, rendered)
	}
	bar := strings.Join(parts, "")
	return TabBarStyle.Width(width).Render(bar)
}

// renderStatusBar returns a single-line status bar showing mode indicator and key hints.
// Format (normal): NORMAL │ 1:sessions 2:skills 3:cost │ <tab hints> │ /:search ?:help q:quit
// Format (search): SEARCH │ type to filter │ esc:back
func (a App) renderStatusBar(width int) string {
	innerWidth := max(0, width-StatusBarStyle.GetHorizontalPadding())

	var help string

	if a.searchFocused {
		// Search mode: bold label with background + hints.
		modeStyle := lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#1A1A2E")).
			Background(colorPrimary).
			Padding(0, 1)
		mode := modeStyle.Render("SEARCH")
		help = mode + " type to filter │ esc:back"
	} else {
		// Normal mode: responsive status bar — omit sections as width shrinks.
		modeStyle := lipgloss.NewStyle().
			Foreground(colorDim).
			Padding(0, 1)
		mode := modeStyle.Render("NORMAL")
		tabSpecific := a.tabHints()

		// Build from right to left, dropping sections if they don't fit.
		// Priority: mode > tab hints > global hints > tab numbers
		globalHint := "/ search  ? help  q quit"
		tabNums := "1-3:tabs"

		// Try full version first
		var parts []string
		parts = append(parts, mode)
		if innerWidth > 100 {
			parts = append(parts, tabNums)
		}
		if tabSpecific != "" {
			parts = append(parts, tabSpecific)
		}
		if innerWidth > 60 {
			parts = append(parts, globalHint)
		}

		help = strings.Join(parts, " │ ")
	}

	// Hard truncate so the status bar can never wrap to a second line.
	// Wrapping pushed the tab bar off-screen on narrow terminals (80x24)
	// because the rendered output gained a row and the outer border
	// dragged the top out of the user's viewport.
	help = truncateToWidth(help, innerWidth)

	return StatusBarStyle.Width(width).Render(
		lipgloss.PlaceHorizontal(innerWidth, lipgloss.Left, help),
	)
}
