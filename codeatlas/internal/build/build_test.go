package build

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/mihajlo-jovanovic/codeatlas/internal/canonical"
)

// ── pure function golden tables ────────────────────────────────────────────

type makeIDCase struct {
	Name     string   `json:"name"`
	Args     []string `json:"args"`
	Expected string   `json:"expected"`
}

type makeIDSpec struct {
	Cases []makeIDCase `json:"cases"`
}

func TestMakeID_GoldenTable(t *testing.T) {
	data, err := os.ReadFile("../../testdata/golden/pure/make_id.json")
	if err != nil {
		t.Fatalf("read golden: %v", err)
	}
	var spec makeIDSpec
	if err := json.Unmarshal(data, &spec); err != nil {
		t.Fatalf("parse golden: %v", err)
	}
	if len(spec.Cases) == 0 {
		t.Fatal("no cases loaded")
	}
	for _, c := range spec.Cases {
		c := c
		t.Run(c.Name, func(t *testing.T) {
			got := MakeID(c.Args...)
			if got != c.Expected {
				t.Fatalf("MakeID(%q) = %q, want %q", c.Args, got, c.Expected)
			}
		})
	}
}

func TestNormalizeID_GoldenTable(t *testing.T) {
	data, err := os.ReadFile("../../testdata/golden/pure/normalize_id.json")
	if err != nil {
		t.Fatalf("read golden: %v", err)
	}
	var spec makeIDSpec
	if err := json.Unmarshal(data, &spec); err != nil {
		t.Fatalf("parse golden: %v", err)
	}
	if len(spec.Cases) == 0 {
		t.Fatal("no cases loaded")
	}
	for _, c := range spec.Cases {
		c := c
		t.Run(c.Name, func(t *testing.T) {
			if len(c.Args) != 1 {
				t.Fatalf("normalize_id case must have exactly one arg, got %d", len(c.Args))
			}
			got := NormalizeID(c.Args[0])
			if got != c.Expected {
				t.Fatalf("NormalizeID(%q) = %q, want %q", c.Args[0], got, c.Expected)
			}
		})
	}
}

// ── DeduplicateByLabel golden table ────────────────────────────────────────

type dedupCase struct {
	Name     string                  `json:"name"`
	Nodes    []map[string]any        `json:"nodes"`
	Edges    []map[string]any        `json:"edges"`
	Expected map[string][]map[string]any `json:"expected"`
}

type dedupSpec struct {
	Cases []dedupCase `json:"cases"`
}

func TestDeduplicateByLabel_GoldenTable(t *testing.T) {
	data, err := os.ReadFile("../../testdata/golden/pure/dedup_by_label.json")
	if err != nil {
		t.Fatalf("read golden: %v", err)
	}
	var spec dedupSpec
	if err := json.Unmarshal(data, &spec); err != nil {
		t.Fatalf("parse golden: %v", err)
	}
	if len(spec.Cases) == 0 {
		t.Fatal("no cases loaded")
	}
	for _, c := range spec.Cases {
		c := c
		t.Run(c.Name, func(t *testing.T) {
			gotNodes, gotEdges := DeduplicateByLabel(c.Nodes, c.Edges)
			wantNodes := c.Expected["nodes"]
			wantEdges := c.Expected["edges"]
			if !equalNodeLists(gotNodes, wantNodes) {
				t.Fatalf("nodes mismatch:\n  got:  %s\n  want: %s",
					prettyJSON(gotNodes), prettyJSON(wantNodes))
			}
			if !equalNodeLists(gotEdges, wantEdges) {
				t.Fatalf("edges mismatch:\n  got:  %s\n  want: %s",
					prettyJSON(gotEdges), prettyJSON(wantEdges))
			}
		})
	}
}

func equalNodeLists(a, b []map[string]any) bool {
	if len(a) == 0 && len(b) == 0 {
		return true
	}
	if len(a) != len(b) {
		return false
	}
	// Compare via JSON round-trip to normalize numeric types (float64 vs int).
	aj, _ := json.Marshal(a)
	bj, _ := json.Marshal(b)
	var av, bv any
	json.Unmarshal(aj, &av)
	json.Unmarshal(bj, &bv)
	return reflect.DeepEqual(av, bv)
}

func prettyJSON(v any) string {
	b, _ := json.MarshalIndent(v, "", "  ")
	return string(b)
}

// ── Corpus build parity: extract.json → graph.json ─────────────────────────

func TestBuildFromJSON_CorpusParity(t *testing.T) {
	corpora := []string{"single_python", "single_java", "corpus_simple"}
	for _, name := range corpora {
		name := name
		t.Run(name, func(t *testing.T) {
			extractPath := filepath.Join("..", "..", "testdata", "golden", name, "extract.json")
			graphPath := filepath.Join("..", "..", "testdata", "golden", name, "graph.json")
			fixtureRoot := filepath.Join("..", "..", "testdata", "fixtures", name)

			extractRaw, err := os.ReadFile(extractPath)
			if err != nil {
				t.Fatalf("read extract.json: %v", err)
			}
			// UseNumber preserves the textual form of numbers (1.0 stays 1.0)
			// across the unmarshal → AddEdge attrs → MarshalJSON pipeline,
			// matching Python's float repr. Without this, json.Marshal of a
			// float64(1.0) drops the trailing zero and produces "1".
			dec := json.NewDecoder(bytes.NewReader(extractRaw))
			dec.UseNumber()
			var extraction map[string]any
			if err := dec.Decode(&extraction); err != nil {
				t.Fatalf("parse extract.json: %v", err)
			}

			g := BuildFromJSON(extraction, false)

			rawOut, err := json.Marshal(g)
			if err != nil {
				t.Fatalf("marshal graph: %v", err)
			}
			dec2 := json.NewDecoder(bytes.NewReader(rawOut))
			dec2.UseNumber()
			var graphValue any
			if err := dec2.Decode(&graphValue); err != nil {
				t.Fatalf("re-parse graph: %v", err)
			}

			gotBytes, err := canonical.Normalize(graphValue, canonical.Default(fixtureRoot))
			if err != nil {
				t.Fatalf("canonicalize go output: %v", err)
			}

			wantBytes, err := os.ReadFile(graphPath)
			if err != nil {
				t.Fatalf("read graph.json: %v", err)
			}

			if string(gotBytes) != string(wantBytes) {
				t.Fatalf("graph.json mismatch for %s\n--- want\n%s\n--- got\n%s",
					name, string(wantBytes), string(gotBytes))
			}
		})
	}
}

