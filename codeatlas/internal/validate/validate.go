// Package validate implements the extraction-schema validator described in
// PORTING_IMPLEMENTATION_SPEC.md section 3.
package validate

import (
	"fmt"
	"sort"
	"strings"
)

var (
	validFileTypes = map[string]bool{
		"code": true, "document": true, "paper": true, "image": true, "rationale": true, "concept": true,
	}
	validConfidences = map[string]bool{
		"EXTRACTED": true, "INFERRED": true, "AMBIGUOUS": true,
	}
	requiredNodeFields = []string{"id", "label", "file_type", "source_file"}
	requiredEdgeFields = []string{"source", "target", "relation", "confidence", "source_file"}
)

// Validate returns the list of error strings for an extraction dict.
// Empty list ⇒ valid. Order is deterministic: node errors before edge errors,
// in input order; field errors within an object follow the spec's REQUIRED_*_FIELDS order.
func Validate(extraction any) []string {
	m, ok := extraction.(map[string]any)
	if !ok {
		return []string{"Extraction must be a JSON object"}
	}

	errs := []string{}

	// Nodes
	nodesAny, hasNodes := m["nodes"]
	if !hasNodes {
		errs = append(errs, "Missing required key 'nodes'")
	} else {
		nodes, ok := nodesAny.([]any)
		if !ok {
			errs = append(errs, "'nodes' must be a list")
		} else {
			for i, raw := range nodes {
				node, ok := raw.(map[string]any)
				if !ok {
					errs = append(errs, fmt.Sprintf("Node %d must be an object", i))
					continue
				}
				idRepr := nodeIDRepr(node)
				for _, field := range requiredNodeFields {
					if _, present := node[field]; !present {
						errs = append(errs, fmt.Sprintf("Node %d (id=%s) missing required field '%s'", i, idRepr, field))
					}
				}
				if ft, ok := node["file_type"].(string); ok {
					if !validFileTypes[ft] {
						errs = append(errs, fmt.Sprintf("Node %d (id=%s) has invalid file_type '%s' - must be one of %s", i, idRepr, ft, sortedKeys(validFileTypes)))
					}
				}
			}
		}
	}

	// Edges (accept legacy "links" alias)
	edgesAny, hasEdges := m["edges"]
	if !hasEdges {
		edgesAny, hasEdges = m["links"]
	}
	if !hasEdges {
		errs = append(errs, "Missing required key 'edges'")
	} else {
		edges, ok := edgesAny.([]any)
		if !ok {
			errs = append(errs, "'edges' must be a list")
		} else {
			nodeIDs := collectNodeIDs(m)
			for i, raw := range edges {
				edge, ok := raw.(map[string]any)
				if !ok {
					errs = append(errs, fmt.Sprintf("Edge %d must be an object", i))
					continue
				}
				for _, field := range requiredEdgeFields {
					if _, present := edge[field]; !present {
						errs = append(errs, fmt.Sprintf("Edge %d missing required field '%s'", i, field))
					}
				}
				if conf, ok := edge["confidence"].(string); ok {
					if !validConfidences[conf] {
						errs = append(errs, fmt.Sprintf("Edge %d has invalid confidence '%s' - must be one of %s", i, conf, sortedKeys(validConfidences)))
					}
				}
				if src, ok := edge["source"].(string); ok && len(nodeIDs) > 0 {
					if _, present := nodeIDs[src]; !present {
						errs = append(errs, fmt.Sprintf("Edge %d source '%s' does not match any node id", i, src))
					}
				}
				if tgt, ok := edge["target"].(string); ok && len(nodeIDs) > 0 {
					if _, present := nodeIDs[tgt]; !present {
						errs = append(errs, fmt.Sprintf("Edge %d target '%s' does not match any node id", i, tgt))
					}
				}
			}
		}
	}

	return errs
}

// AssertValid panics with a formatted ValueError-style message if the
// extraction has any errors.
func AssertValid(extraction any) error {
	errs := Validate(extraction)
	if len(errs) == 0 {
		return nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Extraction JSON has %d error(s):", len(errs))
	for _, e := range errs {
		fmt.Fprintf(&b, "\n  • %s", e)
	}
	return fmt.Errorf("%s", b.String())
}

func nodeIDRepr(node map[string]any) string {
	if id, ok := node["id"]; ok {
		return fmt.Sprintf("'%v'", id)
	}
	return "'?'"
}

func collectNodeIDs(m map[string]any) map[string]struct{} {
	out := map[string]struct{}{}
	nodesAny, ok := m["nodes"]
	if !ok {
		return out
	}
	nodes, ok := nodesAny.([]any)
	if !ok {
		return out
	}
	for _, raw := range nodes {
		node, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if id, ok := node["id"].(string); ok {
			out[id] = struct{}{}
		}
	}
	return out
}

// sortedKeys returns "['a', 'b', ...]" — matches Python's f"{sorted(set)}" output.
func sortedKeys(m map[string]bool) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteByte('[')
	for i, k := range keys {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteByte('\'')
		b.WriteString(k)
		b.WriteByte('\'')
	}
	b.WriteByte(']')
	return b.String()
}
