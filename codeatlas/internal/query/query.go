// Package query implements the read-only traversal and rendering
// primitives described in PORTING_IMPLEMENTATION_SPEC.md section 8.
//
// All functions are pure: they take an in-memory *graph.Graph and the
// caller's input, and produce results without touching the filesystem,
// stdout/stderr, or graph mutation state.
package query

import (
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/mihajlo-jovanovic/codeatlas/internal/graph"
	"github.com/mihajlo-jovanovic/codeatlas/internal/security"
)

// ScoredNode pairs a relevance score with a node ID. Returned by ScoreNodes.
type ScoredNode struct {
	Score  float64
	NodeID string
}

// EdgeRef is a directed (source, target) pair used by traversal results.
// Direction is preserved as recorded by BFS/DFS; renderers may swap if
// needed.
type EdgeRef struct {
	Source string
	Target string
}

// ScoreNodes ranks nodes by how often each search term appears in their
// label or source_file.
//
//	score = sum( 1   for each term that's a substring of norm_label )
//	      + sum( 0.5 for each term that's a substring of lowercase(source_file) )
//
// Diacritics are stripped from both the search terms and the label
// (Python's `unicodedata.normalize("NFKD")` semantics) so "café" matches
// "cafe". Nodes with norm_label attribute use it directly; others have
// it computed on the fly.
//
// Result is sorted by score descending, with node ID ascending as the
// secondary tiebreak. Python's tiebreak is unspecified (relies on dict
// order); the spec calls for the secondary sort here for determinism.
func ScoreNodes(g *graph.Graph, terms []string) []ScoredNode {
	normTerms := make([]string, 0, len(terms))
	for _, t := range terms {
		normTerms = append(normTerms, strings.ToLower(stripDiacritics(t)))
	}

	out := []ScoredNode{}
	for _, n := range g.Nodes() {
		nl := nodeNormLabel(n)
		sf := strings.ToLower(stringAttr(n, "source_file"))
		score := 0.0
		for _, t := range normTerms {
			if t == "" {
				continue
			}
			if strings.Contains(nl, t) {
				score += 1.0
			}
			if strings.Contains(sf, t) {
				score += 0.5
			}
		}
		if score > 0 {
			out = append(out, ScoredNode{Score: score, NodeID: n.ID})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].NodeID < out[j].NodeID
	})
	return out
}

// BFS returns the set of visited node IDs and the (parent, neighbor) edge
// traversals collected over `depth` rounds of frontier expansion.
//
//   - Initial frontier = startNodes (already considered visited).
//   - For each round, every unvisited neighbor of every frontier node is
//     added to the next frontier and an EdgeRef recorded for the
//     traversal. A neighbor reached by multiple frontier nodes appears in
//     edges_seen for each, but is added to visited only once.
//
// Neighbors are iterated in sorted order (graph.Neighbors sorts) so output
// is deterministic across runs.
func BFS(g *graph.Graph, startNodes []string, depth int) (map[string]struct{}, []EdgeRef) {
	visited := map[string]struct{}{}
	for _, s := range startNodes {
		visited[s] = struct{}{}
	}
	frontier := append([]string(nil), startNodes...)
	edgesSeen := []EdgeRef{}

	for i := 0; i < depth; i++ {
		nextSet := map[string]struct{}{}
		var next []string
		for _, n := range frontier {
			for _, nb := range g.Neighbors(n) {
				if _, ok := visited[nb]; ok {
					continue
				}
				if _, dup := nextSet[nb]; !dup {
					nextSet[nb] = struct{}{}
					next = append(next, nb)
				}
				edgesSeen = append(edgesSeen, EdgeRef{Source: n, Target: nb})
			}
		}
		for _, nb := range next {
			visited[nb] = struct{}{}
		}
		frontier = next
		if len(frontier) == 0 {
			break
		}
	}
	return visited, edgesSeen
}

