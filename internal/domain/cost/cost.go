package cost

// cost.go is the application-service layer of the Cost Accounting
// bounded context. Types live in types.go. Parsing + summarization
// bodies live in parser_claude.go (and per-provider sources).
//
// This file is intentionally small — its only job is to expose the
// canonical pricing helper at the cost-domain entry point so callers
// don't need to know about the internal/pricing kernel.

import "github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/pricing"

// Calculate is the canonical USD cost helper. Delegates to
// internal/pricing.CalculateDefault — the SSoT for model rates.
var Calculate = pricing.CalculateDefault
