// Package policy is the Policy Enforcement bounded context.
//
// One concept: runtime governance for agent tool calls — what is
// allowed, what is denied, what live budget is left. The hook handler
// reads a Decision from Engine.PreToolUse and exits non-zero on Block.
//
// Public surface:
//
//   Policy           — the parsed policy.toml configuration
//   Decision         — Allow / Block + reason
//   Engine           — evaluates PreToolUse / PostToolUse
//   BudgetStore      — live per-session and per-day USD tracker (flock + atomic write)
//   DenialLog        — append-only audit of every Block
//   Denial           — one entry in the audit log
//   LoadPolicy(path) — TOML parser
//   NewEngine(policy, budget) *Engine
//   NewBudgetStore(path) *BudgetStore
//   NewDenialLog(path) *DenialLog
//
// Phase 5.6 status: thin façade over internal/control. Phase 6 will
// rename the implementation directory to internal/policy.
//
// Boundary: policy consumes only the pricing kernel (for budget
// arithmetic). Does not import session/cost/trace/etc. Enforced by
// archtest.
package policy
