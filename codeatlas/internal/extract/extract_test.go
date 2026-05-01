package extract

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/mihajlo-jovanovic/codeatlas/internal/canonical"
)

// TestExtract_SinglePythonParity runs the Go extractor against the
// single_python fixture and diffs canonical output against extract.json.
func TestExtract_SinglePythonParity(t *testing.T) {
	fixtureRoot := absFixture(t, "single_python")
	pyPath := filepath.Join(fixtureRoot, "example.py")

	withClearCache(t, fixtureRoot, func() {
		gotJSON := runExtract(t, []string{pyPath}, fixtureRoot)
		assertGoldenMatches(t, gotJSON, "single_python")
	})
}

// TestExtract_SingleJavaParity runs the Go extractor against the
// single_java fixture and diffs canonical output against extract.json.
func TestExtract_SingleJavaParity(t *testing.T) {
	fixtureRoot := absFixture(t, "single_java")
	javaPath := filepath.Join(fixtureRoot, "Example.java")

	withClearCache(t, fixtureRoot, func() {
		gotJSON := runExtract(t, []string{javaPath}, fixtureRoot)
		assertGoldenMatches(t, gotJSON, "single_java")
	})
}

// TestExtract_SingleJavaScriptParity runs the Go extractor against the
// single_javascript fixture and diffs canonical output against extract.json.
func TestExtract_SingleJavaScriptParity(t *testing.T) {
	fixtureRoot := absFixture(t, "single_javascript")
	jsPath := filepath.Join(fixtureRoot, "example.js")

	withClearCache(t, fixtureRoot, func() {
		gotJSON := runExtract(t, []string{jsPath}, fixtureRoot)
		assertGoldenMatches(t, gotJSON, "single_javascript")
	})
}

// TestExtract_CorpusSimpleParity runs full mixed-language extraction over
// corpus_simple (Python + Java + JavaScript) and diffs the entire
// extract.json golden.
func TestExtract_CorpusSimpleParity(t *testing.T) {
	fixtureRoot := absFixture(t, "corpus_simple")
	paths := []string{
		filepath.Join(fixtureRoot, "Auth.java"),
		filepath.Join(fixtureRoot, "Marker.java"),
		filepath.Join(fixtureRoot, "app.js"),
		filepath.Join(fixtureRoot, "auth.py"),
		filepath.Join(fixtureRoot, "models.py"),
		filepath.Join(fixtureRoot, "utils.js"),
	}

	withClearCache(t, fixtureRoot, func() {
		gotJSON := runExtract(t, paths, fixtureRoot)
		assertGoldenMatches(t, gotJSON, "corpus_simple")
	})
}

// TestExtract_CacheRoundTrip verifies a second call returns the same
// nodes (cache hit path) and that one cache file gets written.
func TestExtract_CacheRoundTrip(t *testing.T) {
	tmp := t.TempDir()
	pyPath := filepath.Join(tmp, "x.py")
	mustWriteFile(t, pyPath, "class Foo:\n    def bar(self):\n        pass\n")

	first, err := Extract([]string{pyPath}, tmp)
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Nodes) == 0 {
		t.Fatal("first run returned no nodes")
	}

	cacheDir := filepath.Join(tmp, "graphify-out", "cache")
	entries, err := os.ReadDir(cacheDir)
	if err != nil {
		t.Fatalf("expected cache dir, got error: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("expected exactly 1 cache entry, got %d", len(entries))
	}

	second, err := Extract([]string{pyPath}, tmp)
	if err != nil {
		t.Fatal(err)
	}
	if !sameNodeIDs(first.Nodes, second.Nodes) {
		t.Errorf("cache hit returned different nodes\nfirst:  %v\nsecond: %v",
			nodeIDs(first.Nodes), nodeIDs(second.Nodes))
	}
}

// ── helpers ────────────────────────────────────────────────────────────────

func runExtract(t *testing.T, paths []string, cacheRoot string) []byte {
	t.Helper()
	res, err := Extract(paths, cacheRoot)
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	rawJSON, err := json.Marshal(res)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	dec := json.NewDecoder(bytes.NewReader(rawJSON))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("re-parse: %v", err)
	}
	got, err := canonical.Normalize(v, canonical.Default(cacheRoot))
	if err != nil {
		t.Fatalf("canonicalize: %v", err)
	}
	return got
}

func assertGoldenMatches(t *testing.T, got []byte, name string) {
	t.Helper()
	goldenPath := filepath.Join("..", "..", "testdata", "golden", name, "extract.json")
	want, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatalf("read golden: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s extract.json mismatch\n--- want\n%s\n--- got\n%s",
			name, string(want), string(got))
	}
}

func absFixture(t *testing.T, name string) string {
	t.Helper()
	abs, err := filepath.Abs(filepath.Join("..", "..", "testdata", "fixtures", name))
	if err != nil {
		t.Fatal(err)
	}
	return abs
}

func withClearCache(t *testing.T, fixtureRoot string, fn func()) {
	t.Helper()
	cacheDir := filepath.Join(fixtureRoot, "graphify-out", "cache")
	_ = os.RemoveAll(cacheDir)
	defer os.RemoveAll(cacheDir)
	fn()
}

func mustWriteFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func nodeIDs(nodes []Node) []string {
	out := make([]string, len(nodes))
	for i, n := range nodes {
		out[i] = n.ID
	}
	sort.Strings(out)
	return out
}

func sameNodeIDs(a, b []Node) bool {
	if len(a) != len(b) {
		return false
	}
	ai, bi := nodeIDs(a), nodeIDs(b)
	for i := range ai {
		if ai[i] != bi[i] {
			return false
		}
	}
	return true
}
