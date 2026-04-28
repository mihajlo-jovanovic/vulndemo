package graph

import (
	"encoding/json"
	"testing"
)

func TestAddNode_LastWriteWinsAttrs(t *testing.T) {
	g := New(false)
	g.AddNode("a", map[string]any{"label": "Alpha", "color": "red"})
	g.AddNode("a", map[string]any{"label": "Alpha2"})
	if g.NumNodes() != 1 {
		t.Fatalf("expected 1 node, got %d", g.NumNodes())
	}
	n, _ := g.GetNode("a")
	if n.Attrs["label"] != "Alpha2" {
		t.Errorf("label not overwritten: %v", n.Attrs["label"])
	}
	if n.Attrs["color"] != "red" {
		t.Errorf("expected pre-existing attr to survive merge, got %v", n.Attrs["color"])
	}
}

func TestAddEdge_UndirectedCanonicalKey(t *testing.T) {
	g := New(false)
	g.AddNode("a", nil)
	g.AddNode("b", nil)
	g.AddEdge("a", "b", map[string]any{"weight": 1.0})
	g.AddEdge("b", "a", map[string]any{"weight": 2.0})
	if g.NumEdges() != 1 {
		t.Fatalf("undirected: expected 1 edge, got %d", g.NumEdges())
	}
	e := g.Edges()[0]
	if e.Attrs["weight"] != 2.0 {
		t.Errorf("expected last-write to overwrite weight, got %v", e.Attrs["weight"])
	}
	// Original src/tgt order preserved from first insert.
	if e.Source != "a" || e.Target != "b" {
		t.Errorf("expected original (a,b) ordering, got (%s,%s)", e.Source, e.Target)
	}
}

func TestAddEdge_DirectedDistinctEdges(t *testing.T) {
	g := New(true)
	g.AddNode("a", nil)
	g.AddNode("b", nil)
	g.AddEdge("a", "b", map[string]any{"weight": 1.0})
	g.AddEdge("b", "a", map[string]any{"weight": 2.0})
	if g.NumEdges() != 2 {
		t.Fatalf("directed: expected 2 edges, got %d", g.NumEdges())
	}
}

func TestRemoveNode_DropsTouchingEdges(t *testing.T) {
	g := New(false)
	g.AddNode("a", nil)
	g.AddNode("b", nil)
	g.AddNode("c", nil)
	g.AddEdge("a", "b", nil)
	g.AddEdge("b", "c", nil)
	g.RemoveNode("b")
	if g.NumNodes() != 2 || g.NumEdges() != 0 {
		t.Fatalf("after remove(b): nodes=%d edges=%d (want 2/0)", g.NumNodes(), g.NumEdges())
	}
	if g.HasNode("b") {
		t.Error("b still present after RemoveNode")
	}
}

func TestRoundTrip_EmptyGraph(t *testing.T) {
	g := New(false)
	data, err := json.Marshal(g)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	g2, err := Unmarshal(data)
	if err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if g2.NumNodes() != 0 || g2.NumEdges() != 0 {
		t.Fatalf("expected empty round-trip, got %d/%d", g2.NumNodes(), g2.NumEdges())
	}
}

func TestRoundTrip_NodeAndEdgeAttrs(t *testing.T) {
	g := New(false)
	g.AddNode("a", map[string]any{"label": "Alpha", "file_type": "code"})
	g.AddNode("b", map[string]any{"label": "Beta", "file_type": "code"})
	g.AddEdge("a", "b", map[string]any{
		"relation":   "calls",
		"confidence": "EXTRACTED",
		"weight":     1.0,
		"_src":       "a",
		"_tgt":       "b",
	})
	data, err := json.Marshal(g)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	// Sanity-check the wire shape uses "links" (NetworkX legacy).
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	if _, ok := raw["links"]; !ok {
		t.Errorf("expected 'links' key in serialized output, got keys: %v", raw)
	}

	g2, err := Unmarshal(data)
	if err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if g2.NumNodes() != 2 || g2.NumEdges() != 1 {
		t.Fatalf("counts: nodes=%d edges=%d", g2.NumNodes(), g2.NumEdges())
	}
	n, _ := g2.GetNode("a")
	if n.Attrs["label"] != "Alpha" {
		t.Errorf("label mismatch: %v", n.Attrs["label"])
	}
	e := g2.Edges()[0]
	if e.Attrs["relation"] != "calls" {
		t.Errorf("relation: %v", e.Attrs["relation"])
	}
}

func TestUnmarshal_AcceptsEdgesAlias(t *testing.T) {
	// Newer NetworkX emits "edges" instead of "links". Reader must accept both.
	in := `{
		"directed": false, "multigraph": false, "graph": {},
		"nodes": [{"id":"a"},{"id":"b"}],
		"edges": [{"source":"a","target":"b","relation":"calls"}]
	}`
	g, err := Unmarshal([]byte(in))
	if err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if g.NumNodes() != 2 || g.NumEdges() != 1 {
		t.Fatalf("counts: nodes=%d edges=%d", g.NumNodes(), g.NumEdges())
	}
}

func TestUnmarshal_CorruptJSON(t *testing.T) {
	if _, err := Unmarshal([]byte("not json")); err == nil {
		t.Fatal("expected error on corrupt JSON")
	}
}
