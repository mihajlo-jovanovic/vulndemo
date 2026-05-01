package canonical

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// helper: round-trips a JSON literal through Normalize for the given root.
func normalizeFromJSON(t *testing.T, src string, opts Options) []byte {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader([]byte(src)))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("decode fixture: %v", err)
	}
	out, err := Normalize(v, opts)
	if err != nil {
		t.Fatalf("Normalize: %v", err)
	}
	return out
}

func TestNormalize_DoesNotMutateInput(t *testing.T) {
	in := map[string]any{
		"directed":   false,
		"multigraph": false,
		"graph":      map[string]any{},
		"nodes": []any{
			map[string]any{"id": "b", "label": "B"},
			map[string]any{"id": "a", "label": "A"},
		},
		"links": []any{
			map[string]any{"source": "b", "target": "a", "relation": "calls"},
		},
	}
	// Snapshot via JSON so we can compare structurally regardless of map order.
	before, _ := json.Marshal(in)

	if _, err := Normalize(in, Default("")); err != nil {
		t.Fatalf("Normalize: %v", err)
	}

	after, _ := json.Marshal(in)
	// The top-level map iteration order can differ, but the structural
	// content must be identical.
	var b1, b2 any
	_ = json.Unmarshal(before, &b1)
	_ = json.Unmarshal(after, &b2)
	if !reflect.DeepEqual(b1, b2) {
		t.Fatalf("Normalize mutated its input.\nbefore=%s\nafter=%s", before, after)
	}
	// Field-level: still has "links" (NOT renamed to "edges") and the original
	// node order ([b, a]).
	if _, hasLinks := in["links"]; !hasLinks {
		t.Error("input lost its 'links' key — Normalize mutated input")
	}
	if _, hasEdges := in["edges"]; hasEdges {
		t.Error("input gained 'edges' key — Normalize mutated input")
	}
	nodes := in["nodes"].([]any)
	if id := nodes[0].(map[string]any)["id"]; id != "b" {
		t.Errorf("input node order changed; first id = %v, want b", id)
	}
}

func TestNormalize_RenamesLinksToEdges(t *testing.T) {
	src := `{"directed": false, "multigraph": false, "graph": {},
		"nodes": [{"id":"a"},{"id":"b"}],
		"links": [{"source":"a","target":"b","relation":"calls"}]}`
	out := normalizeFromJSON(t, src, Default(""))
	var got map[string]any
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	if _, ok := got["edges"]; !ok {
		t.Error("expected 'edges' in canonical output")
	}
	if _, ok := got["links"]; ok {
		t.Error("'links' should have been renamed away")
	}
}

func TestNormalize_DropsRationaleNodesAndEdges(t *testing.T) {
	src := `{"directed": false, "multigraph": false, "graph": {},
		"nodes": [
			{"id":"a","file_type":"code"},
			{"id":"r","file_type":"rationale"}
		],
		"edges": [
			{"source":"a","target":"r","relation":"explains"}
		]}`
	out := normalizeFromJSON(t, src, Default(""))
	var got map[string]any
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	nodes := got["nodes"].([]any)
	if len(nodes) != 1 {
		t.Fatalf("rationale not dropped: %d nodes", len(nodes))
	}
	if edges := got["edges"].([]any); len(edges) != 0 {
		t.Errorf("edge touching rationale not dropped: %v", edges)
	}
}

func TestNormalize_UndirectedCanonicalisesEdges(t *testing.T) {
	src := `{"directed": false, "multigraph": false, "graph": {},
		"nodes": [{"id":"a"},{"id":"b"}],
		"edges": [{"source":"b","target":"a","relation":"calls"}]}`
	out := normalizeFromJSON(t, src, Default(""))
	var got map[string]any
	_ = json.Unmarshal(out, &got)
	e := got["edges"].([]any)[0].(map[string]any)
	if e["source"] != "a" || e["target"] != "b" {
		t.Errorf("undirected (source,target) not canonicalised: got (%v,%v)", e["source"], e["target"])
	}
}

func TestNormalize_SortsNodesAndEdges(t *testing.T) {
	src := `{"directed": false, "multigraph": false, "graph": {},
		"nodes": [{"id":"b"},{"id":"a"},{"id":"c"}],
		"edges": [
			{"source":"a","target":"c","relation":"calls"},
			{"source":"a","target":"b","relation":"calls"}
		]}`
	out := normalizeFromJSON(t, src, Default(""))
	var got map[string]any
	_ = json.Unmarshal(out, &got)

	ids := []string{}
	for _, n := range got["nodes"].([]any) {
		ids = append(ids, n.(map[string]any)["id"].(string))
	}
	if !reflect.DeepEqual(ids, []string{"a", "b", "c"}) {
		t.Errorf("nodes not sorted by id: %v", ids)
	}
	tgts := []string{}
	for _, e := range got["edges"].([]any) {
		tgts = append(tgts, e.(map[string]any)["target"].(string))
	}
	if !reflect.DeepEqual(tgts, []string{"b", "c"}) {
		t.Errorf("edges not sorted: %v", tgts)
	}
}

func TestNormalize_Idempotent(t *testing.T) {
	src := `{"directed": false, "multigraph": false, "graph": {},
		"nodes": [{"id":"b"},{"id":"a"}],
		"links": [{"source":"b","target":"a","relation":"calls"}]}`
	once := normalizeFromJSON(t, src, Default(""))

	twice, err := NormalizeBytes(once, Default(""))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(once, twice) {
		t.Errorf("Normalize is not idempotent.\n once=%s\ntwice=%s", once, twice)
	}
}

func TestNormalizeBytes_MatchesNormalize(t *testing.T) {
	src := `{"directed": false, "multigraph": false, "graph": {},
		"nodes": [{"id":"b","file_type":"code"},{"id":"a","file_type":"code"}],
		"links": [{"source":"b","target":"a","relation":"calls","weight":1.0}]}`

	dec := json.NewDecoder(bytes.NewReader([]byte(src)))
	dec.UseNumber()
	var v any
	_ = dec.Decode(&v)
	want, err := Normalize(v, Default(""))
	if err != nil {
		t.Fatal(err)
	}
	got, err := NormalizeBytes([]byte(src), Default(""))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(want, got) {
		t.Errorf("NormalizeBytes diverges from Normalize.\nwant=%s\n got=%s", want, got)
	}
}

func TestNormalize_PathRelRewriting(t *testing.T) {
	// Materialise the file on disk; EvalSymlinks needs it to resolve macOS
	// /var → /private/var so the prefix match works.
	root := t.TempDir()
	pkg := filepath.Join(root, "pkg")
	if err := os.MkdirAll(pkg, 0o755); err != nil {
		t.Fatal(err)
	}
	abs := filepath.Join(pkg, "a.py")
	if err := os.WriteFile(abs, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	src := `{"directed": false, "multigraph": false, "graph": {},
		"nodes": [{"id":"a","source_file":"` + abs + `"}],
		"edges": []}`
	out, err := NormalizeBytes([]byte(src), Default(root))
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	_ = json.Unmarshal(out, &got)
	sf := got["nodes"].([]any)[0].(map[string]any)["source_file"].(string)
	if sf != "pkg/a.py" {
		t.Errorf("path not relativized: got %q, want pkg/a.py", sf)
	}
}
