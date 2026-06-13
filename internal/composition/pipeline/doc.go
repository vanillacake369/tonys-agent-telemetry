// Package pipeline is the "thin controller helper" layer that lives
// between main.go and the rest of the codebase. It owns every business
// policy decision that main.go used to inline:
//
//   - buffer sizes        — Config.{Source,FanOut,EmitSignals}.BufSize
//   - batch timing        — Config.Batcher.{FlushInterval, MaxBatch}
//   - fan-out policy      — FanOut.Split (3 independent goroutines +
//                            OTLP drop counter)
//   - sink wiring         — SinkRouter.Wire (drain-or-attach by flag)
//   - provider order      — ProviderBootstrap.Default
//   - replay vs live      — NewSpanSource (single decision)
//   - emit-signals flow   — EmitSignalsWorkflow.Run
//
// Single responsibility per file:
//
//   config.go       — Config struct + DefaultConfig + DropPolicy enum
//   source.go       — NewSpanSource (the source-selection decision)
//   fanout.go       — FanOut.Split + dispatch + per-branch workers
//   batcher.go      — TUIBatcher.Run (callback-based; no tui import)
//   bootstrap.go    — ProviderBootstrap (registry construction)
//   sinkrouter.go   — SinkRouter.Wire (optional export/record sinks)
//   emitsignals.go  — EmitSignalsWorkflow.Run (headless workflow)
//
// Boundary: pipeline imports only shared-kernel packages (telemetry,
// event, provider/*, sink/*, snapshot, signal, skill). It MUST NOT
// import any domain package or internal/tui — enforced by
// test/archtest/dependency_test.go::TestAnalyticsPackages_HaveBoundedImports.
package pipeline
