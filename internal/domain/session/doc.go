// Package session is the Session bounded context.
//
// One concept: a user × agent interaction, identified by SessionID,
// composed of Turns (user prompt + agent response pairs) with attached
// ToolCalls and FileChanges. Sessions are discovered from on-disk
// JSONL/log directories produced by Claude Code, Codex, or Gemini.
//
// Ubiquitous language:
//
//   Session       — aggregate root (one user × agent session)
//   Turn          — value object (one user/assistant exchange, preview)
//   DetailTurn    — value object (full-fidelity turn for detail view)
//   ToolCall      — value object (tool_use invocation inside a turn)
//   FileChange    — value object (file touched by a tool)
//   Agent         — value object (Claude subagent definition)
//   ProviderName  — value object (agent CLI identifier: claude/codex/gemini)
//   Repository    — domain contract: "supplies Sessions from durable storage"
//
// Public surface (consumed by tui/tab_sessions, tui/detail_view):
//
//   - The 7 value/aggregate types above
//   - Repository interface (spec; implementations live in source adapters)
//   - DiscoverAllSessions, AvailableProviders (application services)
//   - ParseSessionHeader, ParseConversationPreview, ParseFullConversation,
//     ParseFileChanges (Claude-specific JSONL parsers — will move into a
//     dedicated source adapter once the data package is fully dissolved)
//
// FDD feature ownership:
//
//   Feature                        Owner
//   ─────────────────────────────  ─────
//   List discovered sessions       session.DiscoverAllSessions
//   Preview a session (5 turns)    Repository.Preview
//   Show full conversation         Repository.Full
//   Show files touched in session  Repository.FileChanges
//   Resume command for session     Repository.ResumeCommand
//
// Boundary (enforced by test/archtest):
//
//   - May import: telemetry, textutil, platform (shared kernel only)
//   - Must NOT import: cost, trace, skilladvisory, policy, hookconfig,
//     longitudinal, tui, pipeline
//   - Cost may import session (cost observes session); session never
//     imports cost (DDD invariant — aggregate ownership is one-way)
//
// Phase R1 (complete): types live here as the canonical home. The
// dissolving internal/data package aliases all session types from
// here, so legacy callers see the same identity. Subsequent phases
// migrate function bodies + per-provider repository implementations
// in until internal/data is empty and deleted.
package session
