// Package appconfig is the single source of truth for environment
// variables and command-line flags that influence runtime behaviour.
// It exists to consolidate the scattered os.Getenv calls that lived
// across internal/tui, internal/catalog, and individual provider
// packages — each of which previously re-read environment values on
// every call, sometimes inside render hot paths.
//
// Usage: main.go calls Load() once at startup and threads the returned
// Config into downstream constructors. Callers must not read these env
// vars directly any more.
package appconfig

import (
	"os"
	"strconv"
	"sync"
)

// Config holds every env-var-driven knob the application exposes.
type Config struct {
	// TUI / DAG
	MaxSpans int    // TONYS_MAX_SPANS — span buffer cap in the TUI (default 50000)
	OTLPBind string // TONYS_OTLP_BIND — OTLP receiver bind addr (default 127.0.0.1:4318)

	// Skill advisory
	CatalogPath string // TONYS_CATALOG_PATH — best-practice catalog cache path
	CatalogMin  int    // TONYS_CATALOG_MIN — minimum viable catalog entries (default 100)

	// Signal store
	SignalStorePath string // TONYS_SIGNAL_STORE — override the signal store directory

	// Debug / dev
	DebugLogEnabled bool // TAT_DEBUG=1 — log to /tmp/tat-debug.log instead of discarding
}

// Defaults returns the zero-state Config (env vars unset).
func Defaults() Config {
	return Config{
		MaxSpans:   50_000,
		OTLPBind:   "127.0.0.1:4318",
		CatalogMin: 100,
	}
}

// Load reads every supported env var and merges over Defaults(). Call
// once at startup; thread the result through constructors.
func Load() Config {
	c := Defaults()
	if v := os.Getenv("TONYS_MAX_SPANS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			c.MaxSpans = n
		}
	}
	if v := os.Getenv("TONYS_OTLP_BIND"); v != "" {
		c.OTLPBind = v
	}
	if v := os.Getenv("TONYS_CATALOG_PATH"); v != "" {
		c.CatalogPath = v
	}
	if v := os.Getenv("TONYS_CATALOG_MIN"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			c.CatalogMin = n
		}
	}
	if v := os.Getenv("TONYS_SIGNAL_STORE"); v != "" {
		c.SignalStorePath = v
	}
	if os.Getenv("TAT_DEBUG") == "1" {
		c.DebugLogEnabled = true
	}
	return c
}

// Cached returns a process-wide singleton Config initialised on first
// call. Convenience for hot paths that previously called os.Getenv
// repeatedly; new code should prefer passing Config explicitly.
var (
	cachedOnce sync.Once
	cached     Config
)

func Cached() Config {
	cachedOnce.Do(func() { cached = Load() })
	return cached
}
