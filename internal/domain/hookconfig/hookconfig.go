// Package hookconfig owns the domain model for Claude Code's
// `~/.claude/settings.json` hook + status-line configuration. PHASE3
// Phase 5.1 extracted these types out of internal/tui/tab_hooks.go
// so they can be consumed by non-UI tooling (CLI, validators,
// future migrations) without pulling Bubble Tea into the dep graph.
//
// This is a small "domain" — read-only, no lifecycle, no invariants
// to enforce. Its sole job is to define the schema and load it.
package hookconfig

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// Config represents the parsed hook/harness configuration.
type Config struct {
	Hooks      map[string][]Group `json:"hooks"`
	StatusLine *StatusLine        `json:"statusLine,omitempty"`
}

// Group represents a matcher + list of hooks for a given event.
type Group struct {
	Matcher string  `json:"matcher"`
	Hooks   []Entry `json:"hooks"`
}

// Entry is a single hook command definition.
type Entry struct {
	Type    string `json:"type"`
	Command string `json:"command"`
	Timeout int    `json:"timeout"`
}

// StatusLine represents the statusLine block.
type StatusLine struct {
	Type    string `json:"type"`
	Command string `json:"command"`
}

// Load reads and parses ~/.claude/settings.json. Returns the parsed
// Config plus any I/O or JSON error.
func Load() (Config, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Config{}, fmt.Errorf("cannot determine home dir: %w", err)
	}
	return LoadFrom(filepath.Join(home, ".claude", "settings.json"))
}

// LoadFrom is the test-friendly variant taking an explicit path.
func LoadFrom(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("cannot read settings: %w", err)
	}

	var raw struct {
		Hooks      map[string]json.RawMessage `json:"hooks"`
		StatusLine *StatusLine                `json:"statusLine"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return Config{}, fmt.Errorf("invalid JSON: %w", err)
	}

	config := Config{
		Hooks:      make(map[string][]Group),
		StatusLine: raw.StatusLine,
	}
	for event, rawGroups := range raw.Hooks {
		var groups []Group
		if err := json.Unmarshal(rawGroups, &groups); err != nil {
			continue
		}
		config.Hooks[event] = groups
	}
	return config, nil
}
