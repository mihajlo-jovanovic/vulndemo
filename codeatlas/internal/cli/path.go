package cli

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/mihajlo-jovanovic/codeatlas/internal/graph"
	"github.com/mihajlo-jovanovic/codeatlas/internal/query"
)

// DefaultMaxHops is the spec-mandated default for `--max-hops`.
const DefaultMaxHops = 8

// Path implements the `codeatlas path` rendering contract (spec §9).
//
// Returns one of four formats:
//
//   - "No node matching '<src>' found." or for the target.
//   - "No path found between '<srcLabel>' and '<tgtLabel>'." when the
//     scored endpoints have no path between them.
//   - "Path exceeds max_hops=<N> (<hops> hops found)." when the shortest
//     path is longer than maxHops.
//   - "Shortest path (<hops> hops):\n  <labelA> --<rel> [<conf>]--> <labelB> ..."
//     for the success case. Confidence block is omitted when empty.
//
// Tokenization for ScoreNodes mirrors the Python CLI: lowercase whitespace
// split, no length filter — diacritic stripping happens inside ScoreNodes.
func Path(g *graph.Graph, sourceLabel, targetLabel string, maxHops int) string {
	srcScored := query.ScoreNodes(g, lowerSplit(sourceLabel))
	if len(srcScored) == 0 {
		return fmt.Sprintf("No node matching '%s' found.", sourceLabel)
	}
	tgtScored := query.ScoreNodes(g, lowerSplit(targetLabel))
	if len(tgtScored) == 0 {
		return fmt.Sprintf("No node matching '%s' found.", targetLabel)
	}

	srcID, tgtID := srcScored[0].NodeID, tgtScored[0].NodeID
	srcNode, _ := g.GetNode(srcID)
	tgtNode, _ := g.GetNode(tgtID)
	srcDispLabel := nodeLabel(srcNode, srcID)
	tgtDispLabel := nodeLabel(tgtNode, tgtID)

	pathNodes, err := query.ShortestPath(g, srcID, tgtID)
	if err != nil {
		return fmt.Sprintf("No path found between '%s' and '%s'.", srcDispLabel, tgtDispLabel)
	}
	hops := len(pathNodes) - 1
	if hops > maxHops {
		return fmt.Sprintf("Path exceeds max_hops=%d (%d hops found).", maxHops, hops)
	}

	var b strings.Builder
	fmt.Fprintf(&b, "Shortest path (%d hops):\n  ", hops)
	for i := 0; i < len(pathNodes)-1; i++ {
		u, v := pathNodes[i], pathNodes[i+1]
		uNode, _ := g.GetNode(u)
		vNode, _ := g.GetNode(v)
		edge, _ := g.EdgeBetween(u, v)
		rel := edgeStringAttr(edge, "relation")
		conf := edgeStringAttr(edge, "confidence")
		confBlock := ""
		if conf != "" {
			confBlock = " [" + conf + "]"
		}
		if i == 0 {
			b.WriteString(nodeLabel(uNode, u))
		}
		fmt.Fprintf(&b, " --%s%s--> %s", rel, confBlock, nodeLabel(vNode, v))
	}
	return b.String()
}

// lowerSplit tokenizes a label or query string by whitespace and lowercases
// each token. Empty result is allowed — caller handles "no match".
func lowerSplit(s string) []string {
	fields := strings.Fields(s)
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		out = append(out, strings.ToLower(f))
	}
	return out
}

// RunPathFromArgs is the cmd/codeatlas entry point for `codeatlas path`.
// Returns the exit code; writes textual results to stdout and load errors
// to stderr.
func RunPathFromArgs(args []string, stdout, stderr io.Writer) int {
	if len(args) < 2 {
		return usageErr(stderr, `Usage: codeatlas path "<source>" "<target>" [--graph PATH] [--max-hops N]`)
	}
	source := args[0]
	target := args[1]
	rest := args[2:]
	graphPath := ""
	maxHops := DefaultMaxHops
	for i := 0; i < len(rest); i++ {
		switch rest[i] {
		case "--graph":
			if i+1 >= len(rest) {
				return usageErr(stderr, "error: --graph requires a path argument")
			}
			graphPath = rest[i+1]
			i++
		case "--max-hops":
			if i+1 >= len(rest) {
				return usageErr(stderr, "error: --max-hops requires an integer argument")
			}
			n, err := strconv.Atoi(rest[i+1])
			if err != nil {
				fmt.Fprintln(stderr, "error: --max-hops must be an integer")
				return 1
			}
			maxHops = n
			i++
		}
	}
	g := loadOrDie(stderr, graphPath)
	if g == nil {
		return 1
	}
	fmt.Fprintln(stdout, Path(g, source, target, maxHops))
	return 0
}

