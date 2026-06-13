package tui

import (
	"sync"
	"time"

	"github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/signal"
	"github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/telemetry"
)

// ForestCache memoises BuildForests + Extract results keyed on
// (len(spans), opts fingerprint). Multiple concurrent callers share one
// result per generation.
//
// Lifecycle: each call to Get either reuses a cached result if inputs are
// unchanged, or recomputes and stores. Cache is invalidated whenever the
// span buffer grows (the simplest correct heuristic — we never lose data).
//
// SRP: this file owns caching only. Rendering and pipeline orchestration live
// in their respective files.
type ForestCache struct {
	mu            sync.Mutex
	lastSpanCount int
	lastOptsFP    optsFingerprint
	cachedSignals []signal.Signal
	// computeCount is incremented on every recompute; used in tests only.
	computeCount int
}

// NewForestCache returns a zero-value cache ready for use.
func NewForestCache() *ForestCache {
	return &ForestCache{}
}

// Get returns BuildForests+Extract output for the given spans/opts,
// computing them only if the inputs differ from the last call.
func (c *ForestCache) Get(spans []telemetry.Span, opts signal.ExtractOpts) []signal.Signal {
	fp := optsFingerprintOf(opts)
	count := len(spans)

	c.mu.Lock()
	defer c.mu.Unlock()

	if count == c.lastSpanCount && fp == c.lastOptsFP && c.cachedSignals != nil {
		return c.cachedSignals
	}

	forest := telemetry.BuildForests(spans)
	sigs := signal.Extract(forest, opts)

	c.lastSpanCount = count
	c.lastOptsFP = fp
	c.cachedSignals = sigs
	c.computeCount++

	return sigs
}

// optsFingerprint is a comparable value summary of ExtractOpts. The four
// scalar fields participate in struct equality directly; the variable-
// length InstalledSkills slice is reduced to (len + FNV-1a hash) so the
// whole struct remains comparable AND the comparison stays allocation-free
// (the previous Sprintf/Join keyed approach allocated 7 times per call,
// hitting the 60 FPS render loop hard).
type optsFingerprint struct {
	stall      time.Duration
	dup        float64
	minSess    int
	skew       time.Duration
	skillsLen  int
	skillsHash uint64
}

func optsFingerprintOf(opts signal.ExtractOpts) optsFingerprint {
	return optsFingerprint{
		stall:      opts.StallThreshold,
		dup:        opts.DupOverlapThreshold,
		minSess:    opts.MinSessionsForUnusedSkill,
		skew:       opts.ClockSkewTolerance,
		skillsLen:  len(opts.InstalledSkills),
		skillsHash: hashSkillNames(opts.InstalledSkills),
	}
}

// hashSkillNames returns a FNV-1a hash over the concatenated skill names
// (separator-delimited) without allocating an intermediate string.
func hashSkillNames(skills []string) uint64 {
	const (
		fnvOffset uint64 = 14695981039346656037
		fnvPrime  uint64 = 1099511628211
	)
	h := fnvOffset
	for _, s := range skills {
		for i := 0; i < len(s); i++ {
			h ^= uint64(s[i])
			h *= fnvPrime
		}
		// 0x1F (US — unit separator) cannot appear in real skill names; using
		// it disambiguates ["a","bc"] from ["ab","c"].
		h ^= 0x1F
		h *= fnvPrime
	}
	return h
}
