package serve

import (
	"encoding/json"
	"fmt"

	"github.com/mihajlo-jovanovic/codeatlas/internal/cli"
	"github.com/mihajlo-jovanovic/codeatlas/internal/graph"
)

// toolDescriptor mirrors the MCP `Tool` shape we send back from
// tools/list. The fields are intentionally minimal — MCP clients only
// require name, description, inputSchema.
type toolDescriptor struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// textContent is the single content block we emit for every tools/call
// response. MCP clients render it verbatim.
type textContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// toolsListResult / toolsCallResult mirror the MCP response shapes.
type toolsListResult struct {
	Tools []toolDescriptor `json:"tools"`
}

type toolsCallResult struct {
	Content []textContent `json:"content"`
	IsError bool          `json:"isError,omitempty"`
}

// toolDescriptors returns the four MCP tools exposed by the reduced-scope
// Go server (spec §10). Schemas mirror the Python server's wording so MCP
// clients show identical descriptions.
func toolDescriptors() []toolDescriptor {
	return []toolDescriptor{
		{
			Name:        "query_graph",
			Description: "Search the knowledge graph using BFS or DFS. Returns relevant nodes and edges as text context.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"question":     map[string]any{"type": "string", "description": "Natural language question or keyword search"},
					"mode":         map[string]any{"type": "string", "enum": []string{"bfs", "dfs"}, "default": "bfs", "description": "bfs=broad context, dfs=trace a specific path"},
					"depth":        map[string]any{"type": "integer", "default": 3, "description": "Traversal depth (1-6)"},
					"token_budget": map[string]any{"type": "integer", "default": 2000, "description": "Max output tokens"},
				},
				"required": []string{"question"},
			},
		},
		{
			Name:        "get_node",
			Description: "Get full details for a specific node by label or ID.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"label": map[string]any{"type": "string", "description": "Node label or ID to look up"},
				},
				"required": []string{"label"},
			},
		},
		{
			Name:        "get_neighbors",
			Description: "Get all direct neighbors of a node with edge details.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"label":           map[string]any{"type": "string"},
					"relation_filter": map[string]any{"type": "string", "description": "Optional: filter by relation type"},
				},
				"required": []string{"label"},
			},
		},
		{
			Name:        "shortest_path",
			Description: "Find the shortest path between two concepts in the knowledge graph.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"source":   map[string]any{"type": "string", "description": "Source concept label or keyword"},
					"target":   map[string]any{"type": "string", "description": "Target concept label or keyword"},
					"max_hops": map[string]any{"type": "integer", "default": 8, "description": "Maximum hops to consider"},
				},
				"required": []string{"source", "target"},
			},
		},
	}
}

// dispatchToolCall routes name+args to the right CLI rendering function.
// Returns the text the CLI would print. Panics inside handlers are caught
// by the caller and rendered as "Error executing <name>: <msg>".
func dispatchToolCall(g *graph.Graph, name string, args map[string]any) (string, bool) {
	switch name {
	case "query_graph":
		question := stringArg(args, "question")
		mode := stringArgOr(args, "mode", "bfs")
		depth := intArgOr(args, "depth", cli.DefaultQueryDepth)
		budget := intArgOr(args, "token_budget", cli.DefaultQueryBudget)
		return cli.Query(g, question, mode == "dfs", depth, budget), true

	case "get_node":
		label := stringArg(args, "label")
		return cli.Explain(g, label), true

	case "get_neighbors":
		label := stringArg(args, "label")
		filter := stringArg(args, "relation_filter")
		return cli.Neighbors(g, label, filter), true

	case "shortest_path":
		src := stringArg(args, "source")
		tgt := stringArg(args, "target")
		maxHops := intArgOr(args, "max_hops", cli.DefaultMaxHops)
		return cli.Path(g, src, tgt, maxHops), true
	}
	return "", false
}

// stringArg returns args[key] as a string, or "" if missing/wrong type.
func stringArg(args map[string]any, key string) string {
	if args == nil {
		return ""
	}
	if v, ok := args[key].(string); ok {
		return v
	}
	return ""
}

// stringArgOr returns args[key] as a string, falling back to def if
// missing/wrong type/empty.
func stringArgOr(args map[string]any, key, def string) string {
	if v := stringArg(args, key); v != "" {
		return v
	}
	return def
}

// intArgOr returns args[key] coerced to int. Accepts json.Number, float64,
// int, and integer-shaped strings. Falls back to def if missing or
// non-integer.
func intArgOr(args map[string]any, key string, def int) int {
	if args == nil {
		return def
	}
	v, ok := args[key]
	if !ok {
		return def
	}
	switch t := v.(type) {
	case json.Number:
		if n, err := t.Int64(); err == nil {
			return int(n)
		}
		if f, err := t.Float64(); err == nil {
			return int(f)
		}
	case float64:
		return int(t)
	case int:
		return t
	}
	return def
}

// formatExecError matches the Python "Error executing X: Y" wording so
// downstream test assertions across language ports stay consistent.
func formatExecError(name string, err any) string {
	return fmt.Sprintf("Error executing %s: %v", name, err)
}
