// Package skilladvisory is the Skill Advisory bounded context.
//
// One concept: DAG-derived behavioural signals are matched against a
// best-practice catalog to produce evidence-backed recommendations.
// "Use this skill" is only ever stated with a Signal pointer + a
// CatalogItem citation; the recommender package enforces that
// invariant via FilterEvidenced + EnforceEvidence.
//
// Sub-system layout (all reachable through this namespace):
//
//   CatalogItem, Signal, SignalType, ExtractOpts, Recommendation,
//   Skill                                         — domain value types
//   Engine, NewEngine                             — recommendation engine
//   DefaultExtractOpts, Extract                   — signal extraction
//   ScanLocal                                     — installed-skill scan
//   EnforceEvidence, FilterEvidenced              — evidence-policy gates
//
// Pipeline: Forest → Extract(Forest, opts) → []Signal → Engine.Recommend(signals, catalog) → []Recommendation
//
// Phase 5.5 status: namespace re-export over internal/{catalog, signal,
// recommender, skill}. The four sub-packages stay where they are
// physically; this façade gives callers a single typed entry point and
// is constrained by archtest so they cannot accidentally cross-import.
//
// Boundary: skilladvisory consumes catalog + recommender + signal +
// skill only. Does not import session/cost/trace/policy/hookconfig/
// longitudinal/tui/pipeline. Enforced by archtest.
package skilladvisory
