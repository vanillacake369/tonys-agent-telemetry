package archtest

import (
	"sort"
	"strings"
	"testing"
)

// TestKernelPackages_HaveNoInternalImports protects the shared kernel from
// drift. These packages are designed to be import-only sinks — they MUST NOT
// depend on any other internal package (except internal/textutil, which is
// itself a leaf-level shared kernel added in Phase 1 — see textutilAllowedFor).
//
// Snapshot as of 2026-06-13 (PHASE3_SPEC Phase 1):
//   - catalog:   0 internal imports
//   - event:     0 internal imports
//   - control:   0 internal imports (will be renamed → internal/policy in Phase 5.6)
//   - telemetry: 0 internal imports
//   - platform:  0 internal imports
//   - data:      1 internal import = textutil (added Phase 1; will be deleted in Phase 5.8)
//   - textutil:  0 internal imports (leaf-level kernel)
func TestKernelPackages_HaveNoInternalImports(t *testing.T) {
	// leafKernelsAllowedFor: certain kernel packages may consume the
	// leaf-level shared utilities introduced in Phase 1/4 of PHASE3_SPEC
	// (textutil, pricing, clock, appconfig, parallelmap). These are
	// utility-only and import nothing themselves; they participate in
	// kernel-level dependency without forming a cycle.
	//
	// internal/data is NO LONGER a kernel after Phase R1 — it is a
	// dissolving shim that now aliases types from internal/session.
	// Tracked by TestSessionFacade_AllowedImports below.
	leafAllowedFor := map[string]map[string]bool{
		// infrastructure/telemetry consumes domain/trace (canonical Span,
		// SpanNode, BuildForests) after Move 1 of the layer reorg.
		"internal/infrastructure/telemetry": {
			"internal/domain/trace": true,
		},
	}
	kernels := []string{
		"internal/infrastructure/catalog",
		"internal/infrastructure/event",
		"internal/infrastructure/control",
		"internal/infrastructure/telemetry",
		"internal/infrastructure/platform",
		"internal/shared/textutil",
		"internal/infrastructure/pricing",
		"internal/infrastructure/clock",
		"internal/infrastructure/appconfig",
		"internal/infrastructure/parallelmap",
	}
	for _, pkg := range kernels {
		t.Run(pkg, func(t *testing.T) {
			imports := PackageImports(t, pkg)
			if allowed, ok := leafAllowedFor[pkg]; ok {
				for leaf := range allowed {
					delete(imports, leaf)
				}
			}
			if len(imports) == 0 {
				return
			}
			t.Errorf("%s must not import other internal packages; found: %v",
				pkg, sortedKeys(imports))
		})
	}
}

// TestAnalyticsPackages_HaveBoundedImports pins the dependency footprint of
// each analytics package. New cross-domain imports (e.g. signal → trends)
// would indicate a domain leak that the refactor must prevent.
//
// Each entry: package → allowed internal-import set (exact match).
//
// Phase 5 thin-façade packages (session/cost/trace/skilladvisory/policy/
// longitudinal) are also constrained here so the future-domain rule is
// not bypassed by their indirect access to data through aliases. Until
// Phase 5.8 dissolves internal/data, each façade may import a specific
// underlying implementation pkg and the shared kernel only.
func TestAnalyticsPackages_HaveBoundedImports(t *testing.T) {
	allowed := map[string][]string{
		"internal/infrastructure/signal":      {"internal/infrastructure/telemetry"},
		"internal/infrastructure/recommender": {"internal/infrastructure/catalog", "internal/infrastructure/signal"},
		"internal/infrastructure/snapshot":    {"internal/infrastructure/telemetry"},
		"internal/infrastructure/signalstore": {"internal/infrastructure/signal"},
		"internal/infrastructure/trends":      {"internal/infrastructure/signal", "internal/infrastructure/signalstore", "internal/infrastructure/telemetry"},
		"internal/infrastructure/skill":       {"internal/infrastructure/platform"},
		// Phase 5 façades — explicit allow-list so a future commit
		// cannot expand them without updating this test.
		"internal/domain/hookconfig":    {},
		"internal/domain/session":       {},
		"internal/domain/cost":          {"internal/infrastructure/pricing", "internal/domain/session"},
		"internal/domain/trace":         {"internal/infrastructure/telemetry"},
		"internal/domain/skilladvisory": {"internal/infrastructure/catalog", "internal/infrastructure/recommender", "internal/infrastructure/signal", "internal/infrastructure/skill"},
		"internal/domain/policy":        {"internal/infrastructure/control"},
		"internal/domain/longitudinal":  {"internal/infrastructure/signalstore", "internal/infrastructure/trends"},
	}
	for pkg, allow := range allowed {
		t.Run(pkg, func(t *testing.T) {
			got := PackageImports(t, pkg)
			diff := setDiff(got, allow)
			if len(diff) > 0 {
				t.Errorf("%s has unexpected internal imports: %v (allowed: %v)",
					pkg, diff, allow)
			}
		})
	}
}

