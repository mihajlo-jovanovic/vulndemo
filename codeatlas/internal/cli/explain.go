package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/mihajlo-jovanovic/codeatlas/internal/graph"
	"github.com/mihajlo-jovanovic/codeatlas/internal/query"
)

// Explain implements the `codeatlas explain` rendering contract (spec §9).
//
// FindNode returns sorted IDs whose norm_label contains the term or whose
// lowercased ID equals the term. Take the first match. On miss:
//
//	No node matching '<label>' found.
//
// On hit:
//
//	Node: <label>
//	  ID:        <nid>
//	  Source:    <source_file> <source_location>
//	  Type:      <file_type>
//	  Community: <community or empty>
//	  Degree:    <int>
//
// The Source line trims trailing whitespace if either field is empty
// (matches Python's `.rstrip()`).
func Explain(g *graph.Graph, label string) string {
	matches := query.FindNode(g, label)
	if len(matches) == 0 {
		return fmt.Sprintf("No node matching '%s' found.", label)
	}
	nid := matches[0]
	node, _ := g.GetNode(nid)
	dispLabel := nodeLabel(node, nid)

	src := stringAttr(node, "source_file")
	loc := stringAttr(node, "source_location")
	srcLine := strings.TrimRight(fmt.Sprintf("%s %s", src, loc), " ")

	var b strings.Builder
	fmt.Fprintf(&b, "Node: %s\n", dispLabel)
	fmt.Fprintf(&b, "  ID:        %s\n", nid)
	fmt.Fprintf(&b, "  Source:    %s\n", srcLine)
	fmt.Fprintf(&b, "  Type:      %s\n", stringAttr(node, "file_type"))
	fmt.Fprintf(&b, "  Community: %s\n", communityAttr(node))
	fmt.Fprintf(&b, "  Degree:    %d", g.Degree(nid))
	return b.String()
}

// communityAttr renders the community attribute as the int that produced
// it, or empty string if missing/unset. JSON-decoded ints arrive as
// float64 or json.Number; both are normalized.
func communityAttr(n *graph.Node) string {
	if n == nil {
		return ""
	}
	v, ok := n.Attrs["community"]
	if !ok || v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	if i, ok := jsonInt(v); ok {
		return fmt.Sprintf("%d", i)
	}
	return ""
}

// RunExplainFromArgs is the cmd/codeatlas entry point for `codeatlas explain`.
func RunExplainFromArgs(args []string, stdout, stderr io.Writer) int {
	if len(args) < 1 {
		return usageErr(stderr, `Usage: codeatlas explain "<label>" [--graph PATH]`)
	}
	label := args[0]
	rest := args[1:]
	graphPath := ""
	for i := 0; i < len(rest); i++ {
		if rest[i] == "--graph" {
			if i+1 >= len(rest) {
				return usageErr(stderr, "error: --graph requires a path argument")
			}
			graphPath = rest[i+1]
			i++
		}
	}
	g := loadOrDie(stderr, graphPath)
	if g == nil {
		return 1
	}
	fmt.Fprintln(stdout, Explain(g, label))
	return 0
}
