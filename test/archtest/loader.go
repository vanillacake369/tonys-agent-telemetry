// Package archtest holds architectural fitness tests that lock in import
// boundaries between packages. Phase 0 of PHASE3_SPEC: build the safety net
// before any code moves, so the strangler refactor cannot accidentally
// re-introduce layer-mixed dependencies.
//
// Tests in this package read the module's source tree directly via go/parser
// (imports-only mode) and assert on the resulting import graph. No external
// dependencies; runs as a normal `go test ./test/archtest/...`.
package archtest

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const ModulePath = "github.com/vanillacake369/tonys-agent-telemetry"

// repoRoot returns the absolute path of the module root by walking up from
// CWD until it finds a go.mod. Tests run with CWD = the test's package dir,
// so we must climb out of test/archtest to reach the project root.
func repoRoot(tb testing.TB) string {
	tb.Helper()
	dir, err := os.Getwd()
	if err != nil {
		tb.Fatalf("getwd: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			tb.Fatalf("no go.mod found above %s", dir)
		}
		dir = parent
	}
}

// PackageImports parses every non-test .go file in pkgRelPath (relative to
// the repo root, e.g. "internal/data") and returns the set of in-module
// imports it pulls in. Returned strings are relative module paths (e.g.
// "internal/telemetry", "internal/tui"), NOT full module paths.
func PackageImports(tb testing.TB, pkgRelPath string) map[string]bool {
	tb.Helper()
	root := repoRoot(tb)
	abs := filepath.Join(root, pkgRelPath)

	imports := map[string]bool{}
	fset := token.NewFileSet()

	entries, err := os.ReadDir(abs)
	if err != nil {
		tb.Fatalf("read dir %s: %v", abs, err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() {
			continue
		}
		if !strings.HasSuffix(name, ".go") {
			continue
		}
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(abs, name), nil, parser.ImportsOnly)
		if err != nil {
			tb.Fatalf("parse %s: %v", name, err)
		}
		for _, imp := range f.Imports {
			p := strings.Trim(imp.Path.Value, `"`)
			if !strings.HasPrefix(p, ModulePath) {
				continue
			}
			rel := strings.TrimPrefix(p, ModulePath)
			rel = strings.TrimPrefix(rel, "/")
			if rel == "" {
				continue // module-root import (main package) — ignore
			}
			imports[rel] = true
		}
	}
	return imports
}

// PackageExists reports whether pkgRelPath resolves to a directory containing
// at least one .go file. Used to skip rules that target future packages.
func PackageExists(tb testing.TB, pkgRelPath string) bool {
	tb.Helper()
	root := repoRoot(tb)
	abs := filepath.Join(root, pkgRelPath)
	entries, err := os.ReadDir(abs)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".go") {
			return true
		}
	}
	return false
}

// AllInternalPackages lists every directory under internal/ that contains
// at least one .go file. Used by rules that want to apply a constraint to
// every domain package without enumerating them by name.
func AllInternalPackages(tb testing.TB) []string {
	tb.Helper()
	root := repoRoot(tb)
	base := filepath.Join(root, "internal")

	var out []string
	err := filepath.WalkDir(base, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") {
			return nil
		}
		if strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}
		// Skip testdata dirs.
		rel, _ := filepath.Rel(root, filepath.Dir(path))
		if strings.Contains(rel, "/testdata") || strings.HasSuffix(rel, "/testdata") {
			return nil
		}
		// Use the directory as the package key (one entry per dir).
		for _, e := range out {
			if e == rel {
				return nil
			}
		}
		out = append(out, rel)
		return nil
	})
	if err != nil {
		tb.Fatalf("walk internal/: %v", err)
	}
	return out
}
