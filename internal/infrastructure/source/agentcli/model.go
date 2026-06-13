// Package data is in the final stages of dissolution (PHASE3 Phase
// R1-R5). All domain types are now aliased to their canonical homes
// (internal/session, internal/cost). Function bodies remain here
// during the transition and migrate in subsequent steps. When this
// package is empty it is deleted entirely.
package agentcli

import (
	"github.com/vanillacake369/tonys-agent-telemetry/internal/domain/cost"
	"github.com/vanillacake369/tonys-agent-telemetry/internal/domain/session"
)

// ── Session domain (canonical home: internal/session) ──

type (
	Session    = session.Session
	Agent      = session.Agent
	Turn       = session.Turn
	DetailTurn = session.DetailTurn
	ToolCall   = session.ToolCall
	FileChange = session.FileChange

	ProviderName = session.ProviderName
)

const (
	ProviderClaude = session.ProviderClaude
	ProviderCodex  = session.ProviderCodex
	ProviderGemini = session.ProviderGemini
)

// ── Cost domain (canonical home: internal/cost) ──

type (
	SessionCost = cost.SessionCost
	ModelStats  = cost.ModelStats
	ToolStat    = cost.ToolStat
	CostSummary = cost.CostSummary
)
