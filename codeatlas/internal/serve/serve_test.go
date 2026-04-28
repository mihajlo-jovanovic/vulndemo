package serve

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/mihajlo-jovanovic/codeatlas/internal/graph"
)

// buildSampleGraph mirrors the cli package's sample so we exercise the
// same end-to-end text. Kept local to avoid cross-package test imports.
func buildSampleGraph() *graph.Graph {
	g := graph.New(false)
	g.AddNode("example_py", map[string]any{
		"label":           "example.py",
		"norm_label":      "example.py",
		"file_type":       "python",
		"source_file":     "example.py",
		"source_location": "L1",
		"community":       float64(1),
	})
	g.AddNode("example_greeter", map[string]any{
		"label":           "Greeter",
		"norm_label":      "greeter",
		"file_type":       "class",
		"source_file":     "example.py",
		"source_location": "L5",
		"community":       float64(1),
	})
	g.AddNode("example_main", map[string]any{
		"label":           "main",
		"norm_label":      "main",
		"file_type":       "function",
		"source_file":     "example.py",
		"source_location": "L20",
	})
	g.AddEdge("example_py", "example_greeter", map[string]any{
		"relation": "contains", "confidence": "0.9",
	})
	g.AddEdge("example_greeter", "example_main", map[string]any{
		"relation": "calls", "confidence": "0.8",
	})
	return g
}

// runOnce drives runLoop with a single inbound JSON-RPC frame and returns
// the raw output bytes.
func runOnce(t *testing.T, g *graph.Graph, in string) []byte {
	t.Helper()
	var out bytes.Buffer
	var logb bytes.Buffer
	if err := runLoop(strings.NewReader(in), &out, &logb, g); err != nil {
		t.Fatalf("runLoop error: %v\nlogs:\n%s", err, logb.String())
	}
	return out.Bytes()
}

// decodeOne unmarshals a single frame from raw bytes (assumed to contain
// exactly one line) into resp.
func decodeOne(t *testing.T, raw []byte, resp any) {
	t.Helper()
	line := strings.TrimSpace(string(raw))
	if line == "" {
		t.Fatal("expected one response frame, got empty output")
	}
	if err := json.Unmarshal([]byte(line), resp); err != nil {
		t.Fatalf("decode response: %v\nframe: %s", err, line)
	}
}

// ── initialize / tools/list / blank-line filter ─────────────────────────────

func TestServe_InitializeReturnsServerInfo(t *testing.T) {
	g := buildSampleGraph()
	in := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}` + "\n"
	out := runOnce(t, g, in)
	var resp struct {
		ID     int            `json:"id"`
		Result map[string]any `json:"result"`
	}
	decodeOne(t, out, &resp)
	if resp.Result["protocolVersion"] != mcpProtoVersion {
		t.Fatalf("missing protocolVersion in result: %+v", resp.Result)
	}
	info, _ := resp.Result["serverInfo"].(map[string]any)
	if info["name"] != serverName {
		t.Fatalf("expected serverInfo.name=%q, got %v", serverName, info)
	}
}

func TestServe_InitializedNotificationIsSilent(t *testing.T) {
	g := buildSampleGraph()
	in := `{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n"
	out := runOnce(t, g, in)
	if len(out) != 0 {
		t.Fatalf("notification produced output: %q", out)
	}
}

func TestServe_BlankLinesAreDropped(t *testing.T) {
	g := buildSampleGraph()
	in := "\n\n   \n" + `{"jsonrpc":"2.0","id":42,"method":"tools/list"}` + "\n\n"
	out := runOnce(t, g, in)
	frames := splitFrames(out)
	if len(frames) != 1 {
		t.Fatalf("expected 1 frame, got %d: %q", len(frames), out)
	}
}

func TestServe_ToolsListReturnsFourTools(t *testing.T) {
	g := buildSampleGraph()
	in := `{"jsonrpc":"2.0","id":2,"method":"tools/list"}` + "\n"
	out := runOnce(t, g, in)
	var resp struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	decodeOne(t, out, &resp)
	wantNames := []string{"query_graph", "get_node", "get_neighbors", "shortest_path"}
	if len(resp.Result.Tools) != len(wantNames) {
		t.Fatalf("expected %d tools, got %d", len(wantNames), len(resp.Result.Tools))
	}
	for i, w := range wantNames {
		if resp.Result.Tools[i].Name != w {
			t.Fatalf("tool[%d].name = %q, want %q", i, resp.Result.Tools[i].Name, w)
		}
	}
}

// ── tools/call dispatch ─────────────────────────────────────────────────────

func TestServe_ToolsCall_QueryGraph(t *testing.T) {
	g := buildSampleGraph()
	in := `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"query_graph","arguments":{"question":"Greeter main","depth":1}}}` + "\n"
	out := runOnce(t, g, in)
	text := extractToolText(t, out)
	if !strings.HasPrefix(text, "Traversal: BFS depth=1 | Start:") {
		t.Fatalf("unexpected query_graph text: %q", text)
	}
}

func TestServe_ToolsCall_GetNode(t *testing.T) {
	g := buildSampleGraph()
	in := `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"get_node","arguments":{"label":"Greeter"}}}` + "\n"
	out := runOnce(t, g, in)
	text := extractToolText(t, out)
	if !strings.HasPrefix(text, "Node: Greeter") {
		t.Fatalf("unexpected get_node text: %q", text)
	}
}