// DFS returns the visited set and traversal edges from a depth-bounded,
// stack-based traversal. Mirrors Python's `_dfs` exactly: starts with
// startNodes pushed in reverse (so the first start is processed first),
// pops, skips if visited or depth-bounded out, otherwise marks visited
// and pushes each unvisited neighbor with depth+1.
//
// Neighbors are iterated in reverse-sorted order on push, so the natural
// pop order matches alphabetical descent.
func DFS(g *graph.Graph, startNodes []string, depth int) (map[string]struct{}, []EdgeRef) {
	type item struct {
		id    string
		depth int
	}
	visited := map[string]struct{}{}
	edgesSeen := []EdgeRef{}
	stack := make([]item, 0, len(startNodes))
	for i := len(startNodes) - 1; i >= 0; i-- {
		stack = append(stack, item{id: startNodes[i], depth: 0})
	}
	for len(stack) > 0 {
		top := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if _, ok := visited[top.id]; ok {
			continue
		}
		if top.depth > depth {
			continue
		}
		visited[top.id] = struct{}{}
		neighbors := g.Neighbors(top.id)
		for i := len(neighbors) - 1; i >= 0; i-- {
			nb := neighbors[i]
			if _, ok := visited[nb]; ok {
				continue
			}
			stack = append(stack, item{id: nb, depth: top.depth + 1})
			edgesSeen = append(edgesSeen, EdgeRef{Source: top.id, Target: nb})
		}
	}
	return visited, edgesSeen
}

// ── Errors ─────────────────────────────────────────────────────────────────

// ErrNoPath is returned by ShortestPath when src and tgt aren't reachable.
type ErrNoPath struct{ Source, Target string }

func (e ErrNoPath) Error() string {
	return fmt.Sprintf("no path between %q and %q", e.Source, e.Target)
}

// ErrNodeNotFound is returned by ShortestPath when an endpoint is missing
// from the graph.
type ErrNodeNotFound struct{ Node string }

func (e ErrNodeNotFound) Error() string {
	return fmt.Sprintf("node not found: %q", e.Node)
}

// ShortestPath returns the unweighted shortest path from src to tgt as a
// list of node IDs (inclusive of both endpoints). hop count = len(path) - 1.
//
// Errors:
//   - ErrNodeNotFound if either endpoint is missing.
//   - ErrNoPath if no path exists.
func ShortestPath(g *graph.Graph, src, tgt string) ([]string, error) {
	if !g.HasNode(src) {
		return nil, ErrNodeNotFound{Node: src}
	}
	if !g.HasNode(tgt) {
		return nil, ErrNodeNotFound{Node: tgt}
	}
	if src == tgt {
		return []string{src}, nil
	}

	parent := map[string]string{src: ""}
	queue := []string{src}
	for len(queue) > 0 {
		n := queue[0]
		queue = queue[1:]
		for _, nb := range g.Neighbors(n) {
			if _, seen := parent[nb]; seen {
				continue
			}
			parent[nb] = n
			if nb == tgt {
				return reconstructPath(parent, src, tgt), nil
			}
			queue = append(queue, nb)
		}
	}
	return nil, ErrNoPath{Source: src, Target: tgt}
}

func reconstructPath(parent map[string]string, src, tgt string) []string {
	path := []string{}
	for cur := tgt; ; {
		path = append(path, cur)
		if cur == src {
			break
		}
		next, ok := parent[cur]
		if !ok || next == "" && cur != src {
			break
		}
		cur = next
	}
	for i, j := 0, len(path)-1; i < j; i, j = i+1, j-1 {
		path[i], path[j] = path[j], path[i]
	}
	return path
}

// FindNode returns all node IDs whose normalized label contains the
// search term, OR whose lowercased ID equals the term exactly.
//
// Term and labels are diacritic-stripped + lowercased. Nodes with a
// `norm_label` attribute use it directly; others have it computed.
//
// Result is sorted by ID for deterministic output.
func FindNode(g *graph.Graph, label string) []string {
	term := strings.ToLower(stripDiacritics(label))
	var matches []string
	for _, n := range g.Nodes() {
		nl := nodeNormLabel(n)
		if (term != "" && strings.Contains(nl, term)) || term == strings.ToLower(n.ID) {
			matches = append(matches, n.ID)
		}
	}
	sort.Strings(matches)
	return matches
}

