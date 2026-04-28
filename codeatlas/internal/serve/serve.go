// Package serve implements the MCP stdio server described in
// PORTING_IMPLEMENTATION_SPEC.md section 10.
//
// The reduced-scope Go server exposes four tools — query_graph, get_node,
// get_neighbors, shortest_path — each thinly wrapping the matching
// internal/cli command body so the MCP text matches the CLI verbatim.
//
// Wire format: line-delimited JSON-RPC 2.0 over stdin/stdout. Blank lines
// in stdin are filtered (some MCP clients send bare newlines between
// frames). Logs to stderr.
package serve

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"

	"github.com/mihajlo-jovanovic/codeatlas/internal/cli"
	"github.com/mihajlo-jovanovic/codeatlas/internal/graph"
)

// serverInfo / protocolVersion are returned in the `initialize` response.
const (
	serverName        = "codeatlas"
	serverVersion     = "0.1.0-go"
	mcpProtoVersion   = "2024-11-05"
	scannerBufferSize = 4 * 1024 * 1024 // 4 MiB per JSON-RPC frame
)

// Serve loads the graph at graphPath, then runs the JSON-RPC read loop on
// stdin / stdout. Returns when stdin reaches EOF or an unrecoverable error
// occurs while writing.
//
// Spec contract:
//   - Graph load failure → exit 1 (caller handles via returned error).
//   - Blank lines in stdin are silently dropped.
//   - Malformed frames produce a JSON-RPC error response, not a crash.
//   - Panics inside tool handlers are recovered into the response text.
func Serve(graphPath string) error {
	g, err := cli.LoadGraph(graphPath)
	if err != nil {
		return err
	}
	return runLoop(os.Stdin, os.Stdout, os.Stderr, g)
}

// runLoop is the dispatcher entry point — split out so tests can drive it
// with in-memory pipes. Read frames from r, dispatch, write frames to w,
// log diagnostics to logw.
func runLoop(r io.Reader, w io.Writer, logw io.Writer, g *graph.Graph) error {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), scannerBufferSize)

	// Single writer mutex so handlers can fan out logging without
	// interleaving frame bytes. Per spec graph is read-only so no graph
	// lock is needed.
	var writeMu sync.Mutex

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			// Spec: drop blank lines (some MCP clients send bare newlines).
			continue
		}

		var req rpcRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			// Malformed frame: respond with parse error if we can extract an
			// id. We can't (Unmarshal failed), so emit a generic null-id
			// error frame per JSON-RPC 2.0 §5 — this lets clients log it
			// rather than us crashing.
			writeFrame(&writeMu, w, logw, errorResponse(nil, rpcParseError, "Parse error: "+err.Error()))
			continue
		}
		if req.JSONRPC != "2.0" {
			writeFrame(&writeMu, w, logw, errorResponse(req.ID, rpcInvalidRequest, "Invalid Request: jsonrpc must be \"2.0\""))
			continue
		}

		resp, ok := handle(g, &req)
		if !ok {
			// Notification: no reply. handle() returns ok=false to mean "do
			// not write anything".
			continue
		}
		writeFrame(&writeMu, w, logw, resp)
	}
	if err := scanner.Err(); err != nil && !errors.Is(err, io.EOF) {
		fmt.Fprintln(logw, "codeatlas serve: stdin scan error:", err)
		return err
	}
	return nil
}

// handle routes a single inbound request to the appropriate handler.
// Returns (response, true) when a response should be written, or
// (zero, false) when the request was a notification.
func handle(g *graph.Graph, req *rpcRequest) (rpcResponse, bool) {
	switch req.Method {
	case "initialize":
		// Return the minimum capabilities object MCP clients expect.
		return successResponse(req.ID, map[string]any{
			"protocolVersion": mcpProtoVersion,
			"capabilities": map[string]any{
				"tools": map[string]any{},
			},
			"serverInfo": map[string]any{
				"name":    serverName,
				"version": serverVersion,
			},
		}), true

	case "initialized", "notifications/initialized":
		// Pure notification — never reply.
		return rpcResponse{}, false

	case "tools/list":
		return successResponse(req.ID, toolsListResult{Tools: toolDescriptors()}), true

	case "tools/call":
		return handleToolCall(g, req), true
	}

	if req.isNotification() {
		// Unknown notifications are silently ignored.
		return rpcResponse{}, false
	}
	return errorResponse(req.ID, rpcMethodNotFound, "Method not found: "+req.Method), true
}

// handleToolCall parses the tools/call params, dispatches to the matching
// CLI command, and packages the text into a tools/call result.
//
// Errors are returned as a successful JSON-RPC response carrying a
// TextContent (matching MCP/Python behavior — the protocol layer doesn't
// fail just because a single tool call did).
func handleToolCall(g *graph.Graph, req *rpcRequest) rpcResponse {
	var params struct {
		Name      string         `json:"name"`
		Arguments map[string]any `json:"arguments"`
	}
	if len(req.Params) > 0 {
		// UseNumber so integer params survive without losing precision.
		dec := json.NewDecoder(strings.NewReader(string(req.Params)))
		dec.UseNumber()
		if err := dec.Decode(&params); err != nil {
			return errorResponse(req.ID, rpcInvalidRequest, "Invalid Request: bad tools/call params: "+err.Error())
		}
	}
	if params.Name == "" {
		return errorResponse(req.ID, rpcInvalidRequest, "Invalid Request: tools/call requires a 'name' field")
	}

	text, ok := dispatchSafe(g, params.Name, params.Arguments)
	if !ok {
		return successResponse(req.ID, toolsCallResult{
			Content: []textContent{{Type: "text", Text: "Unknown tool: " + params.Name}},
		})
	}
	return successResponse(req.ID, toolsCallResult{
		Content: []textContent{{Type: "text", Text: text}},
	})
}

// dispatchSafe wraps dispatchToolCall with a panic recover so a buggy
// handler can never kill the server (spec §10: "Never let a single bad
// call kill the server"). Returns (text, ok) — ok=false means "tool name
// not in dispatch table"; on panic, ok=true and text is the formatted
// error.
func dispatchSafe(g *graph.Graph, name string, args map[string]any) (text string, known bool) {
	defer func() {
		if r := recover(); r != nil {
			text = formatExecError(name, r)
			known = true
		}
	}()
	t, ok := dispatchToolCall(g, name, args)
	return t, ok
}

// writeFrame serializes resp and writes it as a single line on w.
func writeFrame(mu *sync.Mutex, w io.Writer, logw io.Writer, resp rpcResponse) {
	body, err := json.Marshal(resp)
	if err != nil {
		fmt.Fprintln(logw, "codeatlas serve: failed to marshal response:", err)
		return
	}
	mu.Lock()
	defer mu.Unlock()
	body = append(body, '\n')
	if _, err := w.Write(body); err != nil {
		fmt.Fprintln(logw, "codeatlas serve: write error:", err)
	}
}
