package cli

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// stageCorpus copies testdata/fixtures/<name>/ into a fresh temp dir so the
// pipeline can write under graphify-out/ without polluting the repo.
func stageCorpus(t *testing.T, name string) string {
	t.Helper()
	src := filepath.Join("..", "..", "testdata", "fixtures", name)
	dst := t.TempDir()
	if err := os.CopyFS(dst, os.DirFS(src)); err != nil {
		t.Fatalf("copy fixture: %v", err)
	}
	return dst
}

func TestRunUpdate_GoldenParity(t *testing.T) {
	tmp := stageCorpus(t, "corpus_simple")

	var stdout, stderr writeBuf
	code := RunUpdateFromArgs([]string{tmp}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit %d, stderr=%q", code, stderr.String())
	}

	gotBytes, err := os.ReadFile(filepath.Join(tmp, "graphify-out", "graph.json"))
	if err != nil {
		t.Fatalf("read produced graph.json: %v", err)
	}
	wantBytes, err := os.ReadFile(filepath.Join("..", "..", "testdata", "golden", "corpus_simple", "graph.json"))
	if err != nil {
		t.Fatalf("read golden: %v", err)
	}
	if string(gotBytes) != string(wantBytes) {
		t.Fatalf("graph.json mismatch\n--- want\n%s\n--- got\n%s", string(wantBytes), string(gotBytes))
	}

	if !strings.Contains(stdout.String(), "[codeatlas] Rebuilt:") {
		t.Errorf("missing rebuilt banner: %q", stdout.String())
	}
}

func TestRunUpdate_BareArgFallback(t *testing.T) {
	fixture := stageCorpus(t, "corpus_simple")

	// Resolve fixture the same way update.go does, since the .graphify_root
	// pointer it writes is the EvalSymlinks'd absolute path.
	resolvedFixture, err := filepath.EvalSymlinks(fixture)
	if err != nil {
		t.Fatalf("evalsymlinks fixture: %v", err)
	}

	cwd := t.TempDir()
	if err := os.MkdirAll(filepath.Join(cwd, "graphify-out"), 0o755); err != nil {
		t.Fatal(err)
	}
	pointer := filepath.Join(cwd, "graphify-out", ".graphify_root")
	if err := os.WriteFile(pointer, []byte(resolvedFixture), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(cwd)

	var stdout, stderr writeBuf
	code := RunUpdateFromArgs(nil, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit %d, stderr=%q", code, stderr.String())
	}

	if _, err := os.Stat(filepath.Join(resolvedFixture, "graphify-out", "graph.json")); err != nil {
		t.Fatalf("expected graph.json under fixture, got: %v", err)
	}
	if _, err := os.Stat(filepath.Join(cwd, "graphify-out", "graph.json")); err == nil {
		t.Fatalf("graph.json should not be written under cwd")
	}
}

func TestRunUpdate_EmptyCorpus(t *testing.T) {
	tmp := t.TempDir()

	var stdout, stderr writeBuf
	code := RunUpdateFromArgs([]string{tmp}, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("expected exit 1, got %d (stderr=%q)", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "No code files found") {
		t.Fatalf("missing empty-corpus message: %q", stdout.String())
	}
	// graphify-out/ must NOT be created when there's nothing to write.
	if _, err := os.Stat(filepath.Join(tmp, "graphify-out")); !os.IsNotExist(err) {
		t.Fatalf("expected no graphify-out dir, got err=%v", err)
	}
}

func TestRunUpdate_MissingPath(t *testing.T) {
	var stdout, stderr writeBuf
	code := RunUpdateFromArgs([]string{"/nonexistent/codeatlas-update-test-zzz"}, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("expected exit 1, got %d", code)
	}
	if !strings.Contains(stderr.String(), "error: path not found:") {
		t.Fatalf("missing path-not-found message: %q", stderr.String())
	}
}

func TestRunUpdate_CacheReusedOnRerun(t *testing.T) {
	tmp := stageCorpus(t, "corpus_simple")

	var stdout, stderr writeBuf
	if code := RunUpdateFromArgs([]string{tmp}, &stdout, &stderr); code != 0 {
		t.Fatalf("first run exit %d, stderr=%q", code, stderr.String())
	}
	cacheDir := filepath.Join(tmp, "graphify-out", "cache")
	entries := countJSONFiles(t, cacheDir)
	if entries == 0 {
		t.Fatalf("expected cache files in %s after first run", cacheDir)
	}

	stdout.Reset()
	stderr.Reset()
	if code := RunUpdateFromArgs([]string{tmp}, &stdout, &stderr); code != 0 {
		t.Fatalf("second run exit %d, stderr=%q", code, stderr.String())
	}
	if got := countJSONFiles(t, cacheDir); got != entries {
		t.Fatalf("cache count changed: %d -> %d", entries, got)
	}
}

func TestRunUpdate_RemovesNeedsUpdateMarker(t *testing.T) {
	tmp := stageCorpus(t, "corpus_simple")
	outDir := filepath.Join(tmp, "graphify-out")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(outDir, "needs_update")
	if err := os.WriteFile(marker, []byte("dirty"), 0o644); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr writeBuf
	if code := RunUpdateFromArgs([]string{tmp}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d, stderr=%q", code, stderr.String())
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("expected needs_update removed, got err=%v", err)
	}
}

func countJSONFiles(t *testing.T, dir string) int {
	t.Helper()
	count := 0
	err := filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(d.Name(), ".json") {
			count++
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", dir, err)
	}
	return count
}