// pinnedProviderPackages enumerates every provider/* package whose imports
// must be constrained. Stale entries here are an active hazard: they cause
// the rule to silently t.Skipf, leaving the boundary unenforced. The
// TestPinnedPackagePaths_AllExist guard below fails CI before any drift.
var pinnedProviderPackages = []string{
	"internal/infrastructure/provider",
	"internal/infrastructure/provider/claudecode",
	"internal/infrastructure/provider/otlp",
	"internal/infrastructure/provider/vllm",
	"internal/infrastructure/provider/ollama",
}

// pinnedSinkPackages: same contract as pinnedProviderPackages, for sinks.
var pinnedSinkPackages = []string{
	"internal/infrastructure/sink/otlp",
}

// TestProviderPackages_OnlyImportTelemetry pins every provider/* package to
// the telemetry kernel + the shared provider helpers. A provider that starts
// importing tui or data has crossed a layer boundary.
func TestProviderPackages_OnlyImportTelemetry(t *testing.T) {
	allowed := []string{
		"internal/infrastructure/telemetry",
		"internal/infrastructure/provider", // sub-packages may use the shared helpers (RecoverIngest, safety)
	}
	for _, pkg := range pinnedProviderPackages {
		t.Run(pkg, func(t *testing.T) {
			if !PackageExists(t, pkg) {
				t.Skipf("%s does not exist yet", pkg)
			}
			got := PackageImports(t, pkg)
			diff := setDiff(got, allowed)
			if len(diff) > 0 {
				t.Errorf("%s must only import %v; also imports %v",
					pkg, allowed, diff)
			}
		})
	}
}

// TestSinkPackages_OnlyImportTelemetry pins the sink layer to the kernel.
func TestSinkPackages_OnlyImportTelemetry(t *testing.T) {
	allowed := []string{"internal/infrastructure/telemetry"}
	for _, pkg := range pinnedSinkPackages {
		t.Run(pkg, func(t *testing.T) {
			if !PackageExists(t, pkg) {
				t.Skipf("%s does not exist yet", pkg)
			}
			got := PackageImports(t, pkg)
			diff := setDiff(got, allowed)
			if len(diff) > 0 {
				t.Errorf("%s must only import %v; also imports %v",
					pkg, allowed, diff)
			}
		})
	}
}

// TestPinnedPackagePaths_AllExist catches the "stale path silently skips"
// rot pattern: if a pinned provider/sink path no longer resolves to a real
// package, the boundary rule above degenerates into a no-op skip. This
// guard fails loudly so the path is corrected (or the entry removed) at
// the moment of drift, not months later.
func TestPinnedPackagePaths_AllExist(t *testing.T) {
	cases := []struct {
		group   string
		varName string
		paths   []string
	}{
		{"providers", "pinnedProviderPackages", pinnedProviderPackages},
		{"sinks", "pinnedSinkPackages", pinnedSinkPackages},
	}
	for _, c := range cases {
		for _, p := range c.paths {
			t.Run(c.group+"/"+p, func(t *testing.T) {
				if !PackageExists(t, p) {
					t.Errorf("pinned %s path %q does not resolve to a real package — "+
						"either fix the path or remove the entry from %s",
						c.group, p, c.varName)
				}
			})
		}
	}
}

// TestTUI_DoesNotGrowItsImports is a SNAPSHOT test — it locks in tui's current
// dependency footprint so Phase 1-5 cannot accidentally ADD a new domain
// import. Phase 6 will reduce this set; until then it can only shrink, never
// grow. If you legitimately need to add an import, update this allowlist AND
// document the reason in PHASE3_SPEC change log.
func TestTUI_DoesNotGrowItsImports(t *testing.T) {
	allowed := []string{
		"internal/infrastructure/catalog",
		"internal/infrastructure/control",
		"internal/infrastructure/event",
		"internal/domain/hookconfig",              // added Phase 5.1
		"internal/infrastructure/source/agentcli", // Phase L1 (replaces internal/data)
		"internal/infrastructure/platform",
		"internal/infrastructure/provider/claudecode",
		"internal/infrastructure/recommender",
		"internal/infrastructure/signal",
		"internal/infrastructure/signalstore",
		"internal/infrastructure/skill",
		"internal/infrastructure/telemetry",
		"internal/shared/textutil", // added Phase 1
		"internal/infrastructure/trends",
	}
	got := PackageImports(t, "internal/presentation/tui")
	diff := setDiff(got, allowed)
	if len(diff) > 0 {
		t.Errorf("internal/tui grew its import set (PHASE3 SNAPSHOT regression): %v\n"+
			"If this is intentional, update the allowlist in TestTUI_DoesNotGrowItsImports.",
			diff)
	}
}

