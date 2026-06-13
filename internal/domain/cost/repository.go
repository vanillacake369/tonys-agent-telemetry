package cost

// Repository is the Cost Accounting bounded context's outbound
// contract — the spec every cost source must satisfy.
//
// DDD note: in the legacy `data.Provider` interface, cost discovery
// was bundled together with session listing + JSONL preview. That
// over-broad contract is split here so the Cost domain has its own
// minimal repository: a cost source only needs to know how to roll
// up tokens × rates × session metadata. It does NOT need to know
// how to render previews, parse turns, or compute resume commands.
//
// FDD note: the "cost rollup" feature has one and only one source
// of truth here. Adding a new agent CLI's cost source is a one-file
// add — implement Discover(), register, done.
type Repository interface {
	// Discover walks the source's on-disk directory and returns every
	// SessionCost it can produce, sorted newest-first by the source.
	Discover() ([]SessionCost, error)
}
