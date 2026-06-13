package event

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Event represents a hook event received via FIFO. HookType is the
// typed name; Payload is the raw JSON for the hook-specific schema.
type Event struct {
	HookType HookType
	Payload  json.RawMessage
}

// parseLine parses a single FIFO line of the format "HOOKTYPE\tJSON".
// Returns an error on missing separator, empty hook type, or invalid
// JSON payload. Callers (the reader) skip malformed lines silently.
func parseLine(line string) (Event, error) {
	idx := strings.IndexByte(line, '\t')
	if idx < 0 {
		return Event{}, fmt.Errorf("missing tab separator in line: %q", line)
	}
	hookType := line[:idx]
	payload := line[idx+1:]
	if hookType == "" {
		return Event{}, fmt.Errorf("empty hook type in line: %q", line)
	}
	if !json.Valid([]byte(payload)) {
		return Event{}, fmt.Errorf("invalid JSON payload in line: %q", line)
	}
	return Event{
		HookType: HookType(hookType),
		Payload:  json.RawMessage(payload),
	}, nil
}
