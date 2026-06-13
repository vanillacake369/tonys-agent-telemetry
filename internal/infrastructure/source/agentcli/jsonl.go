package agentcli

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// rawMessage is the envelope for every JSONL line in a Claude session.
type rawMessage struct {
	Type      string          `json:"type"`
	Timestamp string          `json:"timestamp"`
	SessionID string          `json:"sessionId"`
	CWD       string          `json:"cwd"`
	GitBranch string          `json:"gitBranch"`
	Version   string          `json:"version"`
	UUID      string          `json:"uuid"`
	AgentID   string          `json:"agentId"`
	Operation string          `json:"operation"`
	Content   json.RawMessage `json:"content"`
	Message   *rawInnerMsg    `json:"message"`
}

// rawInnerMsg is the inner message object for user/assistant types.
type rawInnerMsg struct {
	Role    string          `json:"role"`
	Model   string          `json:"model"`
	Content json.RawMessage `json:"content"` // string or []rawContentBlock
	Usage   *rawUsage       `json:"usage"`
}

// rawUsage captures token usage from assistant messages.
type rawUsage struct {
	InputTokens              int `json:"input_tokens"`
	OutputTokens             int `json:"output_tokens"`
	CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
	CacheReadInputTokens     int `json:"cache_read_input_tokens"`
}

// rawContentBlock is one element of a content array.
type rawContentBlock struct {
	Type     string          `json:"type"`
	Text     string          `json:"text"`
	Thinking string          `json:"thinking"`
	Name     string          `json:"name"`
	Input    json.RawMessage `json:"input"`
}

// rawAgentInput is the input to the "Agent" tool_use.
type rawAgentInput struct {
	SubagentType    string `json:"subagent_type"`
	Description     string `json:"description"`
	RunInBackground bool   `json:"run_in_background"`
}

// (Turn / DetailTurn / ToolCall types moved to internal/session.
// data.Turn etc. are aliases declared in model.go.)

const maxFirstPromptLen = 100
const thinkingPlaceholder = "[thinking...]"

// parseTimestamp parses an RFC3339 timestamp string. Returns zero time on error.
func parseTimestamp(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		t, _ = time.Parse(time.RFC3339, s)
	}
	return t
}

// truncate truncates a UTF-8 string to at most n runes.
func truncate(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	runes := []rune(s)
	return string(runes[:n])
}

// systemTagRe matches XML-like system tags that appear in user messages.
var systemTagRe = regexp.MustCompile(`<(?:system-reminder|local-command-caveat|task-notification|command-\w+)[^>]*>[\s\S]*?</(?:system-reminder|local-command-caveat|task-notification|command-\w+)>`)

// stripSystemTags removes system-injected XML tags from user message text.
func stripSystemTags(s string) string {
	return strings.TrimSpace(systemTagRe.ReplaceAllString(s, ""))
}

// extractTextFromContent extracts plain text from a content value that is
// either a plain JSON string or a []rawContentBlock array.
// thinking blocks are replaced with thinkingPlaceholder.
func extractTextFromContent(raw json.RawMessage, skipThinking bool) string {
	if len(raw) == 0 {
		return ""
	}
	// Try string first
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	// Try array of blocks
	var blocks []rawContentBlock
	if err := json.Unmarshal(raw, &blocks); err != nil {
		return ""
	}
	var parts []string
	for _, b := range blocks {
		switch b.Type {
		case "text":
			if b.Text != "" {
				parts = append(parts, b.Text)
			}
		case "thinking":
			if !skipThinking && b.Thinking != "" {
				parts = append(parts, b.Thinking)
			} else if skipThinking {
				parts = append(parts, thinkingPlaceholder)
			}
		}
	}
	return strings.Join(parts, "\n")
}

