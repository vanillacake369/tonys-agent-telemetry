.PHONY: build test test-race vet lint lint-strict fmt fmt-check hooks-install clean install ci release-dry demo help bench-baseline bench-check archtest

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

# Force pure-Go builds — no transitive cgo, simpler cross-compilation,
# smaller static binaries. Matches .goreleaser.yml + ci.yml.
export CGO_ENABLED := 0

# Default target
help:
	@echo "tonys-agent-telemetry — make targets"
	@echo ""
	@echo "  build         Build the tonys-agent-telemetry binary with version stamp"
	@echo "  test          Run tests (no race detector)"
	@echo "  test-race     Run tests with -race -count=1"
	@echo "  fmt           gofmt -w on all .go files"
	@echo "  fmt-check     gofmt -l — fails if any file is unformatted"
	@echo "  vet           go vet ./..."
	@echo "  lint          go vet (always available)"
	@echo "  lint-strict   golangci-lint run (requires the binary on PATH)"
	@echo "  hooks-install Wire .githooks/ as the repo hooks directory"
	@echo "  lint-new      golangci-lint run --new-from-rev=origin/main (PR gate)"
	@echo "  ci            fmt-check + vet + race tests (matches CI workflow)"
	@echo "  install       go install the binary to GOPATH/bin"
	@echo "  clean         Remove bin/, dist/, result"
	@echo "  release-dry   GoReleaser snapshot build"
	@echo "  demo          Regenerate docs/demo/tour.gif from tour.tape (needs vhs)"
	@echo ""
	@echo "VERSION=$(VERSION)"

build:
	go build -ldflags "$(LDFLAGS)" -o bin/tonys-agent-telemetry .

test:
	go test -count=1 ./...

test-race:
	go test -race -count=1 ./...

# archtest runs only the architectural fitness suite (PHASE3 Phase 0). Cheap;
# safe to chain into ci. Catches forbidden cross-domain imports BEFORE they
# propagate.
archtest:
	go test -count=1 ./test/archtest/...

# bench-baseline runs every benchmark referenced in test/bench/baseline.txt
# with a stable iteration budget. Use after a phase is APPROVED to refresh
# baselines (commit alongside the phase commit).
bench-baseline:
	@echo "→ Running PHASE3 baseline benchmarks (3-5 min)..."
	go test -bench='BenchmarkRenderGraph_5000Spans$$' -benchtime=3s -run=^$$ ./internal/tui/...
	go test -bench='BenchmarkBuildForests' -benchtime=3s -run=^$$ ./internal/telemetry/...
	go test -bench='BenchmarkSplitChannel_72kSpans$$' -benchtime=10x -run=^$$ .
	go test -bench='BenchmarkFIFO_1000Events$$' -benchtime=10x -run=^$$ ./internal/event/... -timeout=120s

# bench-check is the Phase N+1 gate: run the benchmarks and EXIT NON-ZERO if
# any number exceeds its 110% budget in test/bench/baseline.txt. Phase 0 is
# install-only; gating is wired into ci in Phase 8.
bench-check:
	@echo "TODO Phase 8: parse test/bench/baseline.txt, run benchmarks, compare vs budget."
	@echo "       For now this target only documents the contract."
	@cat test/bench/baseline.txt | head -30

fmt:
	gofmt -w .

fmt-check:
	@out=$$(gofmt -l . 2>&1); \
	if [ -n "$$out" ]; then \
		echo "The following files are not gofmt-clean:"; \
		echo "$$out"; \
		echo "Run: make fmt"; \
		exit 1; \
	fi

vet:
	go vet ./...

lint: vet

lint-strict:
	@if command -v golangci-lint > /dev/null 2>&1; then \
		golangci-lint run; \
	else \
		echo "golangci-lint not installed — skipping strict lint."; \
		echo "Install: https://golangci-lint.run/usage/install/"; \
	fi

# lint-new only flags NEW issues introduced since LINT_BASE (default HEAD~,
# i.e. the parent commit). CI overrides this to origin/main so PRs are
# checked against the merge base. Locally, HEAD~ keeps runs fast and
# meaningful — only the most recent commit's diff is audited.
LINT_BASE ?= HEAD~
lint-new:
	@if command -v golangci-lint > /dev/null 2>&1; then \
		echo "→ golangci-lint run --new-from-rev=$(LINT_BASE)"; \
		golangci-lint run --new-from-rev=$(LINT_BASE); \
	else \
		echo "golangci-lint not installed — skipping diff lint."; \
	fi

hooks-install:
	@git config core.hooksPath .githooks
	@echo "Git hooks installed (core.hooksPath = .githooks)"
	@echo "pre-commit: gofmt + vet + short tests"
	@echo "commit-msg: Conventional Commits enforcement"

ci: fmt-check vet test-race archtest
	@echo "ci: fmt + vet + race + archtest OK. Run 'make lint-new' before each PR."

install:
	go install -ldflags "$(LDFLAGS)" .

clean:
	rm -rf bin/ dist/ result

release-dry:
	@# Skip sbom (needs syft) and sign (needs cosign + OIDC) for local
	@# dry-runs. CI installs both via the workflow.
	goreleaser release --snapshot --clean --skip=sbom,sign,publish

# Regenerate the README demo GIF from scripts/demo/tour.tape. Requires:
#   brew install vhs ttyd ffmpeg
# Output: docs/demo/tour.gif. Single source of truth — tour.tape encodes
# the entire ~55s walkthrough with realistic per-tab interactions.
demo: build
	@if ! command -v vhs > /dev/null 2>&1; then \
		echo "vhs not installed — brew install vhs ttyd ffmpeg"; \
		echo "Workflow: docs/DEMO_RECORDING_GUIDE.md"; \
		exit 1; \
	fi
	vhs scripts/demo/tour.tape
	@echo "Wrote: docs/demo/tour.gif"
