// Package graph implements the in-memory Graph type and node-link JSON I/O
// described in PORTING_IMPLEMENTATION_SPEC.md section 1.
//
// The reduced-scope Go port treats graphs as undirected and simple by
// default — matching the existing graph.json files produced by the Python
// implementation. Edge attribute writes are last-write-wins for the same
// (u, v) pair.
package graph

import (
	"encoding/json"
	"fmt"
	"sort"
)

// Node holds a string ID plus an arbitrary attribute map. Common attrs:
// label, file_type, source_file, source_location, community, norm_label.
type Node struct {
	ID    string
	Attrs map[string]any
}

// Edge holds endpoints plus an arbitrary attribute map. Common attrs:
// relation, confidence, source_file, source_location, weight, _src, _tgt.
type Edge struct {
	Source string
	Target string
	Attrs  map[string]any
}

// Graph is an undirected (or directed) simple graph. Nodes and edges are
// stored in insertion order so non-randomized iteration is straightforward.
type Graph struct {
	Directed   bool
	Multigraph bool
	GraphAttrs map[string]any

	nodes     map[string]*Node
	nodeOrder []string

	edges   []*Edge
	edgeIdx map[edgeKey]int             // index into edges; canonicalized for undirected
	adj     map[string]map[string]*Edge // src -> tgt -> edge (undirected: both directions)
}

type edgeKey struct{ a, b string }

func New(directed bool) *Graph {
	return &Graph{
		Directed:   directed,
		Multigraph: false,
		GraphAttrs: map[string]any{},
		nodes:      map[string]*Node{},
		edgeIdx:    map[edgeKey]int{},
		adj:        map[string]map[string]*Edge{},
	}
}

// AddNode adds or updates a node. Last-write-wins for attributes; insertion
// order is preserved on first insert only.
func (g *Graph) AddNode(id string, attrs map[string]any) {
	if existing, ok := g.nodes[id]; ok {
		for k, v := range attrs {
			existing.Attrs[k] = v
		}
		return
	}
	cp := make(map[string]any, len(attrs))
	for k, v := range attrs {
		cp[k] = v
	}
	g.nodes[id] = &Node{ID: id, Attrs: cp}
	g.nodeOrder = append(g.nodeOrder, id)
}

// HasNode reports whether the graph contains a node with this ID.
func (g *Graph) HasNode(id string) bool {
	_, ok := g.nodes[id]
	return ok
}

// GetNode returns the node and whether it exists.
func (g *Graph) GetNode(id string) (*Node, bool) {
	n, ok := g.nodes[id]
	return n, ok
}

// AddEdge inserts an edge between src and tgt with the given attributes.
// For undirected graphs, calling AddEdge(b, a) after AddEdge(a, b) overwrites
// the same edge's attributes (last-write-wins, simple-graph semantics).
//
// Both endpoints must already be in the graph; AddEdge does NOT auto-create
// nodes — callers should AddNode first or check HasNode.
func (g *Graph) AddEdge(src, tgt string, attrs map[string]any) {
	key := g.canonicalKey(src, tgt)
	if idx, ok := g.edgeIdx[key]; ok {
		// Last-write-wins on attributes; preserve original source/target order.
		for k, v := range attrs {
			g.edges[idx].Attrs[k] = v
		}
		return
	}
	cp := make(map[string]any, len(attrs))
	for k, v := range attrs {
		cp[k] = v
	}
	e := &Edge{Source: src, Target: tgt, Attrs: cp}
	g.edges = append(g.edges, e)
	g.edgeIdx[key] = len(g.edges) - 1
	g.indexEdge(e)
}

// indexEdge records the edge in the adjacency map. For undirected graphs both
// directions are written; for directed graphs only src→tgt.
func (g *Graph) indexEdge(e *Edge) {
	m, ok := g.adj[e.Source]
	if !ok {
		m = map[string]*Edge{}
		g.adj[e.Source] = m
	}
	m[e.Target] = e
	if !g.Directed {
		m, ok := g.adj[e.Target]
		if !ok {
			m = map[string]*Edge{}
			g.adj[e.Target] = m
		}
		m[e.Source] = e
	}
}

func (g *Graph) canonicalKey(src, tgt string) edgeKey {
	if g.Directed {
		return edgeKey{src, tgt}
	}
	if src <= tgt {
		return edgeKey{src, tgt}
	}
	return edgeKey{tgt, src}
}

// Nodes returns nodes in insertion order. Callers must not mutate the slice
// header but may mutate per-node attribute maps if they own them.
func (g *Graph) Nodes() []*Node {
	out := make([]*Node, 0, len(g.nodeOrder))
	for _, id := range g.nodeOrder {
		out = append(out, g.nodes[id])
	}
	return out
}

// Edges returns edges in insertion order.
func (g *Graph) Edges() []*Edge {
	out := make([]*Edge, len(g.edges))
	copy(out, g.edges)
	return out
}

// NumNodes / NumEdges report cardinalities.
func (g *Graph) NumNodes() int { return len(g.nodes) }
func (g *Graph) NumEdges() int { return len(g.edges) }

