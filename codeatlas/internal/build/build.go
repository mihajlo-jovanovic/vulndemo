// Package build implements the extraction → graph assembly described in
// PORTING_IMPLEMENTATION_SPEC.md section 7.
//
// The package is intentionally pure: it consumes JSON-shaped extraction
// dicts (produced by extract or replayed from cache) and returns
// in-memory graphs from the internal/graph package. No file I/O happens
// here except in BuildMerge, which optionally reads an existing graph file
// to merge against; writing is always the caller's job.
package build

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/mihajlo-jovanovic/codeatlas/internal/graph"
	"github.com/mihajlo-jovanovic/codeatlas/internal/validate"
)

// ── ID helpers ─────────────────────────────────────────────────────────────

var nonAlnum = regexp.MustCompile(`[^a-zA-Z0-9]+`)

// MakeID joins parts with "_" after stripping leading/trailing "_." from each,
// collapses non-alphanumeric runs to "_", trims surrounding "_", and
// lowercases. Empty parts are dropped.
func MakeID(parts ...string) string {
	pieces := make([]string, 0, len(parts))
	for _, p := range parts {
		if p == "" {
			continue
		}
		pieces = append(pieces, strings.Trim(p, "_."))
	}
	combined := strings.Join(pieces, "_")
	cleaned := nonAlnum.ReplaceAllString(combined, "_")
	return strings.ToLower(strings.Trim(cleaned, "_"))
}

// NormalizeID applies MakeID's tail logic to a single string. Used to
// reconcile edge endpoints whose IDs differ only in punctuation/casing.
func NormalizeID(s string) string {
	cleaned := nonAlnum.ReplaceAllString(s, "_")
	return strings.ToLower(strings.Trim(cleaned, "_"))
}

// ── BuildFromJSON ──────────────────────────────────────────────────────────

// BuildFromJSON assembles a single extraction dict into a graph.
//
// directed=false (default) produces an undirected simple graph for backward
// compatibility with the existing graph.json files. _src/_tgt attributes are
// always injected on edges so callers can recover the original direction.
//
// Edges referencing unknown node IDs are dropped silently (expected for
// stdlib/external imports). Other validation errors emit a stderr warning
// but do not abort.
func BuildFromJSON(extraction map[string]any, directed bool) *graph.Graph {
	// Normalize: links → edges alias.
	if _, hasEdges := extraction["edges"]; !hasEdges {
		if links, hasLinks := extraction["links"]; hasLinks {
			extraction = copyMap(extraction)
			extraction["edges"] = links
		}
	}

	// Repair legacy nodes with "source" instead of "source_file".
	repairLegacyNodeSourceField(extraction)

	// Validate; filter expected dangling-edge errors before warning.
	errs := validate.Validate(extraction)
	realErrs := make([]string, 0, len(errs))
	for _, e := range errs {
		if !strings.Contains(e, "does not match any node id") {
			realErrs = append(realErrs, e)
		}
	}
	if len(realErrs) > 0 {
		fmt.Fprintf(os.Stderr,
			"[codeatlas] Extraction warning (%d issues): %s\n",
			len(realErrs), realErrs[0])
	}

	g := graph.New(directed)

	nodes, _ := extraction["nodes"].([]any)
	for _, raw := range nodes {
		node, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		id, ok := node["id"].(string)
		if !ok {
			continue
		}
		attrs := map[string]any{}
		for k, v := range node {
			if k == "id" {
				continue
			}
			attrs[k] = v
		}
		g.AddNode(id, attrs)
	}

	// Build a NormalizeID(id) -> id index for lossy ID matching.
	normToID := make(map[string]string, g.NumNodes())
	for _, n := range g.Nodes() {
		normToID[NormalizeID(n.ID)] = n.ID
	}

	edges, _ := extraction["edges"].([]any)
	for _, raw := range edges {
		edge, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		// Accept from/to as aliases for source/target.
		src, _ := edge["source"].(string)
		if src == "" {
			src, _ = edge["from"].(string)
		}
		tgt, _ := edge["target"].(string)
		if tgt == "" {
			tgt, _ = edge["to"].(string)
		}
		if src == "" || tgt == "" {
			continue
		}
		if !g.HasNode(src) {
			if remapped, ok := normToID[NormalizeID(src)]; ok {
				src = remapped
			}
		}
		if !g.HasNode(tgt) {
			if remapped, ok := normToID[NormalizeID(tgt)]; ok {
				tgt = remapped
			}
		}
		if !g.HasNode(src) || !g.HasNode(tgt) {
			continue
		}
		attrs := map[string]any{}
		for k, v := range edge {
			if k == "source" || k == "target" || k == "from" || k == "to" {
				continue
			}
			attrs[k] = v
		}
		attrs["_src"] = src
		attrs["_tgt"] = tgt
		g.AddEdge(src, tgt, attrs)
	}

	if hyperedges, ok := extraction["hyperedges"]; ok {
		if list, ok := hyperedges.([]any); ok && len(list) > 0 {
			g.GraphAttrs["hyperedges"] = hyperedges
		}
	}

	return g
}

