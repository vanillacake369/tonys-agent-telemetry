package tui

// dag_io.go owns the IO side-effects triggered from the DAG tab:
// clipboard yank and EDITOR open. These functions are split out of
// tab_dag.go so the rendering and state-machine code does not import
// os/exec, and so the clipboard helper (a stubbable `var`) can be
// inspected without scrolling through 1300 LOC of layout math.

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/telemetry"
)

// yankCmd copies the JSON-marshaled span to the system clipboard and
// dispatches a flash message reporting success or failure.
func (d *DAGTab) yankCmd(s telemetry.Span) tea.Cmd {
	return func() tea.Msg {
		b, err := json.MarshalIndent(s, "", "  ")
		if err != nil {
			return flashMsg{text: "yank failed: " + err.Error()}
		}
		if err := clipboardCopy(string(b)); err != nil {
			return flashMsg{text: "yank failed: " + err.Error()}
		}
		return flashMsg{text: fmt.Sprintf("yanked span %s to clipboard", shortID(s.SpanID))}
	}
}

// editCmd opens a temp file containing the span's JSON in $EDITOR. The
// file is for inspection/sharing only — edits are not persisted back
// into the in-memory store.
func (d *DAGTab) editCmd(s telemetry.Span) tea.Cmd {
	return tea.ExecProcess(buildEditCommand(s), func(err error) tea.Msg {
		if err != nil {
			return flashMsg{text: "edit failed: " + err.Error()}
		}
		return flashMsg{text: "span exported to /tmp"}
	})
}

func buildEditCommand(s telemetry.Span) *exec.Cmd {
	editor := os.Getenv("EDITOR")
	if editor == "" {
		editor = "vi"
	}
	f, err := os.CreateTemp("", "tat-span-*.json")
	if err != nil {
		return exec.Command(editor, "/dev/null") //nolint:gosec // editor=$EDITOR is the user's own choice on their local machine
	}
	b, _ := json.MarshalIndent(s, "", "  ")
	_, _ = f.Write(b)
	path := f.Name()
	_ = f.Close()
	return exec.Command(editor, path) //nolint:gosec // editor=$EDITOR is the user's own choice on their local machine
}

// clipboardCopy is a thin wrapper around the platform clipboard.
// Defined as a var so tests can stub it.
var clipboardCopy = func(text string) error {
	candidates := [][]string{
		{"pbcopy"},
		{"wl-copy"},
		{"xclip", "-selection", "clipboard"},
	}
	for _, args := range candidates {
		if _, err := exec.LookPath(args[0]); err == nil {
			cmd := exec.Command(args[0], args[1:]...) //nolint:gosec // args comes from the hardcoded candidates list above; no user input
			cmd.Stdin = strings.NewReader(text)
			return cmd.Run()
		}
	}
	return fmt.Errorf("no clipboard tool found (install pbcopy/xclip/wl-copy)")
}

// flashMsg dispatches a brief status notification to the bottom bar.
type flashMsg struct{ text string }
