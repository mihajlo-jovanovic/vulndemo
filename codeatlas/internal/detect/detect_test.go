package detect

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/mihajlo-jovanovic/codeatlas/internal/canonical"
)

func TestDetect_CorpusParity(t *testing.T) {
	corpora := []string{"single_python", "single_java", "corpus_simple"}
	for _, name := range corpora {
		name := name
		t.Run(name, func(t *testing.T) {
			fixtureRoot := filepath.Join("..", "..", "testdata", "fixtures", name)
			goldenPath := filepath.Join("..", "..", "testdata", "golden", name, "detect.json")

			res, err := Detect(fixtureRoot, Options{})
			if err != nil {
				t.Fatalf("Detect: %v", err)
			}

			gotJSON, err := json.Marshal(res)
			if err != nil {
				t.Fatalf("marshal result: %v", err)
			}
			dec := json.NewDecoder(bytes.NewReader(gotJSON))
			dec.UseNumber()
			var gotValue any
			if err := dec.Decode(&gotValue); err != nil {
				t.Fatalf("re-parse: %v", err)
			}

			gotBytes, err := canonical.Normalize(gotValue, canonical.Default(fixtureRoot))
			if err != nil {
				t.Fatalf("canonicalize: %v", err)
			}

			wantBytes, err := os.ReadFile(goldenPath)
			if err != nil {
				t.Fatalf("read golden: %v", err)
			}

			if string(gotBytes) != string(wantBytes) {
				t.Fatalf("detect.json mismatch for %s\n--- want\n%s\n--- got\n%s",
					name, string(wantBytes), string(gotBytes))
			}
		})
	}
}

func TestDetect_SkipDirs(t *testing.T) {
	tmp := t.TempDir()
	mustWrite(t, filepath.Join(tmp, "keep.py"), "x = 1")
	mustWrite(t, filepath.Join(tmp, "venv", "skip.py"), "x = 2")
	mustWrite(t, filepath.Join(tmp, "node_modules", "skip.py"), "x = 3")
	mustWrite(t, filepath.Join(tmp, "__pycache__", "skip.py"), "x = 4")
	mustWrite(t, filepath.Join(tmp, "graphify-out", "old.py"), "x = 5")

	res, err := Detect(tmp, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Files.Code) != 1 {
		t.Fatalf("expected 1 code file, got %d: %v", len(res.Files.Code), res.Files.Code)
	}
	if filepath.Base(res.Files.Code[0]) != "keep.py" {
		t.Errorf("unexpected file: %s", res.Files.Code[0])
	}
}

func TestDetect_SensitiveFilesSkipped(t *testing.T) {
	tmp := t.TempDir()
	mustWrite(t, filepath.Join(tmp, "ok.py"), "x = 1")
	mustWrite(t, filepath.Join(tmp, "secrets.env"), "TOKEN=abc")
	mustWrite(t, filepath.Join(tmp, "key.pem"), "-----BEGIN-----")
	mustWrite(t, filepath.Join(tmp, "id_rsa"), "ssh-rsa")
	mustWrite(t, filepath.Join(tmp, "credentials.py"), "x = 1") // matches "credential" regex

	res, err := Detect(tmp, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Files.Code) != 1 {
		t.Fatalf("expected only ok.py in code list, got %v", res.Files.Code)
	}
	if len(res.SkippedSensitive) != 4 {
		t.Errorf("expected 4 sensitive skips, got %d: %v", len(res.SkippedSensitive), res.SkippedSensitive)
	}
}

func TestDetect_GraphifyignorePruning(t *testing.T) {
	tmp := t.TempDir()
	mustWrite(t, filepath.Join(tmp, "keep.py"), "x = 1")
	mustWrite(t, filepath.Join(tmp, "scratch.py"), "x = 2")
	mustWrite(t, filepath.Join(tmp, ".graphifyignore"), "scratch.py\n# comment\n\n")

	res, err := Detect(tmp, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if res.GraphifyignorePatterns != 1 {
		t.Errorf("expected 1 pattern loaded, got %d", res.GraphifyignorePatterns)
	}
	if len(res.Files.Code) != 1 || filepath.Base(res.Files.Code[0]) != "keep.py" {
		t.Errorf("expected only keep.py, got %v", res.Files.Code)
	}
}

func TestDetect_NonPythonOrJavaSkipped(t *testing.T) {
	tmp := t.TempDir()
	mustWrite(t, filepath.Join(tmp, "a.py"), "x = 1")
	mustWrite(t, filepath.Join(tmp, "b.java"), "class B {}")
	mustWrite(t, filepath.Join(tmp, "c.go"), "package c")
	mustWrite(t, filepath.Join(tmp, "d.md"), "# doc")
	mustWrite(t, filepath.Join(tmp, "e.txt"), "text")

	res, err := Detect(tmp, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Files.Code) != 2 {
		t.Errorf("expected 2 code files (py + java), got %d: %v", len(res.Files.Code), res.Files.Code)
	}
}

func TestDetect_LockfilesSkipped(t *testing.T) {
	tmp := t.TempDir()
	mustWrite(t, filepath.Join(tmp, "a.py"), "x = 1")
	mustWrite(t, filepath.Join(tmp, "package-lock.json"), "{}")
	mustWrite(t, filepath.Join(tmp, "go.sum"), "x")

	res, err := Detect(tmp, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Files.Code) != 1 {
		t.Errorf("expected 1 code file, got %d", len(res.Files.Code))
	}
	// .json and unknown ext are non-code, but skipFiles match would prevent
	// even classification from running. Either way, they shouldn't appear.
	if len(res.SkippedSensitive) != 0 {
		t.Errorf("lockfiles should not appear in sensitive list: %v", res.SkippedSensitive)
	}
}

func TestDetect_HiddenFilesAtRootSkipped(t *testing.T) {
	tmp := t.TempDir()
	mustWrite(t, filepath.Join(tmp, "a.py"), "x = 1")
	mustWrite(t, filepath.Join(tmp, ".hidden.py"), "x = 2")

	res, err := Detect(tmp, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Files.Code) != 1 || filepath.Base(res.Files.Code[0]) != "a.py" {
		t.Errorf("expected only a.py, got %v", res.Files.Code)
	}
}

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