// ParseSessionHeader reads the entire JSONL file to extract session metadata
// and compute session statistics (turn count, duration).
// Corrupted lines are skipped. Missing fields are zero values.
// Returns an error only if the file cannot be opened or contains no usable data.
func ParseSessionHeader(filepath string) (*Session, error) {
	f, err := os.Open(filepath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	session := &Session{FilePath: filepath}
	foundAny := false
	var lastTimestamp time.Time
	var searchParts []string
	var searchTextLen int
	const maxSearchTextLen = 20000 // 20KB cap — covers ~500 turns at 40 chars each
	const maxPerTurn = 80          // chars per turn for search indexing
	scanner := bufio.NewScanner(f)
	// Increase buffer size for long lines.
	buf := make([]byte, 1<<20)
	scanner.Buffer(buf, 1<<20)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var msg rawMessage
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			// Corrupted line — skip.
			continue
		}
		// Populate common session fields from any message type.
		if msg.SessionID != "" && session.ID == "" {
			session.ID = msg.SessionID
		}
		if msg.CWD != "" && session.CWD == "" {
			session.CWD = msg.CWD
		}
		if msg.GitBranch != "" && session.GitBranch == "" {
			session.GitBranch = msg.GitBranch
		}
		if msg.Version != "" && session.Version == "" {
			session.Version = msg.Version
		}
		if ts := parseTimestamp(msg.Timestamp); !ts.IsZero() {
			if session.Timestamp.IsZero() {
				session.Timestamp = ts
			}
			lastTimestamp = ts
		}

		// Extract model from assistant messages.
		if msg.Type == "assistant" && msg.Message != nil {
			if msg.Message.Model != "" && session.Model == "" {
				session.Model = msg.Message.Model
			}
		}

		// Count user turns, extract prompts, and build search text.
		if msg.Type == "user" && msg.Message != nil {
			session.TurnCount++
			text := extractTextFromContent(msg.Message.Content, false)
			text = strings.ReplaceAll(text, "\n", " ")
			text = strings.ReplaceAll(text, "\r", "")

			if text != "" {
				// Strip system tags that waste search space.
				text = stripSystemTags(text)

				if session.FirstPrompt == "" {
					session.FirstPrompt = truncate(text, maxFirstPromptLen)
				}
				// Collect user messages for full-text search.
				if searchTextLen < maxSearchTextLen {
					chunk := truncate(text, maxPerTurn)
					searchParts = append(searchParts, chunk)
					searchTextLen += len(chunk)
				}
			}
		}

		foundAny = true
	}

	if err := scanner.Err(); err != nil {
		// Partial read (e.g. truncated last line during concurrent write) — return what we have.
		if !foundAny {
			return nil, err
		}
	}

	if !foundAny {
		return nil, fmt.Errorf("no usable data in %s", filepath)
	}

	// Build search text from all collected user messages.
	session.SearchText = strings.Join(searchParts, " ")

	// Compute duration from first to last observed timestamp.
	if !session.Timestamp.IsZero() && lastTimestamp.After(session.Timestamp) {
		session.Duration = lastTimestamp.Sub(session.Timestamp)
	}

	return session, nil
}

// ParseConversationPreview extracts the first maxTurns user/assistant turns.
// thinking content blocks are replaced with "[thinking...]".
// Long messages are truncated to 300 characters.
func ParseConversationPreview(filepath string, maxTurns int) ([]Turn, error) {
	f, err := os.Open(filepath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	const maxContentLen = 300
	var turns []Turn
	scanner := bufio.NewScanner(f)
	buf := make([]byte, 1<<20)
	scanner.Buffer(buf, 1<<20)

	for scanner.Scan() && len(turns) < maxTurns {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var msg rawMessage
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			continue
		}
		if msg.Type != "user" && msg.Type != "assistant" {
			continue
		}
		if msg.Message == nil {
			continue
		}
		text := extractTextFromContent(msg.Message.Content, true)
		if text == "" {
			continue
		}
		turns = append(turns, Turn{
			Role:    msg.Type,
			Content: truncate(text, maxContentLen),
		})
	}
	// Ignore scanner.Err() for truncated-line tolerance.

	return turns, nil
}

