package tui

// tab_skills_render.go owns the catalog + skill-list + preview render
// helpers. Split out of tab_skills.go so the state-machine code does
// not interleave with formatting. Catalog rendering stays here (not in
// catalog/) because lipgloss styling is presentation-layer concern.

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/catalog"
	"github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/skill"
)

func (t SkillsTab) renderCatalogSection(width int) string {
	sep := lipgloss.NewStyle().Foreground(colorDim).Render(strings.Repeat("─", min(width, 80)))
	attributionLine := lipgloss.NewStyle().Foreground(colorDim).Italic(true).Render(catalog.Attribution)

	var body string

	// Loading state: catalogItems == nil means no message received yet.
	if t.catalogItems == nil && t.catalogErr == nil {
		body = lipgloss.NewStyle().Foreground(colorDim).Italic(true).Render("Loading catalog...")
		return strings.Join([]string{sep, body, attributionLine}, "\n")
	}

	// Error state.
	if t.catalogErr != nil {
		body = lipgloss.NewStyle().Foreground(colorDim).Italic(true).
			Render("Catalog unavailable: " + t.catalogErr.Error())
		return strings.Join([]string{sep, body, attributionLine}, "\n")
	}

	n := len(t.catalogItems)
	minViable := catalog.ResolveMinViable(os.Getenv("TONYS_CATALOG_MIN"))

	// Below-minimum warning: show partial warning, no item list.
	if n < minViable {
		warning := lipgloss.NewStyle().Foreground(colorDim).
			Render(fmt.Sprintf("Catalog partial (%d/%d) — refresh required", n, minViable))
		return strings.Join([]string{sep, warning, attributionLine}, "\n")
	}

	// Title row with staleness indicator.
	age := time.Since(t.catalogFetchedAt)
	stale := age >= catalog.DefaultTTL
	ageStr := formatAge(age)

	titleText := fmt.Sprintf("Best-practice catalog (%d items, fetched %s ago)", n, ageStr)
	if stale {
		titleText = "(stale) " + titleText
	}
	titleLine := lipgloss.NewStyle().Foreground(colorPrimary).Bold(true).Render(titleText)

	// Item list: up to catalogMaxItems entries.
	var rows []string
	limit := n
	if limit > catalogMaxItems {
		limit = catalogMaxItems
	}
	for _, item := range t.catalogItems[:limit] {
		icon := catalogTypeIcon(item.Type)
		tagsStr := strings.Join(item.Tags, ", ")
		line := fmt.Sprintf("[%s] %s", icon, item.Title)
		if tagsStr != "" {
			line += fmt.Sprintf("  tags: %s", tagsStr)
		}
		rows = append(rows, lipgloss.NewStyle().Foreground(colorText).Render(line))
	}

	parts := make([]string, 0, 2+len(rows)+1)
	parts = append(parts, sep, titleLine)
	parts = append(parts, rows...)
	parts = append(parts, attributionLine)
	return strings.Join(parts, "\n")
}

// catalogTypeIcon returns a short text icon for a catalog ItemType.
func catalogTypeIcon(t catalog.ItemType) string {
	switch t {
	case catalog.ItemTypeSkill:
		return "skill"
	case catalog.ItemTypeTemplate:
		return "tmpl"
	case catalog.ItemTypeAgent:
		return "agent"
	case catalog.ItemTypeHook:
		return "hook"
	default:
		return "?"
	}
}

