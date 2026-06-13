package tui

// app_routing.go owns the dispatching logic that used to live inside
// the 238-LOC App.Update god-method:
//
//   - handleKeyMsg: navigation-mode + search-focused-mode key routing,
//     tab switching, overlay toggles
//   - routeTypedMsg: per-message-type fan-out to the responsible tab
//     (the load-message routing table whose absence caused the
//     "Hooks/Control/DAG don't load until refresh" bug)
//
// App.Update remains the public entry point but is now a thin switch
// over message kinds; both helpers are package-private and tested
// indirectly via app_routing_test.go.

import (
	"time"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
)

// handleKeyMsg implements the navigation-mode key dispatch. Returns
// (newApp, cmd, handled) — when handled is false, the caller falls
// through to delegating the key to the active tab.
func (a App) handleKeyMsg(msg tea.KeyMsg) (App, tea.Cmd, bool) {
	// Ctrl+C always quits, even when overlay or search is active.
	if msg.Type == tea.KeyCtrlC {
		return a, tea.Quit, true
	}

	// When the which-key overlay is visible, any keypress closes it.
	if a.whichKey.visible {
		a.whichKey.visible = false
		return a, nil, true
	}

	// Esc always unfocuses search, regardless of current mode.
	if key.Matches(msg, a.keys.Escape) {
		if a.searchFocused {
			a.searchFocused = false
			updated, cmd := a.tabs[a.activeTab].Update(SearchBlurMsg{})
			a.tabs[a.activeTab] = updated
			return a, cmd, true
		}
		return a, nil, true
	}

	// Tab / Shift+Tab cycle tabs regardless of search focus.
	if key.Matches(msg, a.keys.NextTab) {
		a.activeTab = cycleTab(a.activeTab, +1)
		return a, nil, true
	}
	if key.Matches(msg, a.keys.PrevTab) {
		a.activeTab = cycleTab(a.activeTab, -1)
		return a, nil, true
	}

	// When search is focused, pass all remaining keys to the active tab.
	if a.searchFocused {
		updated, cmd := a.tabs[a.activeTab].Update(msg)
		a.tabs[a.activeTab] = updated
		return a, cmd, true
	}

	// Navigation mode: "?" opens the which-key overlay.
	if key.Matches(msg, a.keys.Help) {
		a.whichKey.visible = true
		return a, nil, true
	}

	// Navigation mode: "/" focuses search.
	if key.Matches(msg, a.keys.Search) {
		a.searchFocused = true
		updated, cmd := a.tabs[a.activeTab].Update(SearchFocusMsg{})
		a.tabs[a.activeTab] = updated
		return a, cmd, true
	}

	// Navigation mode: number keys and Ctrl+G switch tabs.
	switch {
	case key.Matches(msg, a.keys.Tab1):
		a.activeTab = TabSessions
		return a, nil, true
	case key.Matches(msg, a.keys.Tab2):
		a.activeTab = TabSkills
		return a, nil, true
	case key.Matches(msg, a.keys.Tab3):
		a.activeTab = TabCost
		return a, nil, true
	case key.Matches(msg, a.keys.Tab4):
		a.activeTab = TabHooks
		return a, nil, true
	case key.Matches(msg, a.keys.Tab5):
		a.activeTab = TabDAG
		return a, nil, true
	case key.Matches(msg, a.keys.Tab6):
		a.activeTab = TabTrends
		// Trigger trends aggregation when the user navigates to this tab.
		return a, a.loadTrendsCmd(), true
	case key.Matches(msg, a.keys.TabControl):
		a.activeTab = TabControl
		return a, nil, true
	case key.Matches(msg, a.keys.Quit):
		return a, tea.Quit, true
	}

	// Not handled — caller delegates to active tab.
	return a, nil, false
}

