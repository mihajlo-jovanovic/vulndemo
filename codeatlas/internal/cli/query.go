package cli

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/mihajlo-jovanovic/codeatlas/internal/graph"
	"github.com/mihajlo-jovanovic/codeatlas/internal/query"
)

// Spec-mandated defaults and clamps for `codeatlas query`.
const (
	DefaultQueryDepth  = 3
	MaxQueryDepth      = 6
	DefaultQueryBudget = 2000
	QueryStartTopN     = 3
)

// Query implements the `codeatlas query` rendering contract (spec §9).
//
// Tokenization: lowercase, whitespace split, drop tokens of length ≤ 2.
// ScoreNodes; take top-3 IDs as start nodes.
//
// On no match: "No matching nodes found."
//
// On match: BFS (default) or DFS at the supplied depth (clamped to
// [0, MaxQueryDepth]) with budget clamped to ≥ 0, then:
//
//	Traversal: <BFS|DFS> depth=<d> | Start: ['L1', 'L2', 'L3'] | <N> nodes found
//
//	<SubgraphToText output>
func Query(g *graph.Graph, question string, dfs bool, depth, budget int) string {
	if depth < 0 {
		depth = 0
	}
	if depth > MaxQueryDepth {
		depth = MaxQueryDepth
	}
	if budget < 0 {
		budget = 0
	}

	terms := tokenizeQuestion(question)
	scored := query.ScoreNodes(g, terms)
	if len(scored) == 0 {
		return "No matching nodes found."
	}

	startNodes := make([]string, 0, QueryStartTopN)
	for i := 0; i < len(scored) && i < QueryStartTopN; i++ {
		startNodes = append(startNodes, scored[i].NodeID)
	}

	var visited map[string]struct{}
	var edges []query.EdgeRef
	mode := "BFS"
	if dfs {
		mode = "DFS"
		visited, edges = query.DFS(g, startNodes, depth)
	} else {
		visited, edges = query.BFS(g, startNodes, depth)
	}

	startLabels := make([]string, 0, len(startNodes))
	for _, id := range startNodes {
		n, _ := g.GetNode(id)
		startLabels = append(startLabels, nodeLabel(n, id))
	}

	header := fmt.Sprintf(
		"Traversal: %s depth=%d | Start: %s | %d nodes found",
		mode, depth, formatPyList(startLabels), len(visited),
	)
	body := query.SubgraphToText(g, visited, edges, budget)
	if body == "" {
		return header
	}
	return header + "\n\n" + body
}

// tokenizeQuestion mirrors the Python CLI: lowercase, split on whitespace,
// drop tokens of length ≤ 2.
func tokenizeQuestion(q string) []string {
	fields := strings.Fields(q)
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		if len(f) <= 2 {
			continue
		}
		out = append(out, strings.ToLower(f))
	}
	return out
}

// formatPyList renders a string slice in Python's list-of-strings repr
// (`['a', 'b', 'c']`) so the header's Start clause is byte-identical to
// what the Python CLI prints.
func formatPyList(xs []string) string {
	if len(xs) == 0 {
		return "[]"
	}
	// Stable copy — caller passes start node order, preserved.
	items := append([]string(nil), xs...)
	for i, s := range items {
		items[i] = "'" + strings.ReplaceAll(s, "'", "\\'") + "'"
	}
	return "[" + strings.Join(items, ", ") + "]"
}

// RunQueryFromArgs is the cmd/codeatlas entry point for `codeatlas query`.
func RunQueryFromArgs(args []string, stdout, stderr io.Writer) int {
	if len(args) < 1 {
		return usageErr(stderr, `Usage: codeatlas query "<question>" [--graph PATH] [--dfs] [--depth N] [--budget T]`)
	}
	question := args[0]
	rest := args[1:]
	graphPath := ""
	dfs := false
	depth := DefaultQueryDepth
	budget := DefaultQueryBudget
	for i := 0; i < len(rest); i++ {
		switch rest[i] {
		case "--dfs":
			dfs = true
		case "--graph":
			if i+1 >= len(rest) {
				return usageErr(stderr, "error: --graph requires a path argument")
			}
			graphPath = rest[i+1]
			i++
		case "--depth":
			if i+1 >= len(rest) {
				return usageErr(stderr, "error: --depth requires an integer argument")
			}
			n, err := strconv.Atoi(rest[i+1])
			if err != nil {
				fmt.Fprintln(stderr, "error: --depth must be an integer")
				return 1
			}
			depth = n
			i++
		case "--budget":
			if i+1 >= len(rest) {
				return usageErr(stderr, "error: --budget requires an integer argument")
			}
			n, err := strconv.Atoi(rest[i+1])
			if err != nil {
				fmt.Fprintln(stderr, "error: --budget must be an integer")
				return 1
			}
			budget = n
			i++
		}
	}
	g := loadOrDie(stderr, graphPath)
	if g == nil {
		return 1
	}
	fmt.Fprintln(stdout, Query(g, question, dfs, depth, budget))
	return 0
}

