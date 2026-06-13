package tui

import "github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/catalog"

// SkillsView is the interface App.Update uses to read SkillsTab state
// without a concrete-type cast. PHASE3 Phase 6 introduces this
// boundary so any future refactor of SkillsTab (split into multiple
// files, rename, replace) cannot panic the App at runtime.
//
// Compile-time assertion lives below — if SkillsTab changes shape and
// no longer satisfies this interface, the build fails immediately.
type SkillsView interface {
	CatalogItems() []catalog.Item
	LocalSkillNames() []string
}

var _ SkillsView = (*SkillsTab)(nil)
var _ SkillsView = SkillsTab{}
