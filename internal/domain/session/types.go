package session

import "time"

// ProviderName identifies which AI agent CLI produced a session. The
// Session domain owns this enumeration; the Cost domain consumes it.
//
// Ubiquitous language: "Provider" in this domain means the agent CLI
// (Claude Code, Codex, Gemini) — NOT a telemetry.ProviderIngestor
// (live Span source). They share a name because the same external
// system plays both roles; they DO NOT share an interface.
type ProviderName string

const (
	ProviderClaude ProviderName = "claude"
	ProviderCodex  ProviderName = "codex"
	ProviderGemini ProviderName = "gemini"
)

// Session is the aggregate root of the Session bounded context. It
// represents metadata extracted from one agent-session file on disk
// (a .jsonl produced by Claude / Codex / Gemini). Identity is
// (Provider, ID); ProjectDir is derived from the file path.
type Session struct {
	ID          string
	Provider    ProviderName
	ProjectDir  string
	CWD         string
	GitBranch   string
	FirstPrompt string // first user message (truncated to 100 chars)
	SearchText  string // all user messages concatenated (for full-text search)
	Timestamp   time.Time
	Model       string // e.g. "claude-opus-4-6", "gpt-5"
	Version     string
	FilePath    string        // absolute path to session file
	TurnCount   int           // number of user messages
	Duration    time.Duration // last timestamp - first timestamp
}

// Turn is a single user/assistant turn used in the preview list.
type Turn struct {
	Role    string // "user" or "assistant"
	Content string // truncated text
}

// DetailTurn is a full-fidelity turn used in the detail view.
type DetailTurn struct {
	Role      string     // "user", "assistant", "system"
	Content   string     // full text content
	Thinking  string     // thinking block content (assistant only)
	ToolCalls []ToolCall // tool invocations (assistant only)
	Model     string     // model used (assistant only)
	TokensIn  int        // input tokens (assistant only)
	TokensOut int        // output tokens (assistant only)
	Timestamp string     // original timestamp
}

// ToolCall is a single tool invocation within an assistant turn.
type ToolCall struct {
	Name  string // e.g. "Bash", "Read", "Edit"
	Input string // truncated input/arguments
}

// FileChange records that a tool touched a file during a session.
type FileChange struct {
	Path   string
	Action string // "write", "edit", or "read"
}

// Agent describes a Claude Code subagent definition (name + type +
// description). Lives in the Session context because Claude embeds
// agent metadata inside session storage.
type Agent struct {
	Name        string
	Type        string // from .meta.json agentType
	Description string // from .meta.json or agent .md file
	Model       string // from claude agents output or agent definition
}