func TestServe_ToolsCall_GetNeighbors(t *testing.T) {
	g := buildSampleGraph()
	in := `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"get_neighbors","arguments":{"label":"Greeter"}}}` + "\n"
	out := runOnce(t, g, in)
	text := extractToolText(t, out)
	if !strings.HasPrefix(text, "Neighbors of Greeter:") {
		t.Fatalf("unexpected get_neighbors text: %q", text)
	}
}

func TestServe_ToolsCall_ShortestPath(t *testing.T) {
	g := buildSampleGraph()
	in := `{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"shortest_path","arguments":{"source":"example.py","target":"main"}}}` + "\n"
	out := runOnce(t, g, in)
	text := extractToolText(t, out)
	// Direct hop (1) via Greeter(2) — example.py -> Greeter -> main
	if !strings.HasPrefix(text, "Shortest path (2 hops):") {
		t.Fatalf("unexpected shortest_path text: %q", text)
	}
}

func TestServe_ToolsCall_UnknownToolReturnsTextNotError(t *testing.T) {
	g := buildSampleGraph()
	in := `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"not_a_tool","arguments":{}}}` + "\n"
	out := runOnce(t, g, in)
	text := extractToolText(t, out)
	if text != "Unknown tool: not_a_tool" {
		t.Fatalf("unexpected unknown-tool text: %q", text)
	}
}

func TestServe_ToolsCall_IntegerArgsAcceptStringsViaUseNumber(t *testing.T) {
	g := buildSampleGraph()
	// depth=8 should clamp to 6 inside cli.Query.
	in := `{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"query_graph","arguments":{"question":"Greeter","depth":8}}}` + "\n"
	out := runOnce(t, g, in)
	text := extractToolText(t, out)
	if !strings.Contains(text, "depth=6") {
		t.Fatalf("expected depth clamped to 6, got: %q", text)
	}
}

// ── error paths ────────────────────────────────────────────────────────────

func TestServe_MalformedFrameYieldsParseError(t *testing.T) {
	g := buildSampleGraph()
	in := "{not json}\n"
	out := runOnce(t, g, in)
	var resp struct {
		Error *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	decodeOne(t, out, &resp)
	if resp.Error == nil || resp.Error.Code != rpcParseError {
		t.Fatalf("expected parse error, got: %s", out)
	}
}

func TestServe_UnknownMethodYieldsMethodNotFound(t *testing.T) {
	g := buildSampleGraph()
	in := `{"jsonrpc":"2.0","id":9,"method":"banana"}` + "\n"
	out := runOnce(t, g, in)
	var resp struct {
		Error *struct {
			Code int `json:"code"`
		} `json:"error"`
	}
	decodeOne(t, out, &resp)
	if resp.Error == nil || resp.Error.Code != rpcMethodNotFound {
		t.Fatalf("expected method-not-found, got: %s", out)
	}
}

func TestServe_BadJSONRPCVersionYieldsInvalidRequest(t *testing.T) {
	g := buildSampleGraph()
	in := `{"jsonrpc":"1.0","id":10,"method":"tools/list"}` + "\n"
	out := runOnce(t, g, in)
	var resp struct {
		Error *struct {
			Code int `json:"code"`
		} `json:"error"`
	}
	decodeOne(t, out, &resp)
	if resp.Error == nil || resp.Error.Code != rpcInvalidRequest {
		t.Fatalf("expected invalid-request, got: %s", out)
	}
}

func TestServe_ToolsCallWithoutNameYieldsInvalidRequest(t *testing.T) {
	g := buildSampleGraph()
	in := `{"jsonrpc":"2.0","id":11,"method":"tools/call","params":{}}` + "\n"
	out := runOnce(t, g, in)
	var resp struct {
		Error *struct {
			Code int `json:"code"`
		} `json:"error"`
	}
	decodeOne(t, out, &resp)
	if resp.Error == nil || resp.Error.Code != rpcInvalidRequest {
		t.Fatalf("expected invalid-request, got: %s", out)
	}
}

func TestServe_PanicInHandlerIsRecovered(t *testing.T) {
	// Force a panic by passing a nil graph and then invoking a tool — every
	// CLI render dereferences g, so this exercises the recover path.
	in := `{"jsonrpc":"2.0","id":12,"method":"tools/call","params":{"name":"get_node","arguments":{"label":"x"}}}` + "\n"
	out := runOnce(t, nil, in)
	text := extractToolText(t, out)
	if !strings.HasPrefix(text, "Error executing get_node:") {
		t.Fatalf("expected recovered error text, got: %q", text)
	}
}

// ── helpers ────────────────────────────────────────────────────────────────

// extractToolText decodes a tools/call response frame and returns the
// content[0].text field.
func extractToolText(t *testing.T, raw []byte) string {
	t.Helper()
	var resp struct {
		Result struct {
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	decodeOne(t, raw, &resp)
	if len(resp.Result.Content) != 1 {
		t.Fatalf("expected 1 content block, got %d (%q)", len(resp.Result.Content), raw)
	}
	return resp.Result.Content[0].Text
}

// splitFrames splits raw output bytes into newline-delimited frames,
// dropping empty trailing entries.
func splitFrames(raw []byte) []string {
	parts := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	out := parts[:0]
	for _, p := range parts {
		if strings.TrimSpace(p) != "" {
			out = append(out, p)
		}
	}
	return out
}
