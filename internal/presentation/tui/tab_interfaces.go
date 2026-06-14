package tui

// tab_interfaces.go is the single canonical location for proving — at
// compile time — that every concrete Tab type in this package satisfies
// the TabModel interface declared in app.go. PHASE3 follow-up: instead
// of relying on the Bubble Tea runtime to discover an interface
// mismatch (which panics on the first method call), the assertions
// below fail the build the moment any TabModel implementation drifts
// from the contract.
//
// Why one file: TabModel is declared in app.go, and one centralized
// proof location makes it impossible to add a new Tab without also
// asserting its interface satisfaction. Per-file assertions would
// scatter the contract and let a typo escape into runtime.

var (
	_ TabModel = (*SessionsTab)(nil)
	_ TabModel = SessionsTab{}

	_ TabModel = (*SkillsTab)(nil)
	_ TabModel = SkillsTab{}

	_ TabModel = (*CostTab)(nil)
	_ TabModel = CostTab{}

	_ TabModel = (*HooksTab)(nil)
	_ TabModel = HooksTab{}

	_ TabModel = (*DAGTab)(nil)

	_ TabModel = (*ControlTab)(nil)
	_ TabModel = ControlTab{}

	// TrendsTab uses pointer receivers — value form does not satisfy.
	_ TabModel = (*TrendsTab)(nil)

	_ TabModel = (*PlaceholderTab)(nil)
	_ TabModel = PlaceholderTab{}
)