// ── BuildMerge ─────────────────────────────────────────────────────────────

func TestBuildMerge_NoExistingFile(t *testing.T) {
	tmp := t.TempDir()
	graphPath := filepath.Join(tmp, "missing.json")

	chunk := map[string]any{
		"nodes": []any{
			map[string]any{"id": "a", "label": "A", "file_type": "code", "source_file": "a.py"},
		},
		"edges": []any{},
	}
	g, err := BuildMerge([]map[string]any{chunk}, graphPath, nil, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if g.NumNodes() != 1 {
		t.Errorf("expected 1 node, got %d", g.NumNodes())
	}
}

func TestBuildMerge_GrowsExistingGraph(t *testing.T) {
	tmp := t.TempDir()
	graphPath := filepath.Join(tmp, "graph.json")

	// Seed an existing graph file with one node.
	seed := map[string]any{
		"directed":   false,
		"multigraph": false,
		"graph":      map[string]any{},
		"nodes":      []any{map[string]any{"id": "old", "label": "Old"}},
		"links":      []any{},
	}
	seedBytes, _ := json.Marshal(seed)
	if err := os.WriteFile(graphPath, seedBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	chunk := map[string]any{
		"nodes": []any{
			map[string]any{"id": "new", "label": "New", "file_type": "code", "source_file": "n.py"},
		},
		"edges": []any{},
	}
	g, err := BuildMerge([]map[string]any{chunk}, graphPath, nil, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if g.NumNodes() != 2 {
		t.Errorf("expected 2 nodes after merge, got %d", g.NumNodes())
	}
	if !g.HasNode("old") || !g.HasNode("new") {
		ids := []string{}
		for _, n := range g.Nodes() {
			ids = append(ids, n.ID)
		}
		t.Errorf("expected both old and new nodes; have: %v", ids)
	}
}

func TestBuildMerge_ShrinkGuardRefuses(t *testing.T) {
	tmp := t.TempDir()
	graphPath := filepath.Join(tmp, "graph.json")

	seed := map[string]any{
		"directed":   false,
		"multigraph": false,
		"graph":      map[string]any{},
		"nodes": []any{
			map[string]any{"id": "a", "label": "A"},
			map[string]any{"id": "b", "label": "B"},
		},
		"links": []any{},
	}
	seedBytes, _ := json.Marshal(seed)
	if err := os.WriteFile(graphPath, seedBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	// Pass empty new chunks → result has 2 (unchanged), no shrink.
	if _, err := BuildMerge(nil, graphPath, nil, false); err != nil {
		t.Errorf("monotone merge unexpectedly failed: %v", err)
	}

	// Now pass a chunk that doesn't include the existing nodes — that's still
	// monotone because existing graph is prepended to chunks. So to actually
	// trigger the shrink, we need to corrupt by passing a chunk smaller than
	// existing AND also bypass the prepend. The shrink guard only fires after
	// prune_sources removes nodes; verify that path explicitly.
	g, err := BuildMerge(nil, graphPath, []string{"unknown.py"}, false)
	if err != nil {
		t.Errorf("prune of unknown source should not shrink: %v", err)
	}
	if g.NumNodes() != 2 {
		t.Errorf("expected 2 nodes (none pruned), got %d", g.NumNodes())
	}
}

func TestBuildMerge_PruneSourcesRemovesNodes(t *testing.T) {
	tmp := t.TempDir()
	graphPath := filepath.Join(tmp, "graph.json")

	seed := map[string]any{
		"directed":   false,
		"multigraph": false,
		"graph":      map[string]any{},
		"nodes": []any{
			map[string]any{"id": "a", "label": "A", "source_file": "keep.py"},
			map[string]any{"id": "b", "label": "B", "source_file": "drop.py"},
			map[string]any{"id": "c", "label": "C", "source_file": "drop.py"},
		},
		"links": []any{},
	}
	seedBytes, _ := json.Marshal(seed)
	if err := os.WriteFile(graphPath, seedBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	// Pruning 2 nodes shrinks 3→1, but the shrink guard fires because we
	// also have prune_sources. We ASKED to remove, so the documented
	// behavior is: still raise (the spec says "raise on shrink — pass
	// prune_sources if you intend to remove"). The Python implementation
	// runs the shrink guard AFTER prune; verify Go matches by expecting the
	// error AND the post-prune node count.
	g, err := BuildMerge(nil, graphPath, []string{"drop.py"}, false)
	if err == nil {
		t.Fatal("expected shrink-guard error after prune")
	}
	if g.NumNodes() != 1 {
		t.Errorf("expected 1 node remaining (a), got %d", g.NumNodes())
	}
}