// TestFutureDomainPackages_NoCrossDomainImports applies forward-compatibility
// rules to the domain packages that will be created in Phase 5. Each rule
// no-ops until the package exists, then enforces the boundary.
//
// This is the load-bearing test for the strangler: it catches the moment a
// new domain package is born with a forbidden import already in it.
func TestFutureDomainPackages_NoCrossDomainImports(t *testing.T) {
	// Each domain pkg → packages it MUST NOT import. The list is
	// intentionally explicit (not "everything except X") so a new shared
	// kernel addition doesn't accidentally lock domains out of legitimate
	// shared infra.
	rules := map[string][]string{
		"internal/domain/session": {
			"internal/domain/cost", "internal/domain/trace", "internal/domain/skilladvisory",
			"internal/domain/policy", "internal/domain/hookconfig", "internal/domain/longitudinal",
			"internal/presentation/tui", "internal/composition/pipeline",
		},
		"internal/domain/cost": {
			// Cost MAY depend on Session (cost observes session, not the
			// other way around — DDD: aggregate-of-aggregate). Listed in
			// the analytics-bounded-imports allow-list below.
			"internal/domain/trace", "internal/domain/skilladvisory",
			"internal/domain/policy", "internal/domain/hookconfig", "internal/domain/longitudinal",
			"internal/presentation/tui", "internal/composition/pipeline",
		},
		"internal/domain/trace": {
			"internal/domain/session", "internal/domain/cost", "internal/domain/skilladvisory",
			"internal/domain/policy", "internal/domain/hookconfig", "internal/domain/longitudinal",
			"internal/presentation/tui", "internal/composition/pipeline",
		},
		"internal/domain/skilladvisory": {
			"internal/domain/session", "internal/domain/cost",
			"internal/domain/policy", "internal/domain/hookconfig", "internal/domain/longitudinal",
			"internal/presentation/tui", "internal/composition/pipeline",
		},
		"internal/domain/policy": {
			"internal/domain/session", "internal/domain/cost", "internal/domain/trace",
			"internal/domain/skilladvisory", "internal/domain/hookconfig", "internal/domain/longitudinal",
			"internal/presentation/tui", "internal/composition/pipeline",
		},
		"internal/domain/hookconfig": {
			"internal/domain/session", "internal/domain/cost", "internal/domain/trace",
			"internal/domain/skilladvisory", "internal/domain/policy", "internal/domain/longitudinal",
			"internal/presentation/tui", "internal/composition/pipeline",
		},
		"internal/domain/longitudinal": {
			"internal/domain/session", "internal/domain/cost",
			"internal/domain/policy", "internal/domain/hookconfig",
			"internal/presentation/tui", "internal/composition/pipeline",
		},
		"internal/composition/pipeline": {
			// Pipeline is the controller-helper layer. It must NOT depend on
			// any domain package or on tui. It composes shared kernel only.
			"internal/domain/session", "internal/domain/cost", "internal/domain/trace",
			"internal/domain/skilladvisory", "internal/domain/policy", "internal/domain/hookconfig",
			"internal/domain/longitudinal", "internal/presentation/tui",
		},
	}

	for pkg, forbidden := range rules {
		t.Run(pkg, func(t *testing.T) {
			if !PackageExists(t, pkg) {
				t.Skipf("%s does not exist yet — rule will activate at creation", pkg)
			}
			got := PackageImports(t, pkg)
			for _, ban := range forbidden {
				if got[ban] {
					t.Errorf("%s must not import %s", pkg, ban)
				}
			}
		})
	}
}

// TestNoInternalPackage_ImportsMain verifies no internal package imports the
// module root (which would create a cycle and indicates a controller
// inversion). Compile-time check too, but explicit fitness lets us point at
// the offender if Go ever loosens this.
func TestNoInternalPackage_ImportsMain(t *testing.T) {
	for _, pkg := range AllInternalPackages(t) {
		imports := PackageImports(t, pkg)
		for imp := range imports {
			if imp == "" || imp == "." {
				t.Errorf("%s imports the main package", pkg)
			}
		}
	}
}

// ── helpers ───────────────────────────────────────────────────────────────────

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func setDiff(got map[string]bool, allowed []string) []string {
	allow := map[string]bool{}
	for _, a := range allowed {
		allow[a] = true
	}
	// Also tolerate sub-package imports for any allowed root
	// (e.g. allowed "internal/infrastructure/provider" → "internal/infrastructure/provider/claudecode" OK).
	isAllowed := func(p string) bool {
		if allow[p] {
			return true
		}
		for a := range allow {
			if strings.HasPrefix(p, a+"/") {
				return true
			}
		}
		return false
	}
	var out []string
	for p := range got {
		if !isAllowed(p) {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}
