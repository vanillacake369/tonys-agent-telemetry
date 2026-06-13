package tui

// tab_skills_search.go owns the GitHub search + filtering + sorting
// helpers for the Skills tab. Split out of tab_skills.go so the
// state-machine / Update body does not import the search internals
// directly; this file is the only home for the cancel-in-flight pattern
// and the sort/merge functions.

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/skill"
)

func (t *SkillsTab) scheduleGitHubSearch(query string, sortBy skill.SortBy) tea.Cmd {
	return func() tea.Msg {
		time.Sleep(500 * time.Millisecond)
		return skillsGitHubDebounceMsg{query: query, sortBy: sortBy}
	}
}

// fetchGitHubCmd fires an async GitHub search and returns a GitHubSkillsLoadedMsg.
func (t *SkillsTab) fetchGitHubCmd(query string, sortBy skill.SortBy) tea.Cmd {
	t.cancelInFlight()
	ctx, cancel := context.WithCancel(context.Background())
	t.cancelFn = cancel

	fetcher := t.fetcher
	return func() tea.Msg {
		skills, err := fetcher.SearchRemote(ctx, query, sortBy)
		return GitHubSkillsLoadedMsg{Skills: skills, Query: query, Err: err}
	}
}

// applyFilter filters local skills by query substring match.
// Remote skills (GitHub/npm/awesome) are always included — they were already
// matched by the API's own search, so re-filtering them drops valid results.
func (t *SkillsTab) applyFilter() {
	query := strings.ToLower(t.searchInput.Value())
	if query == "" {
		t.filtered = t.skills
		if t.cursor >= len(t.filtered) {
			t.cursor = max(0, len(t.filtered)-1)
		}
		return
	}

	filtered := make([]skill.Skill, 0, len(t.skills))
	for _, s := range t.skills {
		// Remote results: always include (API already matched them).
		if s.Source != skill.SourceLocal {
			filtered = append(filtered, s)
			continue
		}
		// Local results: substring match on name + description.
		nameLower := strings.ToLower(s.Name)
		descLower := strings.ToLower(s.Description)
		if strings.Contains(nameLower, query) || strings.Contains(descLower, query) {
			filtered = append(filtered, s)
		}
	}
	t.filtered = filtered
	if t.cursor >= len(t.filtered) {
		t.cursor = max(0, len(t.filtered)-1)
	}
}

// mergeLocalAndGitHub combines local and remote skills. Local first, then remote sorted by sortBy.
func mergeLocalAndGitHub(local, remote []skill.Skill, sortBy skill.SortBy) []skill.Skill {
	// Sort remote results by the chosen criterion.
	sorted := make([]skill.Skill, len(remote))
	copy(sorted, remote)
	sort.SliceStable(sorted, func(i, j int) bool {
		switch sortBy {
		case skill.SortByCreated:
			return sorted[i].CreatedAt.After(sorted[j].CreatedAt)
		case skill.SortByUpdated:
			return sorted[i].UpdatedAt.After(sorted[j].UpdatedAt)
		default:
			return sorted[i].Stars > sorted[j].Stars
		}
	})

	result := make([]skill.Skill, 0, len(local)+len(sorted))
	result = append(result, local...)
	result = append(result, sorted...)
	return result
}

// searchCmd fires an async Search and cancels any prior in-flight request.
func (t *SkillsTab) searchCmd(query string, sortBy skill.SortBy) tea.Cmd {
	t.cancelInFlight()
	ctx, cancel := context.WithCancel(context.Background())
	t.cancelFn = cancel
	t.loading = true

	fetcher := t.fetcher
	return func() tea.Msg {
		skills, err := fetcher.Search(ctx, query, sortBy)
		return SkillsSearchResultMsg{Skills: skills, Err: err}
	}
}

// cancelInFlight cancels any in-flight context.
func (t *SkillsTab) cancelInFlight() {
	if t.cancelFn != nil {
		t.cancelFn()
		t.cancelFn = nil
	}
}

// loadReadmeCmd fetches README for the currently selected skill.
// Deduplicates: skips if the same URL is already being fetched.
// Cancels previous fetch if a new one starts.
func (t *SkillsTab) loadReadmeCmd() tea.Cmd {
	if len(t.filtered) == 0 || t.cursor >= len(t.filtered) {
		return nil
	}
	s := t.filtered[t.cursor]

	// Dedup: don't re-fetch same URL.
	if s.URL == t.lastPreviewURL && t.preview != "" {
		return nil
	}
	t.lastPreviewURL = s.URL

	// Cancel previous preview fetch.
	if t.previewCancelFn != nil {
		t.previewCancelFn()
	}

	if s.Source == skill.SourceLocal {
		return func() tea.Msg {
			return SkillReadmeMsg{Content: fmt.Sprintf("Local skill: %s\n\n%s", s.Name, s.Description)}
		}
	}

	repoFull := repoFullName(s.URL)
	if repoFull == "" {
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.previewCancelFn = cancel

	return func() tea.Msg {
		content, err := skill.FetchReadme(ctx, repoFull, 10240)
		return SkillReadmeMsg{Content: content, Err: err}
	}
}

// repoFullName extracts "owner/repo" from a GitHub URL.
func repoFullName(u string) string {
	u = strings.TrimRight(u, "/")
	u = strings.TrimSuffix(u, ".git")
	parts := strings.Split(u, "/")
	if len(parts) < 2 {
		return ""
	}
	return parts[len(parts)-2] + "/" + parts[len(parts)-1]
}

// buildClaudeAnalysisCmd builds the claude -p "..." command string.
func buildClaudeAnalysisCmd(s skill.Skill, readmeContent string) string {
	prompt := fmt.Sprintf(
		"Analyze this skill for my workflow (tonys-nix, multi-provider agents, NixOS k8s):\n\nName: %s\nURL: %s\nDescription: %s\n\nREADME:\n%s\n\nTell me: benefits, trade-offs, and how to integrate it.",
		s.Name, s.URL, s.Description, readmeContent,
	)
	return fmt.Sprintf("claude -p %q", prompt)
}

// nextSortBy cycles through sort modes.
func nextSortBy(current skill.SortBy) skill.SortBy {
	switch current {
	case skill.SortByStars:
		return skill.SortByCreated
	case skill.SortByCreated:
		return skill.SortByUpdated
	default:
		return skill.SortByStars
	}
}

// sortByLabel returns the display label for a SortBy value.
func sortByLabel(s skill.SortBy) string {
	switch s {
	case skill.SortByCreated:
		return "Created"
	case skill.SortByUpdated:
		return "Updated"
	default:
		return "Stars"
	}
}

// sortByIcon returns the icon for a SortBy value.
func sortByIcon(s skill.SortBy) string {
	switch s {
	case skill.SortByCreated:
		return "🆕"
	case skill.SortByUpdated:
		return "🔄"
	default:
		return "⭐"
	}
}

