package agentcli

import (
	"fmt"
	"os"

	"github.com/vanillacake369/tonys-agent-telemetry/internal/domain/cost"
	"github.com/vanillacake369/tonys-agent-telemetry/internal/domain/session"
)

// ClaudeProvider implements Provider for Claude Code (~/.claude).
type ClaudeProvider struct{}

func init() {
	RegisterProvider(&ClaudeProvider{})
}

func (p *ClaudeProvider) Name() ProviderName { return ProviderClaude }

func (p *ClaudeProvider) DataDir() string { return ClaudeDir() }

func (p *ClaudeProvider) Available() bool {
	_, err := os.Stat(p.DataDir())
	return err == nil
}

func (p *ClaudeProvider) DiscoverSessions() ([]Session, error) {
	sessions, err := DiscoverSessions()
	if err != nil {
		return nil, err
	}
	for i := range sessions {
		sessions[i].Provider = ProviderClaude
	}
	return sessions, nil
}

func (p *ClaudeProvider) DiscoverCosts() ([]SessionCost, error) {
	costs, err := DiscoverAllCosts()
	if err != nil {
		return nil, err
	}
	for i := range costs {
		costs[i].Provider = ProviderClaude
	}
	return costs, nil
}

func (p *ClaudeProvider) ParseConversationPreview(filePath string, maxTurns int) ([]Turn, error) {
	return ParseConversationPreview(filePath, maxTurns)
}

func (p *ClaudeProvider) ParseFullConversation(filePath string) ([]DetailTurn, error) {
	return ParseFullConversation(filePath)
}

func (p *ClaudeProvider) ParseFileChanges(filePath string) ([]FileChange, error) {
	return ParseFileChanges(filePath)
}

func (p *ClaudeProvider) ResumeCommand(session Session) string {
	if session.CWD != "" {
		return fmt.Sprintf("cd %q && claude --resume %s", session.CWD, session.ID)
	}
	return fmt.Sprintf("claude --resume %s", session.ID)
}

var _ Provider = (*ClaudeProvider)(nil)

// ── DDD ubiquitous-language spec compliance ────────────────────────
//
// ClaudeProvider also satisfies session.Repository and cost.Repository
// — the canonical contracts owned by the respective domain packages.
// The methods below are renamed counterparts (Discover / Preview /
// Full / FileChanges) that call the same bodies as the legacy
// DiscoverSessions / ParseConversationPreview / ... names. When
// internal/data dissolves, the legacy names go away and only these
// remain on the type.

// Discover satisfies session.Repository.Discover.
func (p *ClaudeProvider) Discover() ([]session.Session, error) {
	return p.DiscoverSessions()
}

// Preview satisfies session.Repository.Preview.
func (p *ClaudeProvider) Preview(filePath string, maxTurns int) ([]session.Turn, error) {
	return p.ParseConversationPreview(filePath, maxTurns)
}

// Full satisfies session.Repository.Full.
func (p *ClaudeProvider) Full(filePath string) ([]session.DetailTurn, error) {
	return p.ParseFullConversation(filePath)
}

// FileChanges satisfies session.Repository.FileChanges.
func (p *ClaudeProvider) FileChanges(filePath string) ([]session.FileChange, error) {
	return p.ParseFileChanges(filePath)
}

// (Name / DataDir / Available / ResumeCommand already match the
// session.Repository spec — they're shared between the legacy
// data.Provider and the new session.Repository contracts.)

// ── Compile-time spec satisfaction proofs ──
var (
	_ session.Repository = (*ClaudeProvider)(nil)

	// ClaudeProvider's DiscoverCosts also matches cost.Repository's
	// Discover() shape via this thin adapter type below.
	_ cost.Repository = (*ClaudeCostAdapter)(nil)
)

// ClaudeCostAdapter wraps ClaudeProvider to expose its cost discovery
// under the cost.Repository spec ("Discover() ([]SessionCost, error)").
// A separate type is required because Go doesn't allow two methods of
// the same name on one struct with different return types — Session
// and Cost both have a "Discover" verb in the ubiquitous language.
type ClaudeCostAdapter struct{ Inner *ClaudeProvider }

// Discover satisfies cost.Repository.Discover.
func (a *ClaudeCostAdapter) Discover() ([]cost.SessionCost, error) {
	return a.Inner.DiscoverCosts()
}