// Neighbors returns the IDs of nodes adjacent to id, sorted alphabetically
// for deterministic iteration.
//
// For the undirected graphs used throughout codeatlas (default), this is
// equivalent to NetworkX's `Graph.neighbors`. For a directed graph, both
// in-edges and out-edges contribute — the spec describes codeatlas graphs
// as conceptually undirected, so traversal primitives don't distinguish.
func (g *Graph) Neighbors(id string) []string {
	if _, ok := g.nodes[id]; !ok {
		return nil
	}
	nbrs := g.adj[id]
	out := make([]string, 0, len(nbrs))
	for n := range nbrs {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// Degree returns the number of distinct neighbors of id (NetworkX
// `Graph.degree` semantics, which counts neighbors not edges in a simple
// graph).
func (g *Graph) Degree(id string) int {
	if _, ok := g.nodes[id]; !ok {
		return 0
	}
	return len(g.adj[id])
}

// EdgeBetween returns the (first) edge between u and v in either direction.
// Useful for rendering — codeatlas graphs are simple, so there's at most one.
func (g *Graph) EdgeBetween(u, v string) (*Edge, bool) {
	if nbrs, ok := g.adj[u]; ok {
		if e, ok := nbrs[v]; ok {
			return e, true
		}
	}
	if g.Directed {
		if nbrs, ok := g.adj[v]; ok {
			if e, ok := nbrs[u]; ok {
				return e, true
			}
		}
	}
	return nil, false
}

// RemoveNode removes a node and all edges touching it.
func (g *Graph) RemoveNode(id string) {
	if _, ok := g.nodes[id]; !ok {
		return
	}
	delete(g.nodes, id)
	for i, oid := range g.nodeOrder {
		if oid == id {
			g.nodeOrder = append(g.nodeOrder[:i], g.nodeOrder[i+1:]...)
			break
		}
	}
	delete(g.adj, id)
	for _, m := range g.adj {
		delete(m, id)
	}
	kept := g.edges[:0]
	g.edgeIdx = map[edgeKey]int{}
	for _, e := range g.edges {
		if e.Source == id || e.Target == id {
			continue
		}
		kept = append(kept, e)
		g.edgeIdx[g.canonicalKey(e.Source, e.Target)] = len(kept) - 1
	}
	g.edges = kept
}

// ── node-link JSON I/O ─────────────────────────────────────────────────────

// jsonShape mirrors NetworkX's node_link_data output. The "links" key
// is preserved for compatibility with existing graph.json files produced
// by the Python pipeline.
type jsonShape struct {
	Directed   bool             `json:"directed"`
	Multigraph bool             `json:"multigraph"`
	GraphAttrs map[string]any   `json:"graph"`
	Nodes      []map[string]any `json:"nodes"`
	Links      []map[string]any `json:"links"`
}

// MarshalJSON emits the node-link form using "links" (NetworkX <= 3.1 shape).
func (g *Graph) MarshalJSON() ([]byte, error) {
	shape := jsonShape{
		Directed:   g.Directed,
		Multigraph: g.Multigraph,
		GraphAttrs: g.GraphAttrs,
		Nodes:      make([]map[string]any, 0, g.NumNodes()),
		Links:      make([]map[string]any, 0, g.NumEdges()),
	}
	if shape.GraphAttrs == nil {
		shape.GraphAttrs = map[string]any{}
	}
	for _, n := range g.Nodes() {
		obj := map[string]any{"id": n.ID}
		for k, v := range n.Attrs {
			obj[k] = v
		}
		shape.Nodes = append(shape.Nodes, obj)
	}
	for _, e := range g.Edges() {
		obj := map[string]any{"source": e.Source, "target": e.Target}
		for k, v := range e.Attrs {
			obj[k] = v
		}
		shape.Links = append(shape.Links, obj)
	}
	return json.Marshal(shape)
}

// Unmarshal reads a node-link JSON blob into a new Graph. Accepts either
// "links" (NetworkX legacy) or "edges" (newer NetworkX).
func Unmarshal(data []byte) (*Graph, error) {
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("graph.Unmarshal: %w", err)
	}

	g := New(asBool(raw["directed"], false))
	g.Multigraph = asBool(raw["multigraph"], false)
	if attrs, ok := raw["graph"].(map[string]any); ok {
		g.GraphAttrs = attrs
	}

	nodes, _ := raw["nodes"].([]any)
	for _, n := range nodes {
		obj, ok := n.(map[string]any)
		if !ok {
			continue
		}
		idAny, ok := obj["id"]
		if !ok {
			continue
		}
		id, ok := idAny.(string)
		if !ok {
			continue
		}
		attrs := map[string]any{}
		for k, v := range obj {
			if k == "id" {
				continue
			}
			attrs[k] = v
		}
		g.AddNode(id, attrs)
	}

	edges, _ := raw["edges"].([]any)
	if edges == nil {
		edges, _ = raw["links"].([]any)
	}
	for _, e := range edges {
		obj, ok := e.(map[string]any)
		if !ok {
			continue
		}
		src, _ := obj["source"].(string)
		tgt, _ := obj["target"].(string)
		if src == "" || tgt == "" {
			continue
		}
		attrs := map[string]any{}
		for k, v := range obj {
			if k == "source" || k == "target" {
				continue
			}
			attrs[k] = v
		}
		g.AddEdge(src, tgt, attrs)
	}

	return g, nil
}

func asBool(v any, def bool) bool {
	if b, ok := v.(bool); ok {
		return b
	}
	return def
}
