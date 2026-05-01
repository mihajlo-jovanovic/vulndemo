// Package canonical produces byte-stable JSON for golden-file diffs.
//
// The operations mirror scripts/normalize.py exactly so Go output and
// Python output (run through the same normalizer) compare identical:
//
//  1. Rename top-level "links" -> "edges".
//  2. Rewrite absolute paths anywhere in the tree to forward-slash paths
//     relative to the supplied root. Strings that aren't absolute paths
//     under the root are passed through (with backslashes converted to
//     forward slashes).
//  3. Optionally drop nodes whose file_type == "rationale" and any edges
//     touching them. The Go port skips rationale extraction by design;
//     goldens are produced with this drop applied.
//  4. For undirected graphs (top-level "directed": false), canonicalize
//     each edge's source/target to (min, max) alphabetically. Original
//     direction is preserved in _src/_tgt by build.
//  5. Sort nodes by id.
//  6. Sort edges by (source, target, relation, source_location).
//  7. Recursively sort keys within every JSON object.
//  8. Pretty-print with 2-space indent and a trailing newline.
package canonical

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

// Options controls the normalization behavior.
type Options struct {
	// Root, if non-empty, triggers absolute-path → root-relative rewriting.
	Root string
	// DropRationale removes nodes whose file_type == "rationale" and any
	// edges that touch them. Default behavior (matching the Python script).
	DropRationale bool
}

// Default returns Options that match scripts/normalize.py's defaults.
func Default(root string) Options {
	return Options{Root: root, DropRationale: true}
}

// Normalize takes an unmarshalled JSON value and returns the canonical JSON
// bytes (indented, trailing newline, sorted keys). The input is not mutated;
// a deep copy is produced internally.
//
// Callers that own freshly-decoded JSON should prefer NormalizeBytes, which
// skips the defensive clone.
func Normalize(data any, opts Options) ([]byte, error) {
	clone, err := deepClone(data)
	if err != nil {
		return nil, err
	}
	return normalizeInPlace(clone, opts)
}

// NormalizeBytes decodes the input JSON, applies the canonicalization
// pipeline in-place, and returns canonical bytes. The decoded tree is
// discarded after encoding, so no defensive clone is required.
func NormalizeBytes(data []byte, opts Options) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	// Preserve textual number form so Marshal of float64 vs int integers
	// (e.g. 1.0 vs 1) matches the producer's intent on round-trip.
	dec.UseNumber()
	var tree any
	if err := dec.Decode(&tree); err != nil {
		return nil, err
	}
	return normalizeInPlace(tree, opts)
}

// normalizeInPlace runs the canonicalization pipeline; it MAY mutate `tree`.
func normalizeInPlace(tree any, opts Options) ([]byte, error) {
	tree = relativize(tree, opts.Root)
	if obj, ok := tree.(map[string]any); ok {
		// links → edges
		if _, hasEdges := obj["edges"]; !hasEdges {
			if links, hasLinks := obj["links"]; hasLinks {
				obj["edges"] = links
				delete(obj, "links")
			}
		}
		if opts.DropRationale {
			dropRationale(obj)
		}
		undirected := false
		if d, ok := obj["directed"].(bool); ok {
			undirected = !d
		}
		if undirected {
			if edges, ok := obj["edges"].([]any); ok {
				canonicalizeEdges(edges)
			}
		}
		if nodes, ok := obj["nodes"].([]any); ok {
			obj["nodes"] = sortByID(nodes)
		}
		if edges, ok := obj["edges"].([]any); ok {
			obj["edges"] = sortEdges(edges)
		}
		sortDetectLists(obj)
	}
	sorted := sortKeys(tree)

	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(sorted); err != nil {
		return nil, err
	}
	// json.Encoder always appends "\n"; that matches normalize.py.
	return buf.Bytes(), nil
}

func deepClone(v any) (any, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	// Preserve textual number form (e.g. 1.0 vs 1) so callers passing values
	// originally decoded with UseNumber don't see their floats normalized
	// during the clone step.
	dec.UseNumber()
	var out any
	if err := dec.Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

// relativize walks the tree and rewrites any string value that resolves to a
// path under root into a forward-slash root-relative path. Non-paths are left
// alone (with backslashes converted for cross-platform stability).
func relativize(v any, root string) any {
	if root == "" {
		return v
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return v
	}
	if r, err := filepath.EvalSymlinks(absRoot); err == nil {
		absRoot = r
	}
	return relativizeRecurse(v, absRoot)
}

func relativizeRecurse(v any, absRoot string) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, vv := range x {
			out[k] = relativizeRecurse(vv, absRoot)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, vv := range x {
			out[i] = relativizeRecurse(vv, absRoot)
		}
		return out
	case string:
		return maybeRelativizeString(x, absRoot)
	default:
		return v
	}
}

