package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/mihajlo-jovanovic/codeatlas/internal/graph"
	"github.com/mihajlo-jovanovic/codeatlas/internal/query"
)

// Neighbors implements the `codeatlas neighbors` rendering contract (spec §9).
//
// FindNode returns IDs sorted alphabetically; we take the first match.
// If relationFilter is non-empty, only edges whose relation contains the
// filter (case-insensitive substring) are listed.
//
// On no match: "No node matching '<label>' found.".
//
// On success:
//
//	Neighbors of <label>:
//	  --> <neighbor_label> [<relation>] [<confidence>]
//	  --> ...
func Neighbors(g *graph.Graph, label, relationFilter string) string {
	matches := query.FindNode(g, label)
	if len(matches) == 0 {
		return fmt.Sprintf("No node matching '%s' found.", label)
	}
	nid := matches[0]
	node, _ := g.GetNode(nid)
	dispLabel := nodeLabel(node, nid)

	filter := strings.ToLower(relationFilter)
	var lines []string
	lines = append(lines, fmt.Sprintf("Neighbors of %s:", dispLabel))
	for _, nb := range g.Neighbors(nid) {
		edge, ok := g.EdgeBetween(nid, nb)
		if !ok {
			continue
		}
		rel := edgeStringAttr(edge, "relation")
		if filter != "" && !strings.Contains(strings.ToLower(rel), filter) {
			continue
		}
		conf := edgeStringAttr(edge, "confidence")
		nbNode, _ := g.GetNode(nb)
		lines = append(lines, fmt.Sprintf(
			"  --> %s [%s] [%s]",
			nodeLabel(nbNode, nb), rel, conf,
		))
	}
	return strings.Join(lines, "\n")
}

// RunNeighborsFromArgs is the cmd/codeatlas entry point for `codeatlas neighbors`.
func RunNeighborsFromArgs(args []string, stdout, stderr io.Writer) int {
	if len(args) < 1 {
		return usageErr(stderr, `Usage: codeatlas neighbors "<label>" [--graph PATH] [--relation FILTER]`)
	}
	label := args[0]
	rest := args[1:]
	graphPath := ""
	relationFilter := ""
	for i := 0; i < len(rest); i++ {
		switch rest[i] {
		case "--graph":
			if i+1 >= len(rest) {
				return usageErr(stderr, "error: --graph requires a path argument")
			}
			graphPath = rest[i+1]
			i++
		case "--relation":
			if i+1 >= len(rest) {
				return usageErr(stderr, "error: --relation requires a filter string")
			}
			relationFilter = rest[i+1]
			i++
		}
	}
	g := loadOrDie(stderr, graphPath)
	if g == nil {
		return 1
	}
	fmt.Fprintln(stdout, Neighbors(g, label, relationFilter))
	return 0
}
