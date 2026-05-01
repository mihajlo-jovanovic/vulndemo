package cli

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/mihajlo-jovanovic/codeatlas/internal/build"
	"github.com/mihajlo-jovanovic/codeatlas/internal/extract"
)

// TestBuildFromExtraction_EquivalentToBuildFromJSON pins the parity contract
// between the typed builder (used by `update`) and the JSON-shaped builder
// (used by cache replay). Same input -> identical marshalled graph.
func TestBuildFromExtraction_EquivalentToBuildFromJSON(t *testing.T) {
	r := &extract.Result{
		Nodes: []extract.Node{
			{ID: "pkg_a", Label: "a", FileType: "file", SourceFile: "a.py", SourceLocation: "L1"},
			{ID: "pkg_a_foo", Label: "foo", FileType: "function", SourceFile: "a.py", SourceLocation: "L4"},
			{ID: "pkg_b", Label: "b", FileType: "file", SourceFile: "b.py", SourceLocation: "L1"},
			{ID: "pkg_b_bar", Label: "bar", FileType: "function", SourceFile: "b.py", SourceLocation: "L7"},
		},
		Edges: []extract.Edge{
			{
				Source: "pkg_a", Target: "pkg_a_foo",
				Relation:   "defines",
				Confidence: "EXTRACTED",
				SourceFile: "a.py", SourceLocation: "L4",
				Weight: "1.0",
			},
			{
				Source: "pkg_b", Target: "pkg_b_bar",
				Relation:   "defines",
				Confidence: "EXTRACTED",
				SourceFile: "b.py", SourceLocation: "L7",
				Weight: "1.0",
			},
			{
				Source: "pkg_a_foo", Target: "pkg_b_bar",
				Relation:        "calls",
				Confidence:      "INFERRED",
				ConfidenceScore: "0.8",
				SourceFile:      "a.py", SourceLocation: "L5",
				Weight: "0.8",
			},
			// Dangling edge — must be dropped by both builders.
			{
				Source: "pkg_a_foo", Target: "external_lib",
				Relation:   "calls",
				Confidence: "INFERRED",
				SourceFile: "a.py", SourceLocation: "L6",
				Weight: "0.8",
			},
		},
	}

	gTyped := buildFromExtraction(r, false)

	// Round-trip the typed result through JSON to feed BuildFromJSON.
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var asMap map[string]any
	if err := dec.Decode(&asMap); err != nil {
		t.Fatalf("decode: %v", err)
	}
	gJSON := build.BuildFromJSON(asMap, false)

	if gTyped.NumNodes() != gJSON.NumNodes() {
		t.Errorf("node count: typed=%d json=%d", gTyped.NumNodes(), gJSON.NumNodes())
	}
	if gTyped.NumEdges() != gJSON.NumEdges() {
		t.Errorf("edge count: typed=%d json=%d", gTyped.NumEdges(), gJSON.NumEdges())
	}

	typedBytes, err := json.Marshal(gTyped)
	if err != nil {
		t.Fatal(err)
	}
	jsonBytes, err := json.Marshal(gJSON)
	if err != nil {
		t.Fatal(err)
	}
	// Compare structurally — Marshal can vary in attr-map ordering inside
	// nested maps because the underlying maps iterate non-deterministically.
	var aTree, bTree any
	if err := json.Unmarshal(typedBytes, &aTree); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(jsonBytes, &bTree); err != nil {
		t.Fatal(err)
	}
	a, _ := json.Marshal(canonicalForCompare(aTree))
	b, _ := json.Marshal(canonicalForCompare(bTree))
	if !bytes.Equal(a, b) {
		t.Errorf("graphs diverge:\n typed=%s\n  json=%s", a, b)
	}
}

// canonicalForCompare deeply sorts map keys so two JSON values can be byte-
// compared without depending on Go's map iteration order. Slices are left
// in document order (significant for our graph shape).
func canonicalForCompare(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, vv := range x {
			out[k] = canonicalForCompare(vv)
		}
		// json.Marshal of map[string]any sorts keys alphabetically, so the
		// recursive canonicalisation here is sufficient.
		return out
	case []any:
		out := make([]any, len(x))
		for i, vv := range x {
			out[i] = canonicalForCompare(vv)
		}
		return out
	default:
		return v
	}
}