// SubgraphToText renders the supplied node set + traversal edges into a
// readable text form for LLM consumption, capped at ~tokenBudget tokens
// (3 chars per token heuristic).
//
// Format:
//
//	NODE <label> [src=<source_file> loc=<source_location> community=<community>]
//	EDGE <label_u> --<relation> [<confidence>]--> <label_v>
//
// Nodes are emitted first, sorted by degree descending then ID ascending.
// Edges are emitted second, in the order supplied by the caller, but only
// when both endpoints are in the node set.
//
// If the joined output exceeds tokenBudget * 3 characters, it's cut at
// the budget at a rune boundary and a "... (truncated to ~N token budget)"
// footer is appended.
func SubgraphToText(g *graph.Graph, nodeSet map[string]struct{}, edges []EdgeRef, tokenBudget int) string {
	if tokenBudget < 0 {
		tokenBudget = 0
	}
	charBudget := tokenBudget * 3

	nodeIDs := make([]string, 0, len(nodeSet))
	for id := range nodeSet {
		nodeIDs = append(nodeIDs, id)
	}
	sort.SliceStable(nodeIDs, func(i, j int) bool {
		di, dj := g.Degree(nodeIDs[i]), g.Degree(nodeIDs[j])
		if di != dj {
			return di > dj
		}
		return nodeIDs[i] < nodeIDs[j]
	})

	var lines []string
	for _, id := range nodeIDs {
		n, ok := g.GetNode(id)
		if !ok {
			continue
		}
		label := stringAttr(n, "label")
		if label == "" {
			label = id
		}
		line := fmt.Sprintf(
			"NODE %s [src=%s loc=%s community=%s]",
			security.SanitizeLabel(label),
			stringAttr(n, "source_file"),
			stringAttr(n, "source_location"),
			stringAttr(n, "community"),
		)
		lines = append(lines, line)
	}
	for _, e := range edges {
		if _, ok := nodeSet[e.Source]; !ok {
			continue
		}
		if _, ok := nodeSet[e.Target]; !ok {
			continue
		}
		edge, ok := g.EdgeBetween(e.Source, e.Target)
		if !ok {
			continue
		}
		uNode, _ := g.GetNode(e.Source)
		vNode, _ := g.GetNode(e.Target)
		labU := stringAttr(uNode, "label")
		if labU == "" {
			labU = e.Source
		}
		labV := stringAttr(vNode, "label")
		if labV == "" {
			labV = e.Target
		}
		rel := edgeStringAttr(edge, "relation")
		conf := edgeStringAttr(edge, "confidence")
		lines = append(lines, fmt.Sprintf(
			"EDGE %s --%s [%s]--> %s",
			security.SanitizeLabel(labU), rel, conf, security.SanitizeLabel(labV),
		))
	}

	out := strings.Join(lines, "\n")
	if charBudget > 0 && len(out) > charBudget {
		// Truncate at a rune boundary so we don't slice in the middle of
		// a multi-byte sequence.
		cut := charBudget
		for cut > 0 && !utf8.RuneStart(out[cut]) {
			cut--
		}
		out = out[:cut] + fmt.Sprintf("\n... (truncated to ~%d token budget)", tokenBudget)
	}
	return out
}

// ── helpers ────────────────────────────────────────────────────────────────

// nodeNormLabel returns the precomputed `norm_label` attribute if the
// node has one and it's a non-empty string, otherwise computes the
// diacritic-stripped + lowercased label.
func nodeNormLabel(n *graph.Node) string {
	if n == nil {
		return ""
	}
	if v, ok := n.Attrs["norm_label"].(string); ok && v != "" {
		return v
	}
	label, _ := n.Attrs["label"].(string)
	return strings.ToLower(stripDiacritics(label))
}

func stringAttr(n *graph.Node, key string) string {
	if n == nil {
		return ""
	}
	v, _ := n.Attrs[key].(string)
	return v
}

func edgeStringAttr(e *graph.Edge, key string) string {
	if e == nil {
		return ""
	}
	v, _ := e.Attrs[key].(string)
	return v
}