// repairLegacyNodeSourceField renames "source" → "source_file" in-place on
// any node that has the legacy field, mirroring Python's #479 fix. Mutates
// the input slice. Emits one stderr warning per affected node.
func repairLegacyNodeSourceField(extraction map[string]any) {
	nodes, _ := extraction["nodes"].([]any)
	if len(nodes) == 0 {
		return
	}
	edges, _ := extraction["edges"].([]any)
	for _, raw := range nodes {
		node, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if _, hasSource := node["source"]; !hasSource {
			continue
		}
		if _, hasSourceFile := node["source_file"]; hasSourceFile {
			continue
		}
		nodeID, _ := node["id"].(string)
		affected := 0
		for _, e := range edges {
			edge, ok := e.(map[string]any)
			if !ok {
				continue
			}
			if s, _ := edge["source"].(string); s == nodeID {
				affected++
				continue
			}
			if t, _ := edge["target"].(string); t == nodeID {
				affected++
			}
		}
		fmt.Fprintf(os.Stderr,
			"[codeatlas] WARNING: node '%s' uses field 'source' instead of "+
				"'source_file' — %d edge(s) may be misrouted. "+
				"Rename the field to 'source_file' to silence this warning.\n",
			nodeID, affected)
		node["source_file"] = node["source"]
		delete(node, "source")
	}
}

// ── Build (multi-extraction) ───────────────────────────────────────────────

// Build merges multiple extraction dicts into one graph. Later extractions'
// node attributes overwrite earlier ones (NetworkX add_node semantics).
// Convention: AST results first, semantic results second.
func Build(extractions []map[string]any, directed bool) *graph.Graph {
	combined := map[string]any{
		"nodes":         []any{},
		"edges":         []any{},
		"hyperedges":    []any{},
		"input_tokens":  0,
		"output_tokens": 0,
	}
	for _, ext := range extractions {
		if nodes, ok := ext["nodes"].([]any); ok {
			combined["nodes"] = append(combined["nodes"].([]any), nodes...)
		}
		if edges, ok := ext["edges"].([]any); ok {
			combined["edges"] = append(combined["edges"].([]any), edges...)
		} else if links, ok := ext["links"].([]any); ok {
			combined["edges"] = append(combined["edges"].([]any), links...)
		}
		if hyper, ok := ext["hyperedges"].([]any); ok {
			combined["hyperedges"] = append(combined["hyperedges"].([]any), hyper...)
		}
	}
	return BuildFromJSON(combined, directed)
}

// ── DeduplicateByLabel ─────────────────────────────────────────────────────

var (
	chunkSuffix     = regexp.MustCompile(`_c\d+$`)
	nonLabelKeyChar = regexp.MustCompile(`[^a-z0-9 ]`)
)

func normLabel(label string) string {
	cleaned := nonLabelKeyChar.ReplaceAllString(strings.ToLower(label), "")
	return strings.TrimSpace(cleaned)
}

// DeduplicateByLabel collapses nodes sharing a normalized label.
//
//   - Empty key (label/id collapses to "") → node is left in the output
//     unchanged, no remap performed.
//   - Two nodes with the same key: prefer the one without a `_c\d+$` chunk
//     suffix; otherwise the shorter ID; otherwise the first occurrence wins.
//   - Edges' source/target are rewritten through the remap; edges that become
//     self-loops are dropped.
//   - Survivor order matches Python's `dict.values()`: a node keeps the slot
//     of the first time its key was seen, even when it later wins and replaces
//     the canonical entry.
//
// Emits one stderr line if any remapping occurred.
func DeduplicateByLabel(nodes []map[string]any, edges []map[string]any) ([]map[string]any, []map[string]any) {
	// Preserve insertion order of canonical keys (mirrors Python dict).
	keyOrder := []string{}
	canonical := map[string]map[string]any{}
	remap := map[string]string{}
	skipped := []map[string]any{} // nodes with empty key — passed through unchanged

	for _, node := range nodes {
		label, _ := node["label"].(string)
		if label == "" {
			label, _ = node["id"].(string)
		}
		key := normLabel(label)
		if key == "" {
			skipped = append(skipped, node)
			continue
		}
		existing, present := canonical[key]
		if !present {
			canonical[key] = node
			keyOrder = append(keyOrder, key)
			continue
		}

		nodeID, _ := node["id"].(string)
		existingID, _ := existing["id"].(string)
		nodeHasSuffix := chunkSuffix.MatchString(nodeID)
		existingHasSuffix := chunkSuffix.MatchString(existingID)

		switch {
		case nodeHasSuffix && !existingHasSuffix:
			remap[nodeID] = existingID
		case existingHasSuffix && !nodeHasSuffix:
			remap[existingID] = nodeID
			canonical[key] = node
		case len(nodeID) < len(existingID):
			remap[existingID] = nodeID
			canonical[key] = node
		default:
			remap[nodeID] = existingID
		}
	}

	if len(remap) == 0 {
		return nodes, edges
	}

	fmt.Fprintf(os.Stderr, "[codeatlas] Deduplicated %d duplicate node(s) by label.\n", len(remap))

	dedupedNodes := make([]map[string]any, 0, len(keyOrder)+len(skipped))
	for _, key := range keyOrder {
		dedupedNodes = append(dedupedNodes, canonical[key])
	}
	dedupedNodes = append(dedupedNodes, skipped...)

	dedupedEdges := make([]map[string]any, 0, len(edges))
	for _, edge := range edges {
		copy := copyMap(edge)
		if src, ok := copy["source"].(string); ok {
			if to, ok := remap[src]; ok {
				copy["source"] = to
			}
		}
		if tgt, ok := copy["target"].(string); ok {
			if to, ok := remap[tgt]; ok {
				copy["target"] = to
			}
		}
		s, _ := copy["source"].(string)
		t, _ := copy["target"].(string)
		if s == t {
			continue
		}
		dedupedEdges = append(dedupedEdges, copy)
	}
	return dedupedNodes, dedupedEdges
}