func maybeRelativizeString(s, absRoot string) string {
	if s == "" {
		return s
	}
	if !strings.ContainsAny(s, "/\\") {
		return s
	}
	if !filepath.IsAbs(s) {
		return strings.ReplaceAll(s, "\\", "/")
	}
	abs := s
	if r, err := filepath.EvalSymlinks(abs); err == nil {
		abs = r
	}
	rel, err := filepath.Rel(absRoot, abs)
	if err != nil || strings.HasPrefix(rel, "..") {
		return strings.ReplaceAll(s, "\\", "/")
	}
	return strings.ReplaceAll(rel, "\\", "/")
}

func dropRationale(obj map[string]any) {
	nodes, ok := obj["nodes"].([]any)
	if !ok {
		return
	}
	rationale := map[string]struct{}{}
	for _, raw := range nodes {
		n, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		ft, _ := n["file_type"].(string)
		if ft != "rationale" {
			continue
		}
		if id, ok := n["id"].(string); ok {
			rationale[id] = struct{}{}
		}
	}
	if len(rationale) == 0 {
		return
	}
	keptNodes := make([]any, 0, len(nodes))
	for _, raw := range nodes {
		n, _ := raw.(map[string]any)
		id, _ := n["id"].(string)
		if _, drop := rationale[id]; drop {
			continue
		}
		keptNodes = append(keptNodes, raw)
	}
	obj["nodes"] = keptNodes
	if edges, ok := obj["edges"].([]any); ok {
		keptEdges := make([]any, 0, len(edges))
		for _, raw := range edges {
			e, _ := raw.(map[string]any)
			s, _ := e["source"].(string)
			t, _ := e["target"].(string)
			if _, drop := rationale[s]; drop {
				continue
			}
			if _, drop := rationale[t]; drop {
				continue
			}
			keptEdges = append(keptEdges, raw)
		}
		obj["edges"] = keptEdges
	}
}

// sortDetectLists alphabetizes the string lists in detect output (files.code,
// skipped_sensitive). Filesystem walk order differs between Python's os.walk
// and Go's filepath.WalkDir, so the order is normalized here instead of in
// the walker so both implementations produce identical goldens.
func sortDetectLists(obj map[string]any) {
	if files, ok := obj["files"].(map[string]any); ok {
		for bucket, raw := range files {
			list, ok := raw.([]any)
			if !ok {
				continue
			}
			if !allStrings(list) {
				continue
			}
			files[bucket] = sortStringList(list)
		}
	}
	if skipped, ok := obj["skipped_sensitive"].([]any); ok && allStrings(skipped) {
		obj["skipped_sensitive"] = sortStringList(skipped)
	}
}

func allStrings(list []any) bool {
	for _, v := range list {
		if _, ok := v.(string); !ok {
			return false
		}
	}
	return true
}

func sortStringList(list []any) []any {
	out := make([]string, len(list))
	for i, v := range list {
		out[i] = v.(string)
	}
	sort.Strings(out)
	res := make([]any, len(out))
	for i, s := range out {
		res[i] = s
	}
	return res
}

func canonicalizeEdges(edges []any) {
	for _, raw := range edges {
		e, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		s, sok := e["source"].(string)
		t, tok := e["target"].(string)
		if sok && tok && s > t {
			e["source"], e["target"] = t, s
		}
	}
}

func sortByID(nodes []any) []any {
	out := make([]any, len(nodes))
	copy(out, nodes)
	sort.SliceStable(out, func(i, j int) bool {
		return idStr(out[i]) < idStr(out[j])
	})
	return out
}

func idStr(n any) string {
	m, ok := n.(map[string]any)
	if !ok {
		return ""
	}
	id, _ := m["id"].(string)
	return id
}

func sortEdges(edges []any) []any {
	out := make([]any, len(edges))
	copy(out, edges)
	sort.SliceStable(out, func(i, j int) bool {
		return edgeKey(out[i]) < edgeKey(out[j])
	})
	return out
}

func edgeKey(e any) string {
	m, ok := e.(map[string]any)
	if !ok {
		return ""
	}
	src, _ := m["source"].(string)
	tgt, _ := m["target"].(string)
	rel, _ := m["relation"].(string)
	loc, _ := m["source_location"].(string)
	return fmt.Sprintf("%s\x00%s\x00%s\x00%s", src, tgt, rel, loc)
}

// sortKeys returns a deeply key-sorted view of v. The result uses
// orderedMap so json.Encode emits keys in our chosen order.
func sortKeys(v any) any {
	switch x := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		om := orderedMap{Keys: keys, Values: make(map[string]any, len(x))}
		for _, k := range keys {
			om.Values[k] = sortKeys(x[k])
		}
		return om
	case []any:
		out := make([]any, len(x))
		for i, vv := range x {
			out[i] = sortKeys(vv)
		}
		return out
	default:
		return v
	}
}

// orderedMap marshals to JSON with keys in the order of Keys.
type orderedMap struct {
	Keys   []string
	Values map[string]any
}

func (o orderedMap) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, k := range o.Keys {
		if i > 0 {
			buf.WriteByte(',')
		}
		kb, err := json.Marshal(k)
		if err != nil {
			return nil, err
		}
		buf.Write(kb)
		buf.WriteByte(':')
		vb, err := json.Marshal(o.Values[k])
		if err != nil {
			return nil, err
		}
		buf.Write(vb)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}
