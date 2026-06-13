package cost

import (
	"time"

	"github.com/vanillacake369/tonys-agent-telemetry/internal/domain/session"
)

// SessionCost is the aggregate root of the Cost Accounting bounded
// context. It records what one session cost — tokens, USD, model,
// timing — keyed by SessionID. Identity comes from Session; Cost
// observes Session, never the other way around.
type SessionCost struct {
	SessionID    string
	Provider     session.ProviderName
	Project      string
	Model        string
	InputTokens  int
	OutputTokens int
	CacheRead    int
	CacheWrite   int
	TotalTokens  int
	EstCostUSD   float64
	TurnCount    int
	Duration     time.Duration
	Timestamp    time.Time
	ToolCalls    map[string]int
}

// ModelStats is the aggregated token + cost + turn rollup for one model.
type ModelStats struct {
	Tokens int
	Cost   float64
	Turns  int
}

// ToolStat is a tool name + total invocation count, used for the
// "top tools" leaderboard in CostSummary.
type ToolStat struct {
	Name  string
	Count int
}

// CostSummary is the aggregate across a SessionCost slice — totals
// plus four breakdown dimensions (model, provider, project, day) plus
// a top-N tool leaderboard.
type CostSummary struct {
	TotalCostUSD  float64
	TotalTokens   int
	TotalSessions int
	TotalTurns    int
	TotalDuration time.Duration
	ByModel       map[string]ModelStats
	ByProvider    map[session.ProviderName]ModelStats
	ByProject     map[string]float64
	ByDay         map[string]float64
	TopTools      []ToolStat
}
