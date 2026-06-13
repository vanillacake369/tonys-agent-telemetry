// Package policy is the Policy Enforcement bounded context. PHASE3
// Phase 5.6 introduced it as a thin façade over internal/control
// (which is scheduled to be renamed to policy in the actual filesystem
// move). For now, callers can migrate import paths through here.
package policy

import "github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/control"

type (
	// Policy is the runtime governance configuration loaded from policy.toml.
	Policy = control.Policy

	// Decision is the engine's verdict for a PreToolUse / PostToolUse call.
	Decision = control.Decision

	// Engine evaluates Policy decisions.
	Engine = control.Engine

	// BudgetStore tracks live per-session / per-day token spend.
	BudgetStore = control.BudgetStore

	// DenialLog records every blocked tool invocation.
	DenialLog = control.DenialLog

	// Denial is one entry in the DenialLog.
	Denial = control.Denial
)

// LoadPolicy loads a policy.toml file.
var LoadPolicy = control.LoadPolicy

// NewEngine constructs an Engine from a Policy and a BudgetStore.
var NewEngine = control.NewEngine

// NewBudgetStore opens (or creates) the budget tracker file.
var NewBudgetStore = control.NewBudgetStore

// NewDenialLog opens (or creates) the denial log file.
var NewDenialLog = control.NewDenialLog
