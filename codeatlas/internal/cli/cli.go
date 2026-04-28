// Package cli implements the four user-facing codeatlas subcommands
// (path, neighbors, explain, query) described in
// PORTING_IMPLEMENTATION_SPEC.md section 9.
//
// Each command has two layers:
//
//   - A pure rendering function (e.g. Path, Neighbors, Explain, Query) that
//     takes an already-loaded *graph.Graph plus parsed options and returns
//     the textual result. These are reused verbatim by internal/serve so
//     each MCP tool call produces the same text the CLI would print.
//
//   - A Run<X>FromArgs entry point used by cmd/codeatlas, which parses os.Args
//     for that subcommand, loads the graph via LoadGraph, and writes to the
//     supplied writers.
//
// All commands always exit 0 (errors that are textual go to stdout; only
// graph-loading errors go to stderr with exit 1).
package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/mihajlo-jovanovic/codeatlas/internal/graph"
	"github.com/mihajlo-jovanovic/codeatlas/internal/security"
)

// DefaultGraphPath is the conventional location of the graph file when the
// caller doesn't pass --graph.
const DefaultGraphPath = "graphify-out/graph.json"

// LoadGraph resolves graphPath via security.ValidateGraphPath, reads the
// file, and decodes the node-link JSON into a *graph.Graph.
//
// Error texts are stable so they can be replayed by both the CLI and MCP
// server (spec §10 requires identical messages).
func LoadGraph(graphPath string) (*graph.Graph, error) {
	if graphPath == "" {
		graphPath = DefaultGraphPath
	}
	resolved, err := security.ValidateGraphPath(graphPath, "")
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(resolved)
	if err != nil {
		return nil, fmt.Errorf("error: could not load graph: %w", err)
	}
	g, err := graph.Unmarshal(data)
	if err != nil {
		return nil, fmt.Errorf("error: graph.json is corrupted (%v). Re-run /graphify to rebuild.", err)
	}
	return g, nil
}

// usageErr is a small helper for emitting the "usage" line to stderr and
// exiting non-zero. Kept here so the four entry points share a single
// formatting style.
func usageErr(stderr io.Writer, msg string) int {
	fmt.Fprintln(stderr, msg)
	return 2
}

// loadOrDie loads the graph or writes the error to stderr and returns nil.
// Callers should treat a nil graph as "exit 1 already happened".
func loadOrDie(stderr io.Writer, graphPath string) *graph.Graph {
	g, err := LoadGraph(graphPath)
	if err != nil {
		fmt.Fprintln(stderr, err.Error())
		return nil
	}
	return g
}

// stringAttr is a small helper for safely reading a string-typed node attr.
func stringAttr(n *graph.Node, key string) string {
	if n == nil {
		return ""
	}
	v, _ := n.Attrs[key].(string)
	return v
}

// edgeStringAttr is the same for edge attrs.
func edgeStringAttr(e *graph.Edge, key string) string {
	if e == nil {
		return ""
	}
	v, _ := e.Attrs[key].(string)
	return v
}

// nodeLabel returns the label attr if non-empty, otherwise the node ID.
func nodeLabel(n *graph.Node, fallbackID string) string {
	if n == nil {
		return fallbackID
	}
	if l := stringAttr(n, "label"); l != "" {
		return l
	}
	return fallbackID
}

// jsonInt extracts an int from a value that may be a json.Number, float64,
// int, or bool. Used when reading the "community" attribute, which Python
// stored as int but JSON-decodes back to float64 in Go.
func jsonInt(v any) (int, bool) {
	switch t := v.(type) {
	case json.Number:
		n, err := t.Int64()
		if err != nil {
			return 0, false
		}
		return int(n), true
	case float64:
		return int(t), true
	case int:
		return t, true
	}
	return 0, false
}
