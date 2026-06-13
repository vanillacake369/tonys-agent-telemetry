package event

// HookType is the typed identifier of a Claude Code hook event. It
// replaces the stringly-typed `string` fields and literal `"PreToolUse"`
// usages that proliferated across the codebase before PHASE3 Phase 3.
//
// New hook names must be added here as constants — that is the entire
// SSoT. Any literal `"NewHookName"` outside this file is flagged by
// test/archtest/ssot_test.go.
type HookType string

const (
	HookUserPromptSubmit HookType = "UserPromptSubmit"
	HookPreToolUse       HookType = "PreToolUse"
	HookPostToolUse      HookType = "PostToolUse"
	HookStop             HookType = "Stop"
	HookSessionStart     HookType = "SessionStart"
	HookSubagentStop     HookType = "SubagentStop"
)