// ── BuildMerge ─────────────────────────────────────────────────────────────

// BuildMerge loads an existing graph file (if any), merges newChunks into it,
// optionally prunes nodes whose source_file appears in pruneSources, and
// returns the merged graph. Never writes the file — the caller owns
// serialization.
//
// Shrink guard: if an existing graph was loaded and the merged result has
// fewer nodes than the existing file, returns a non-nil error and the (still
// merged but rejected) graph for inspection. Pass pruneSources explicitly to
// signal an intentional shrink.
func BuildMerge(newChunks []map[string]any, graphPath string, pruneSources []string, directed bool) (*graph.Graph, error) {
	var existingNodeCount int
	chunks := make([]map[string]any, 0, len(newChunks)+1)

	if _, err := os.Stat(graphPath); err == nil {
		data, err := os.ReadFile(graphPath)
		if err != nil {
			return nil, fmt.Errorf("build_merge: read %s: %w", graphPath, err)
		}
		existing, err := graph.Unmarshal(data)
		if err != nil {
			return nil, fmt.Errorf("build_merge: parse %s: %w", graphPath, err)
		}
		existingNodeCount = existing.NumNodes()

		nodesList := make([]any, 0, existing.NumNodes())
		for _, n := range existing.Nodes() {
			obj := map[string]any{"id": n.ID}
			for k, v := range n.Attrs {
				obj[k] = v
			}
			nodesList = append(nodesList, obj)
		}
		edgesList := make([]any, 0, existing.NumEdges())
		for _, e := range existing.Edges() {
			obj := map[string]any{"source": e.Source, "target": e.Target}
			for k, v := range e.Attrs {
				obj[k] = v
			}
			edgesList = append(edgesList, obj)
		}
		chunks = append(chunks, map[string]any{"nodes": nodesList, "edges": edgesList})
	}

	chunks = append(chunks, newChunks...)
	g := Build(chunks, directed)

	if len(pruneSources) > 0 {
		pruneSet := map[string]struct{}{}
		for _, s := range pruneSources {
			pruneSet[s] = struct{}{}
		}
		toRemove := []string{}
		for _, n := range g.Nodes() {
			if sf, ok := n.Attrs["source_file"].(string); ok {
				if _, prune := pruneSet[sf]; prune {
					toRemove = append(toRemove, n.ID)
				}
			}
		}
		for _, id := range toRemove {
			g.RemoveNode(id)
		}
		if len(toRemove) > 0 {
			fmt.Fprintf(os.Stderr, "[codeatlas] Pruned %d node(s) from deleted sources.\n", len(toRemove))
		}
	}

	if existingNodeCount > 0 && g.NumNodes() < existingNodeCount {
		return g, fmt.Errorf(
			"codeatlas: build_merge would shrink graph from %d → %d nodes. "+
				"Pass prune_sources explicitly if you intend to remove nodes.",
			existingNodeCount, g.NumNodes())
	}

	return g, nil
}

// ── helpers ────────────────────────────────────────────────────────────────

func copyMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// MarshalIndentJSON is a small re-export so tests can write canonical
// extraction blobs without pulling encoding/json themselves.
func MarshalIndentJSON(v any) ([]byte, error) {
	return json.MarshalIndent(v, "", "  ")
}