// ParseFullConversation reads a Claude session JSONL and returns all turns
// with full content, thinking blocks, and tool calls.
func ParseFullConversation(filepath string) ([]DetailTurn, error) {
	f, err := os.Open(filepath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	const maxToolInputLen = 200
	var turns []DetailTurn
	scanner := bufio.NewScanner(f)
	buf := make([]byte, 1<<20)
	scanner.Buffer(buf, 1<<20)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var msg rawMessage
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			continue
		}
		if msg.Type != "user" && msg.Type != "assistant" {
			continue
		}
		if msg.Message == nil {
			continue
		}

		dt := DetailTurn{
			Role:      msg.Type,
			Timestamp: msg.Timestamp,
		}

		if msg.Type == "assistant" && msg.Message.Model != "" {
			dt.Model = msg.Message.Model
		}
		if msg.Type == "assistant" && msg.Message.Usage != nil {
			dt.TokensIn = msg.Message.Usage.InputTokens
			dt.TokensOut = msg.Message.Usage.OutputTokens
		}

		// Parse content blocks.
		var blocks []rawContentBlock
		if err := json.Unmarshal(msg.Message.Content, &blocks); err == nil {
			var textParts []string
			for _, b := range blocks {
				switch b.Type {
				case "text":
					if b.Text != "" {
						textParts = append(textParts, b.Text)
					}
				case "thinking":
					if b.Thinking != "" {
						dt.Thinking = b.Thinking
					}
				case "tool_use":
					tc := ToolCall{Name: b.Name}
					if len(b.Input) > 0 {
						inputStr := string(b.Input)
						if len(inputStr) > maxToolInputLen {
							inputStr = inputStr[:maxToolInputLen] + "…"
						}
						tc.Input = inputStr
					}
					dt.ToolCalls = append(dt.ToolCalls, tc)
				}
			}
			dt.Content = strings.Join(textParts, "\n")
		} else {
			// Content is a plain string.
			dt.Content = extractTextFromContent(msg.Message.Content, false)
		}

		if dt.Content == "" && dt.Thinking == "" && len(dt.ToolCalls) == 0 {
			continue
		}

		turns = append(turns, dt)
	}

	return turns, nil
}

// (FileChange moved to internal/session. data.FileChange is an alias
// declared in model.go.)

// actionRank maps action names to precedence for deduplication.
// Higher rank wins when the same file appears multiple times.
var actionRank = map[string]int{
	"write": 3,
	"edit":  2,
	"read":  1,
}

// ParseFileChanges extracts unique file paths from tool_use events in the JSONL.
// For each tool_use with name "Edit", "Write", or "Read", input.file_path is extracted.
// When the same path appears multiple times, write > edit > read takes precedence.
// Results are returned in first-occurrence order.
func ParseFileChanges(filepath string) ([]FileChange, error) {
	f, err := os.Open(filepath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	// Track order of first occurrence and best action per path.
	type entry struct {
		action string
		order  int
	}
	seen := map[string]entry{}
	var order int

	scanner := bufio.NewScanner(f)
	buf := make([]byte, 1<<20)
	scanner.Buffer(buf, 1<<20)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var msg rawMessage
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			continue
		}
		if msg.Type != "assistant" || msg.Message == nil {
			continue
		}
		var blocks []rawContentBlock
		if err := json.Unmarshal(msg.Message.Content, &blocks); err != nil {
			continue
		}
		for _, block := range blocks {
			if block.Type != "tool_use" {
				continue
			}
			var action string
			switch block.Name {
			case "Write":
				action = "write"
			case "Edit", "MultiEdit":
				action = "edit"
			case "Read":
				action = "read"
			default:
				continue
			}
			// Extract file_path from the tool input.
			var input struct {
				FilePath string `json:"file_path"`
			}
			if err := json.Unmarshal(block.Input, &input); err != nil || input.FilePath == "" {
				continue
			}
			if prev, exists := seen[input.FilePath]; exists {
				// Keep higher-rank action.
				if actionRank[action] > actionRank[prev.action] {
					seen[input.FilePath] = entry{action: action, order: prev.order}
				}
			} else {
				seen[input.FilePath] = entry{action: action, order: order}
				order++
			}
		}
	}
	// Ignore scanner.Err() for truncated-line tolerance.

	// Build result slice in first-occurrence order.
	result := make([]FileChange, len(seen))
	for path, e := range seen {
		result[e.order] = FileChange{Path: path, Action: e.action}
	}
	return result, nil
}

// agentTaskStatus maps a task ID to its completion status from queue-operation events.
type agentTaskStatus struct {
	AgentID string
	Status  string
}

var taskIDRe = regexp.MustCompile(`<task-id>(.*?)</task-id>`)
var statusRe = regexp.MustCompile(`<status>(.*?)</status>`)

// parseQueueStatus extracts task-id and status from the XML-like content
// of a queue-operation enqueue event.
func parseQueueStatus(content json.RawMessage) (taskID, status string) {
	if len(content) == 0 {
		return "", ""
	}
	var s string
	if err := json.Unmarshal(content, &s); err != nil {
		s = string(content)
	}
	if m := taskIDRe.FindStringSubmatch(s); len(m) == 2 {
		taskID = m[1]
	}
	if m := statusRe.FindStringSubmatch(s); len(m) == 2 {
		status = m[1]
	}
	return taskID, status
}

