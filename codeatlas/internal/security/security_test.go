package security

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ── SanitizeLabel — golden table parity ────────────────────────────────────

type sanitizeCase struct {
	Name     string  `json:"name"`
	Args     []*string `json:"args"`
	Expected string  `json:"expected"`
}

type sanitizeSpec struct {
	Cases []sanitizeCase `json:"cases"`
}

func TestSanitizeLabel_GoldenTable(t *testing.T) {
	data, err := os.ReadFile("../../testdata/golden/pure/sanitize_label.json")
	if err != nil {
		t.Fatalf("read golden: %v", err)
	}
	var spec sanitizeSpec
	if err := json.Unmarshal(data, &spec); err != nil {
		t.Fatalf("parse golden: %v", err)
	}
	if len(spec.Cases) == 0 {
		t.Fatal("no cases loaded")
	}
	for _, c := range spec.Cases {
		c := c
		t.Run(c.Name, func(t *testing.T) {
			var input string
			if len(c.Args) > 0 && c.Args[0] != nil {
				input = *c.Args[0]
			}
			got := SanitizeLabel(input)
			if got != c.Expected {
				t.Fatalf("input=%q got=%q want=%q", input, got, c.Expected)
			}
		})
	}
}

// ── ValidateGraphPath — behavior tests (no Python golden needed) ──────────

func TestValidateGraphPath_HappyPath(t *testing.T) {
	tmp := t.TempDir()
	base := filepath.Join(tmp, "graphify-out")
	if err := os.MkdirAll(base, 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(base, "graph.json")
	if err := os.WriteFile(target, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}

	resolved, err := ValidateGraphPath(target, base)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !filepath.IsAbs(resolved) {
		t.Errorf("expected absolute path, got %q", resolved)
	}
	if !strings.HasSuffix(resolved, "graph.json") {
		t.Errorf("expected suffix graph.json, got %q", resolved)
	}
}

func TestValidateGraphPath_BaseMissing(t *testing.T) {
	tmp := t.TempDir()
	missing := filepath.Join(tmp, "no-such-graphify-out")
	_, err := ValidateGraphPath(filepath.Join(missing, "graph.json"), missing)
	if err == nil {
		t.Fatal("expected error for missing base")
	}
	if !strings.Contains(err.Error(), "Graph base directory does not exist") {
		t.Fatalf("wrong error: %v", err)
	}
}

func TestValidateGraphPath_PathEscapesBase(t *testing.T) {
	tmp := t.TempDir()
	base := filepath.Join(tmp, "graphify-out")
	if err := os.MkdirAll(base, 0o755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(tmp, "outside.json")
	if err := os.WriteFile(outside, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := ValidateGraphPath(outside, base)
	if err == nil {
		t.Fatal("expected error for path escaping base")
	}
	if !strings.Contains(err.Error(), "escapes the allowed directory") {
		t.Fatalf("wrong error: %v", err)
	}
}

func TestValidateGraphPath_FileMissing(t *testing.T) {
	tmp := t.TempDir()
	base := filepath.Join(tmp, "graphify-out")
	if err := os.MkdirAll(base, 0o755); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(base, "nope.json")
	_, err := ValidateGraphPath(missing, base)
	if err == nil {
		t.Fatal("expected error for missing file")
	}
	if !strings.Contains(err.Error(), "Graph file not found") {
		t.Fatalf("wrong error: %v", err)
	}
}

func TestValidateGraphPath_BaseEqualsPath(t *testing.T) {
	tmp := t.TempDir()
	base := filepath.Join(tmp, "graphify-out")
	if err := os.MkdirAll(base, 0o755); err != nil {
		t.Fatal(err)
	}
	resolved, err := ValidateGraphPath(base, base)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !filepath.IsAbs(resolved) {
		t.Errorf("expected absolute path, got %q", resolved)
	}
}