// formatAge formats a duration as a human-readable age string.
func formatAge(d time.Duration) string {
	if d < time.Minute {
		return "just now"
	}
	if d < time.Hour {
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
	if d < 24*time.Hour {
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}

// renderSkillListWithSearch renders a search input (with sort label) followed by the skill list.
// The search input is embedded at the top of the panel content area.
// Column widths in the header must match those used in formatSkillLine (SSoT).
func (t SkillsTab) renderSkillListWithSearch(width, height int) string {
	sortLabel := fmt.Sprintf("Sort: %s %s", sortByIcon(t.sortBy), sortByLabel(t.sortBy))
	sortRendered := lipgloss.NewStyle().Foreground(colorPrimary).Bold(true).Render(sortLabel)
	sortWidth := lipgloss.Width(sortRendered) + 2
	inputWidth := max(1, width-sortWidth-2)
	searchLine := lipgloss.JoinHorizontal(
		lipgloss.Center,
		lipgloss.NewStyle().Width(inputWidth).Render(" "+t.searchInput.View()),
		lipgloss.NewStyle().Width(sortWidth).Align(lipgloss.Right).Render(sortRendered),
	)
	headerStyle := lipgloss.NewStyle().Foreground(colorPrimary).Bold(true)
	dimSep := lipgloss.NewStyle().Foreground(colorDim)

	// Wide-mode column widths: same as formatSkillLine (SSoT).
	srcH := PadToWidth("SRC", 4)
	nameH := PadToWidth("NAME", 22)
	metaH := "META"
	headerLine := headerStyle.Render("   " + srcH + nameH + metaH)
	sepLine := dimSep.Render(strings.Repeat("─", min(width, 60)))

	listHeight := max(1, height-3) // search + header + sep
	listContent := t.renderSkillList(width, listHeight)
	return searchLine + "\n" + headerLine + "\n" + sepLine + "\n" + listContent
}

// renderSkillList renders the left panel with the filtered skill list.
func (t SkillsTab) renderSkillList(width, height int) string {
	if t.loading {
		return RenderEmptyState("Loading skills...", width, height)
	}

	query := t.searchInput.Value()
	baseStyle := lipgloss.NewStyle().Foreground(colorText)

	var rows []string

	// Show the filtered skill items.
	if len(t.filtered) > 0 {
		scrollOffset := t.cursor - height + 1
		if scrollOffset < 0 {
			scrollOffset = 0
		}

		for i := scrollOffset; i < len(t.filtered) && i < scrollOffset+height; i++ {
			s := t.filtered[i]
			line := formatSkillLine(s, max(1, width-3))
			if query != "" {
				line = HighlightMatch(line, query, baseStyle)
			}
			rows = append(rows, RenderListItem(line, i == t.cursor, width))
		}
	}

	// Show GitHub loading indicator if a fetch is in progress.
	if t.githubLoading && len(rows) < height {
		loadingLine := lipgloss.NewStyle().Foreground(colorDim).Italic(true).Render("── Searching GitHub, registries, npm... ──")
		rows = append(rows, loadingLine)
	}

	if len(rows) == 0 {
		if t.githubLoading {
			return RenderLoadingState(width, height)
		}
		return RenderEmptyState("No skills found", width, height)
	}

	// Show result count at the bottom if there's room.
	if len(t.filtered) > height && len(rows) < height {
		countLine := lipgloss.NewStyle().Foreground(colorDim).
			Render(fmt.Sprintf("── %d results ──", len(t.filtered)))
		rows = append(rows, countLine)
	}

	return strings.Join(rows, "\n")
}

// formatSkillLine formats a single skill entry for display using PadToWidth for
// CJK-safe column alignment. Column widths mirror those in renderSkillListWithSearch (SSoT).
// src(4) + name(22) + meta(remaining).
func formatSkillLine(s skill.Skill, maxWidth int) string {
	var icon, meta string
	switch s.Source {
	case skill.SourceLocal:
		icon = "📁"
		meta = "local"
	case skill.SourceGitHub:
		icon = "📦"
		meta = fmt.Sprintf("⭐%d", s.Stars)
	case skill.SourceNPM:
		icon = "📦"
		meta = fmt.Sprintf("npm %d", s.Stars)
	case skill.SourceAwesome:
		icon = "📋"
		meta = "awesome"
	default:
		icon = "📦"
		meta = fmt.Sprintf("⭐%d", s.Stars)
	}

	// src column: icon + space = 4 display cells
	srcCol := PadToWidth(icon, 4)
	// name column: 22 display cells (truncated if needed)
	nameTrunc := lipgloss.NewStyle().MaxWidth(20).Render(s.Name)
	nameCol := PadToWidth(nameTrunc, 22)
	// meta: fills the remainder
	metaCol := fmt.Sprintf("  %s", meta)

	line := srcCol + nameCol + metaCol
	if lipgloss.Width(line) > maxWidth {
		return lipgloss.NewStyle().MaxWidth(maxWidth).Render(line)
	}
	return line
}

// renderPreview renders the right preview panel content.
func (t SkillsTab) renderPreview(width, height int) string {
	if len(t.filtered) == 0 {
		return lipgloss.NewStyle().Foreground(colorDim).Italic(true).Render("No skill selected")
	}

	if t.preview == "" {
		return lipgloss.NewStyle().Foreground(colorDim).Italic(true).Render("Loading preview...")
	}

	contentWidth := max(10, width-2)
	content := wrapLines(t.preview, contentWidth, max(1, height))

	return lipgloss.NewStyle().
		Width(max(0, width)).
		Height(max(0, height)).
		Render(content)
}
