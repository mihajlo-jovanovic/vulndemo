package cache

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

type fileHashCase struct {
	Name      string `json:"name"`
	Filename  string `json:"filename"`
	Content   string `json:"content,omitempty"`
	ContentB64 string `json:"content_b64,omitempty"`
	Expected  string `json:"expected"`
}

type fileHashSpec struct {
	Cases []fileHashCase `json:"cases"`
}

func TestFileHash_GoldenTable(t *testing.T) {
	data, err := os.ReadFile("../../testdata/golden/pure/file_hash.json")
	if err != nil {
		t.Fatalf("read golden: %v", err)
	}
	var spec fileHashSpec
	if err := json.Unmarshal(data, &spec); err != nil {
		t.Fatalf("parse golden: %v", err)
	}
	if len(spec.Cases) == 0 {
		t.Fatal("no cases loaded")
	}

	root := t.TempDir()
	for _, c := range spec.Cases {
		c := c
		t.Run(c.Name, func(t *testing.T) {
			target := filepath.Join(root, c.Filename)
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				t.Fatal(err)
			}
			var bytes []byte
			if c.ContentB64 != "" {
				b, err := base64.StdEncoding.DecodeString(c.ContentB64)
				if err != nil {
					t.Fatal(err)
				}
				bytes = b
			} else {
				bytes = []byte(c.Content)
			}
			if err := os.WriteFile(target, bytes, 0o644); err != nil {
				t.Fatal(err)
			}
			got, err := FileHash(target, root)
			if err != nil {
				t.Fatalf("FileHash error: %v", err)
			}
			if got != c.Expected {
				t.Fatalf("hash mismatch\n got: %s\nwant: %s", got, c.Expected)
			}
		})
	}
}

func TestFileHash_DirectoryRejected(t *testing.T) {
	root := t.TempDir()
	_, err := FileHash(root, root)
	if err == nil {
		t.Fatal("expected error for directory")
	}
}

func TestSaveAndLoadCached_RoundTrip(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "src.py")
	if err := os.WriteFile(target, []byte("x = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	result := map[string]any{
		"nodes": []any{map[string]any{"id": "x"}},
		"edges": []any{},
	}
	if err := SaveCached(target, result, root); err != nil {
		t.Fatalf("save: %v", err)
	}
	loaded, ok := LoadCached(target, root)
	if !ok {
		t.Fatal("expected cache hit")
	}
	if !reflect.DeepEqual(loaded, result) {
		t.Fatalf("round-trip mismatch\n got: %#v\nwant: %#v", loaded, result)
	}
}

func TestLoadCached_MissReturnsFalse(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "src.py")
	if err := os.WriteFile(target, []byte("x = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := LoadCached(target, root); ok {
		t.Fatal("expected cache miss for unsaved file")
	}
}

func TestSaveCached_ContentChangeInvalidatesCache(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "src.py")
	if err := os.WriteFile(target, []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SaveCached(target, map[string]any{"v": 1}, root); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("v2"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := LoadCached(target, root); ok {
		t.Fatal("expected cache miss after content change")
	}
}
