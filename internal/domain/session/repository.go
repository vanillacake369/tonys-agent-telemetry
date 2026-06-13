package session

// Repository is the Session bounded context's outbound contract — the
// spec every session source (Claude / Codex / Gemini) must satisfy.
// This is a CONSUMER-SIDE interface: it lives in the session domain
// because the session domain is the consumer; implementations
// (currently in internal/data, migrating in) satisfy it structurally.
//
// DDD note: the legacy name was `data.Provider`. "Provider" was
// ambiguous — `telemetry.ProviderIngestor` is a different thing (live
// Span source). Repository is the canonical ubiquitous-language term
// for "the thing that supplies an aggregate from durable storage".
//
// FDD note: feature-owners for "list sessions" / "preview session" /
// "show full conversation" / "show file changes" all consume the same
// Repository — adding a new source type is a one-place change.
type Repository interface {
	// Name returns this source's canonical ProviderName.
	Name() ProviderName

	// DataDir returns the root on-disk directory this source reads.
	DataDir() string

	// Available reports whether DataDir() exists on this machine.
	Available() bool

	// Discover walks DataDir() and returns every Session metadata
	// record it can produce, sorted newest-first by the source.
	Discover() ([]Session, error)

	// Preview returns up to maxTurns of the conversation for the
	// session at filePath. Used by the Sessions list right pane.
	Preview(filePath string, maxTurns int) ([]Turn, error)

	// Full returns every turn (user, assistant, system) with tool
	// calls + thinking + token counts, used by the detail view.
	Full(filePath string) ([]DetailTurn, error)

	// FileChanges returns every file the session's tools touched.
	FileChanges(filePath string) ([]FileChange, error)

	// ResumeCommand returns the shell command that resumes the
	// agent CLI at this session (e.g. `claude --resume <id>`).
	ResumeCommand(s Session) string
}
