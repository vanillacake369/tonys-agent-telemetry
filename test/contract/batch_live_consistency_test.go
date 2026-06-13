package contract

import (
	"bufio"
	"os"
	"path/filepath"
	"testing"

	"github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/source/agentcli"
	"github.com/vanillacake369/tonys-agent-telemetry/internal/infrastructure/provider/claudecode"
)

// TestContract_BatchAndLive_AgreeOnSessionID is the load-bearing test for
// PHASE3_SPEC's "two parallel ingest systems" issue (Phase 5.2 / F-5 in the
// DDD audit). The batch path (internal/agentcli.ParseSessionHeader) and the
// live path (internal/provider/claudecode.ConvertHookPayload) both read the
// same JSONL fixture and both extract a session identifier. They MUST agree
// on what that identifier is — otherwise the Cost tab and the DAG tab show
// different sessions for the same file, which is the divergence risk Phase
// 5 must eliminate.
//
// Specifically: `session.ID` (batch) must equal `span.TraceID` for every
// span the live path emits from the same lines.
//
// Resolution timeline:
//
//	Phase 5.2/5.3 → both code paths are replaced by internal/session ingest;
//	                contract test moves there.
func TestContract_BatchAndLive_AgreeOnSessionID(t *testing.T) {
	fixturePath := filepath.Join(repoRoot(t), "test", "testdata", "mock-session.jsonl")

	// Batch path.
	sess, err := agentcli.ParseSessionHeader(fixturePath)
	if err != nil {
		t.Fatalf("agentcli.ParseSessionHeader: %v", err)
	}
	if sess.ID == "" {
		t.Fatalf("agentcli.ParseSessionHeader returned session with empty ID; " +
			"fixture must contain at least one record with sessionId")
	}

	// Live path: every span emitted from the same fixture must carry the
	// same identifier as TraceID.
	f, err := os.Open(fixturePath)
	if err != nil {
		t.Fatalf("open fixture: %v", err)
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 1<<20), 1<<20)

	spansSeen := 0
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		span, err := claudecode.ConvertHookPayload("", line)
		if err != nil {
			continue
		}
		if span.TraceID == "" {
			continue // not a session-carrying record
		}
		spansSeen++
		if span.TraceID != sess.ID {
			t.Errorf("session-id mismatch: batch=%q live=%q", sess.ID, span.TraceID)
		}
	}
	if spansSeen == 0 {
		t.Fatal("live path saw zero session-carrying spans; contract cannot establish baseline")
	}
	t.Logf("contract pass: batch and live agree on sessionID=%q across %d spans",
		sess.ID, spansSeen)
}

// TestContract_BatchAndLive_BothRecognizeAtLeastOneTurn verifies that both
// the batch (ParseFullConversation) and live (ConvertHookPayload) code paths
// recognize *some* content in the fixture. A regression where one path goes
// silent while the other still works is exactly the divergence Phase 5
// targets.
//
// This is not a strict equality contract (the two paths model different
// things — turns vs spans), only a presence-symmetry contract: if one path
// produces non-zero output on this fixture, so must the other.
func TestContract_BatchAndLive_BothRecognizeAtLeastOneTurn(t *testing.T) {
	fixturePath := filepath.Join(repoRoot(t), "test", "testdata", "mock-session.jsonl")

	// Batch: ParseFullConversation returns DetailTurn slice.
	turns, err := agentcli.ParseFullConversation(fixturePath)
	if err != nil {
		t.Fatalf("agentcli.ParseFullConversation: %v", err)
	}

	// Live: count recognized spans.
	f, err := os.Open(fixturePath)
	if err != nil {
		t.Fatalf("open fixture: %v", err)
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 1<<20), 1<<20)
	spans := 0
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		span, err := claudecode.ConvertHookPayload("", line)
		if err == nil && span.TraceID != "" && span.SpanID != "" {
			spans++
		}
	}

	t.Logf("batch produced %d turns, live produced %d spans", len(turns), spans)
	if len(turns) > 0 && spans == 0 {
		t.Error("batch path recognized content but live path saw zero spans")
	}
	if len(turns) == 0 && spans > 0 {
		t.Error("live path recognized content but batch path saw zero turns")
	}
	if len(turns) == 0 && spans == 0 {
		t.Skip("fixture too thin to verify symmetry; consider expanding mock-session.jsonl")
	}
}
