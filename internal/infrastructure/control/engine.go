package control

import (
	"fmt"
	"time"
)

// Decision is the outcome of a policy evaluation.
type Decision struct {
	Action string // "allow" | "deny" | "warn"
	Reason string
	Detail string
}

// Engine evaluates policy decisions against live budget state.
type Engine struct {
	policy  Policy
	budgets *BudgetStore
	denials *DenialLog
}

// NewEngine creates an Engine with the given policy and stores.
func NewEngine(policy Policy, budgets *BudgetStore, denials *DenialLog) *Engine {
	return &Engine{
		policy:  policy,
		budgets: budgets,
		denials: denials,
	}
}

// PreToolUse evaluates policy before a tool executes.
// Order: denylist → allowlist → session budget → daily budget → warn fraction → allow.
func (e *Engine) PreToolUse(sessionID, tool, inputSummary string) Decision {
	target := tool
	if inputSummary != "" {
		target = tool + ":" + inputSummary
	}

	// 1. Denylist check.
	if Match(e.policy.Tools.Denylist, target) {
		return e.denyAndLog(sessionID, target, "tool_denylisted",
			fmt.Sprintf("tool %q matched denylist", target))
	}

	// 2. Allowlist check.
	if len(e.policy.Tools.Allowlist) > 0 && !Match(e.policy.Tools.Allowlist, target) {
		return e.denyAndLog(sessionID, target, "tool_not_allowlisted",
			fmt.Sprintf("tool %q not in allowlist", target))
	}

	// 3. Session budget check. Fail CLOSED on read error — a corrupted or
	// unreadable budget file must not silently bypass the cap.
	if e.policy.Budget.SessionMaxUSD > 0 {
		b, err := e.budgets.Get(sessionID)
		if err != nil {
			return e.denyAndLog(sessionID, target, "budget_read_error",
				fmt.Sprintf("session budget read failed: %v", err))
		}
		if b.CostUSD >= e.policy.Budget.SessionMaxUSD {
			return e.denyAndLog(sessionID, target, "budget_exceeded",
				fmt.Sprintf("session cost $%.4f >= cap $%.2f", b.CostUSD, e.policy.Budget.SessionMaxUSD))
		}
	}

	// 4. Daily budget check. Fail CLOSED on read error.
	if e.policy.Budget.DailyMaxUSD > 0 {
		daily, err := e.budgets.DailyTotal()
		if err != nil {
			return e.denyAndLog(sessionID, target, "budget_read_error",
				fmt.Sprintf("daily budget read failed: %v", err))
		}
		if daily >= e.policy.Budget.DailyMaxUSD {
			return e.denyAndLog(sessionID, target, "budget_exceeded",
				fmt.Sprintf("daily total $%.4f >= cap $%.2f", daily, e.policy.Budget.DailyMaxUSD))
		}
	}

	// 5. Warn fraction check.
	if e.policy.Budget.SessionMaxUSD > 0 && e.policy.Budget.WarnAtFraction > 0 {
		b, err := e.budgets.Get(sessionID)
		if err == nil && b.CostUSD >= e.policy.Budget.WarnAtFraction*e.policy.Budget.SessionMaxUSD {
			return Decision{
				Action: "warn",
				Reason: "approaching_budget",
				Detail: fmt.Sprintf("session cost $%.4f >= %.0f%% of cap $%.2f", b.CostUSD, e.policy.Budget.WarnAtFraction*100, e.policy.Budget.SessionMaxUSD),
			}
		}
	}

	return Decision{Action: "allow"}
}

// denyAndLog builds a deny Decision, appends a matching Denial to the log,
// and returns the Decision. Centralises the timestamp + log append that
// every deny branch needs — keeps the SSoT time.Now() count low and ensures
// no future deny path forgets to write to the audit log.
func (e *Engine) denyAndLog(sessionID, tool, reason, detail string) Decision {
	d := Decision{Action: "deny", Reason: reason, Detail: detail}
	_ = e.denials.Append(Denial{
		Timestamp: time.Now().UTC(),
		SessionID: sessionID,
		Tool:      tool,
		Reason:    d.Reason,
		Detail:    d.Detail,
	})
	return d
}

// PostToolUse updates the session budget with token usage from the assistant turn.
func (e *Engine) PostToolUse(sessionID, model string, inputTokens, outputTokens int) error {
	_, err := e.budgets.Add(sessionID, model, inputTokens, outputTokens, e.policy.Models.Pricing)
	return err
}
