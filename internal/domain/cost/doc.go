// Package cost is the Cost Accounting bounded context.
//
// One concept: tokens × model rate → USD, rolled up by session, model,
// project, and day. Cost observes Session (Session is the aggregate
// identity); Cost never modifies Session.
//
// Ubiquitous language:
//
//   SessionCost   — aggregate root (cost roll-up for one session)
//   ModelStats    — value object (token + cost + turn rollup per model)
//   ToolStat      — value object (tool name + invocation count)
//   CostSummary   — aggregate across many SessionCosts
//   Repository    — domain contract: "supplies SessionCosts from storage"
//   Calculate     — domain service (delegates to internal/pricing SSoT)
//
// Public surface (consumed by tui/tab_cost):
//
//   - The 4 value/aggregate types above
//   - Repository interface (spec)
//   - Calculate (pricing entry point)
//
// FDD feature ownership:
//
//   Feature                        Owner
//   ─────────────────────────────  ─────
//   Roll up tokens × rate → USD    Calculate (delegates to pricing)
//   Discover costs across sources  Repository.Discover (per-source)
//   Aggregate across sessions      Summarize (transitional — in data)
//
// Boundary (enforced by test/archtest):
//
//   - May import: pricing (SSoT for rates), session (cost observes
//     SessionID + ProviderName), and the shared kernel
//   - Must NOT import: trace, skilladvisory, policy, hookconfig,
//     longitudinal, tui, pipeline
//   - Session must NOT import cost (DDD: aggregate ownership one-way)
//
// Phase R1 (complete): types live here as the canonical home. The
// pricing table moved to internal/pricing in Phase 4 already.
// Function bodies (ParseSessionCost, DiscoverAllCosts, Summarize)
// still live in internal/data as a transitional shim and migrate
// here in subsequent phases.
package cost