// routeTypedMsg dispatches a non-key message to the tab that owns its
// type. The dispatch table here is the load-bearing safety net for the
// "Hooks/Control/DAG don't load until refresh" class of bug: any new
// load-result message MUST be added below or it lands silently on
// whatever tab happens to be active at the time the message fires.
//
// Returns (newApp, cmd, handled). Unhandled messages fall through to
// the active-tab default in Update.
func (a App) routeTypedMsg(msg tea.Msg) (App, tea.Cmd, bool) {
	switch msg.(type) {
	case SessionsLoadedMsg, PreviewLoadedMsg, FileChangesLoadedMsg:
		updated, cmd := a.tabs[TabSessions].Update(msg)
		a.tabs[TabSessions] = updated
		return a, cmd, true
	case CostLoadedMsg:
		updated, cmd := a.tabs[TabCost].Update(msg)
		a.tabs[TabCost] = updated
		return a, cmd, true
	case LocalSkillsLoadedMsg, GitHubSkillsLoadedMsg, SkillsSearchResultMsg, SkillReadmeMsg,
		skillsDebounceMsg, skillsGitHubDebounceMsg, AnalyzeExecuteMsg, CatalogLoadedMsg:
		updated, cmd := a.tabs[TabSkills].Update(msg)
		a.tabs[TabSkills] = updated
		return a, cmd, true
	case HooksLoadedMsg:
		updated, cmd := a.tabs[TabHooks].Update(msg)
		a.tabs[TabHooks] = updated
		return a, cmd, true
	case ControlRefreshMsg:
		updated, cmd := a.tabs[TabControl].Update(msg)
		a.tabs[TabControl] = updated
		return a, cmd, true
	case SpanCollectedMsg, SpanBatchMsg:
		updated, cmd := a.tabs[TabDAG].Update(msg)
		a.tabs[TabDAG] = updated
		// After updating the DAG tab, attempt to trigger the advisor
		// pipeline. MaybeRun returns nil if debounce or span-delta
		// conditions are not met. Contract: SpanProvider + SkillsView
		// (compile-time asserted in span_provider.go + skills_view.go).
		dagTab := a.tabs[TabDAG].(SpanProvider)
		skillsTab := a.tabs[TabSkills].(SkillsView)
		installedNames := skillsTab.LocalSkillNames()
		if advisorCmd := a.advisor.MaybeRun(dagTab.Spans(), skillsTab.CatalogItems(), installedNames, a.forestCache); advisorCmd != nil {
			return a, tea.Batch(cmd, advisorCmd), true
		}
		return a, cmd, true
	case RecommendationsReadyMsg:
		updated, cmd := a.tabs[TabSkills].Update(msg)
		a.tabs[TabSkills] = updated
		return a, cmd, true
	case TrendsLoadedMsg:
		updated, cmd := a.tabs[TabTrends].Update(msg)
		a.tabs[TabTrends] = updated
		return a, cmd, true
	case TrendsFlushTickMsg:
		// Flush current spans to signal store, then re-schedule.
		// Contract: SpanProvider (see span_provider.go).
		var cmds []tea.Cmd
		if a.trendsPersistence != nil {
			dagTab := a.tabs[TabDAG].(SpanProvider)
			if flushCmd := a.trendsPersistence.FlushCmd(a.sessionID, dagTab.Spans(), a.forestCache); flushCmd != nil {
				cmds = append(cmds, flushCmd)
			}
			cmds = append(cmds, a.trendsPersistence.NextTick())
		}
		return a, tea.Batch(cmds...), true
	}
	return a, nil, false
}

// handleAutoRefresh re-runs the active tab's Init and re-arms the
// next refresh tick. Lifted out of Update for symmetry with the other
// handlers — its size is small but the message belongs in the same
// list.
func (a App) handleAutoRefresh() (App, tea.Cmd) {
	var cmds []tea.Cmd
	if cmd := a.tabs[a.activeTab].Init(); cmd != nil {
		cmds = append(cmds, cmd)
	}
	cmds = append(cmds, tea.Tick(autoRefreshInterval, func(time.Time) tea.Msg {
		return AutoRefreshMsg{}
	}))
	return a, tea.Batch(cmds...)
}
