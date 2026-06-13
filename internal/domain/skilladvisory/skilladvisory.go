// Package skilladvisory is the Skill Advisory bounded context. PHASE3
// Phase 5.5 introduced it as a namespace re-export over the existing
// catalog / signal / recommender / skill packages. Sub-packages stay
// where they are physically (no file moves) until callers complete
// their import-path migration; the value is that "Skill Advisory" now
// has a single typed entry point regardless of which sub-system a
// caller needs.
package skilladvisory

import (
	"github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/catalog"
	"github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/recommender"
	"github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/signal"
	"github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/skill"
)

type (
	// CatalogItem is one best-practice catalog entry (skill / agent / template).
	CatalogItem = catalog.Item

	// Signal is one DAG-derived behavioural observation.
	Signal = signal.Signal

	// SignalType enumerates the signal categories.
	SignalType = signal.SignalType

	// Engine is the recommendation engine.
	Engine = recommender.Engine

	// ExtractOpts tunes Extract behaviour.
	ExtractOpts = signal.ExtractOpts

	// Recommendation is an evidence-backed catalog suggestion.
	Recommendation = recommender.Recommendation

	// Skill is one locally-installed skill record.
	Skill = skill.Skill
)

// DefaultExtractOpts returns the canonical Extract configuration.
var DefaultExtractOpts = signal.DefaultExtractOpts

// Extract runs the signal-extraction pipeline over a forest.
var Extract = signal.Extract

// NewEngine returns a recommendation engine; call Engine.Recommend
// to turn signals + catalog into evidence-backed recommendations.
var NewEngine = recommender.NewEngine

// EnforceEvidence panics if any recommendation lacks evidence (used in
// tests as a strict gate).
var EnforceEvidence = recommender.EnforceEvidence

// FilterEvidenced returns only the evidence-backed recommendations.
var FilterEvidenced = recommender.FilterEvidenced

// ScanLocal walks ~/.claude/skills + project-local skills.
var ScanLocal = skill.ScanLocal
