package cli

import (
	"github.com/mihajlo-jovanovic/codeatlas/internal/build"
	"github.com/mihajlo-jovanovic/codeatlas/internal/extract"
	"github.com/mihajlo-jovanovic/codeatlas/internal/graph"
)

// buildFromExtraction assembles a graph directly from a typed *extract.Result,
// skipping the JSON Marshal/Unmarshal round-trip that build.BuildFromJSON
// requires. It mirrors BuildFromJSON's behavior for the fresh-extraction
// path: same node attrs, same edge attrs (including the _src/_tgt
// back-pointers), same NormalizeID endpoint repair, same dangling-edge drop.
//
// It lives here (not in package build) because internal/extract already
// imports internal/build for MakeID; the reverse direction would create an
// import cycle. Cache-replay still goes through build.BuildFromJSON.
//
// validate.Validate is deliberately NOT run on the typed path — the
// extract.Node and extract.Edge struct shapes already enforce the required
// fields, so the validator's existence checks would never fire.
func buildFromExtraction(r *extract.Result, directed bool) *graph.Graph {
	g := graph.New(directed)

	for i := range r.Nodes {
		n := &r.Nodes[i]
		attrs := map[string]any{
			"label":           n.Label,
			"file_type":       n.FileType,
			"source_file":     n.SourceFile,
			"source_location": n.SourceLocation,
		}
		g.AddNode(n.ID, attrs)
	}

	normToID := make(map[string]string, len(r.Nodes))
	for i := range r.Nodes {
		normToID[build.NormalizeID(r.Nodes[i].ID)] = r.Nodes[i].ID
	}

	for i := range r.Edges {
		e := &r.Edges[i]
		src, tgt := e.Source, e.Target
		if !g.HasNode(src) {
			if remapped, ok := normToID[build.NormalizeID(src)]; ok {
				src = remapped
			}
		}
		if !g.HasNode(tgt) {
			if remapped, ok := normToID[build.NormalizeID(tgt)]; ok {
				tgt = remapped
			}
		}
		if !g.HasNode(src) || !g.HasNode(tgt) {
			continue
		}
		attrs := map[string]any{
			"relation":        e.Relation,
			"confidence":      e.Confidence,
			"source_file":     e.SourceFile,
			"source_location": e.SourceLocation,
			"weight":          e.Weight,
			"_src":            src,
			"_tgt":            tgt,
		}
		if e.ConfidenceScore != "" {
			attrs["confidence_score"] = e.ConfidenceScore
		}
		g.AddEdge(src, tgt, attrs)
	}

	return g
}
