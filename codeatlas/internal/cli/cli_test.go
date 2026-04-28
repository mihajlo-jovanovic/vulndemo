package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mihajlo-jovanovic/codeatlas/internal/graph"
)

// buildSampleGraph creates a small graph used by all four CLI tests.
//
//	example_py        (label "example.py", file_type=python, community=1, src=example.py)
//	  --calls 0.9-->  example_greeter
//	  --calls 0.8-->  example_main
//	example_greeter   (label "Greeter", community=1, file_type=class)
//	  --inherits-->   example_main
//	example_main      (label "main", community=2, file_type=function, src=example.py)
//	example_orphan    (label "Orphan", community=, file_type=function) — degree 0
//
// Edges all undirected; labels chosen so search terms are non-trivial.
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
		"community":       float64(2),
	})
	g.AddNode("example_orphan", map[string]any{
		"label":      "Orphan",
		"norm_label": "orphan",
		"file_type":  "function",
	})
	g.AddEdge("example_py", "example_greeter", map[string]any{
		"relation": "contains", "confidence": "0.9",
	})
	g.AddEdge("example_py", "example_main", map[string]any{
		"relation": "contains", "confidence": "",
	})
	g.AddEdge("example_greeter", "example_main", map[string]any{
		"relation": "calls", "confidence": "0.8",
	})
	return g
}

// ── Path ───────────────────────────────────────────────────────────────────

func TestPath_DirectHop(t *testing.T) {
	g := buildSampleGraph()
	got := Path(g, "example.py", "Greeter", DefaultMaxHops)
	want := "Shortest path (1 hops):\n  example.py --contains [0.9]--> Greeter"
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestPath_OmitsEmptyConfBlock(t *testing.T) {
	g := buildSampleGraph()
	// example.py -> main has empty confidence; expect no [conf] block.
	got := Path(g, "example.py", "main", DefaultMaxHops)
	want := "Shortest path (1 hops):\n  example.py --contains--> main"
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestPath_NoSourceMatch(t *testing.T) {
	g := buildSampleGraph()
	got := Path(g, "nonexistent_term", "main", DefaultMaxHops)
	want := "No node matching 'nonexistent_term' found."
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestPath_NoTargetMatch(t *testing.T) {
	g := buildSampleGraph()
	got := Path(g, "main", "no_such_label_zzz", DefaultMaxHops)
	want := "No node matching 'no_such_label_zzz' found."
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestPath_NoPathBetween(t *testing.T) {
	g := buildSampleGraph()
	// Orphan is isolated.
	got := Path(g, "example.py", "Orphan", DefaultMaxHops)
	want := "No path found between 'example.py' and 'Orphan'."
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestPath_ExceedsMaxHops(t *testing.T) {
	g := buildSampleGraph()
	got := Path(g, "example.py", "main", 0)
	want := "Path exceeds max_hops=0 (1 hops found)."
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

// ── Neighbors ──────────────────────────────────────────────────────────────

func TestNeighbors_AllRelations(t *testing.T) {
	g := buildSampleGraph()
	got := Neighbors(g, "Greeter", "")
	// example_greeter neighbors sort alphabetically: example_main, example_py.
	want := strings.Join([]string{
		"Neighbors of Greeter:",
		"  --> main [calls] [0.8]",
		"  --> example.py [contains] [0.9]",
	}, "\n")
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestNeighbors_RelationFilterCaseInsensitive(t *testing.T) {
	g := buildSampleGraph()
	got := Neighbors(g, "Greeter", "CALLS")
	want := strings.Join([]string{
		"Neighbors of Greeter:",
		"  --> main [calls] [0.8]",
	}, "\n")
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestNeighbors_NoMatch(t *testing.T) {
	g := buildSampleGraph()
	got := Neighbors(g, "nope_zzz", "")
	want := "No node matching 'nope_zzz' found."
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

// ── Explain ────────────────────────────────────────────────────────────────

func TestExplain_FullBlock(t *testing.T) {
	g := buildSampleGraph()
	got := Explain(g, "Greeter")
	want := strings.Join([]string{
		"Node: Greeter",
		"  ID:        example_greeter",
		"  Source:    example.py L5",
		"  Type:      class",
		"  Community: 1",
		"  Degree:    2",
	}, "\n")
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestExplain_TrimsTrailingSpaceWhenLocationEmpty(t *testing.T) {
	g := graph.New(false)
	g.AddNode("only", map[string]any{
		"label":       "Only",
		"norm_label":  "only",
		"file_type":   "function",
		"source_file": "x.py",
		// no source_location
	})
	got := Explain(g, "Only")
	// "Source:    x.py" — no trailing space.
	if !strings.Contains(got, "Source:    x.py\n") {
		t.Fatalf("expected trimmed Source line, got:\n%s", got)
	}
}

func TestExplain_NoMatch(t *testing.T) {
	g := buildSampleGraph()
	got := Explain(g, "no_such_label_zzz")
	want := "No node matching 'no_such_label_zzz' found."
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestExplain_EmptyCommunity(t *testing.T) {
	g := buildSampleGraph()
	got := Explain(g, "Orphan")
	if !strings.Contains(got, "Community: \n") {
		t.Fatalf("expected blank Community line, got:\n%s", got)
	}
}

// ── Query ──────────────────────────────────────────────────────────────────

func TestQuery_NoMatch(t *testing.T) {
	g := buildSampleGraph()
	got := Query(g, "absolutely no token long enough zzz", false, 3, 2000)
	if got != "No matching nodes found." {
		// Note "no" / "to" / "is" etc. are 2-char tokens which we drop. But
		// "absolutely" is 10 chars and may match "absolute" — we use a totally
		// out-of-vocabulary string.
		t.Fatalf("expected no match, got:\n%s", got)
	}
}

func TestQuery_BFSHeader(t *testing.T) {
	g := buildSampleGraph()
	got := Query(g, "Greeter main example", false, 1, 2000)
	if !strings.HasPrefix(got, "Traversal: BFS depth=1 | Start: [") {
		t.Fatalf("missing BFS header in:\n%s", got)
	}
	if !strings.Contains(got, "nodes found\n\nNODE ") {
		t.Fatalf("missing body separation:\n%s", got)
	}
}

func TestQuery_DFSHeader(t *testing.T) {
	g := buildSampleGraph()
	got := Query(g, "Greeter main example", true, 2, 2000)
	if !strings.HasPrefix(got, "Traversal: DFS depth=2 | Start: [") {
		t.Fatalf("missing DFS header in:\n%s", got)
	}
}

func TestQuery_DepthClampedToMax(t *testing.T) {
	g := buildSampleGraph()
	got := Query(g, "Greeter", false, 99, 2000)
	if !strings.Contains(got, "depth=6") {
		t.Fatalf("expected depth clamped to 6, got:\n%s", got)
	}
}

func TestQuery_StartLabelsPyFormatted(t *testing.T) {
	g := buildSampleGraph()
	got := Query(g, "Greeter", false, 1, 2000)
	// Top scored is "Greeter" only.
	if !strings.Contains(got, "Start: ['Greeter']") {
		t.Fatalf("expected Python-style Start list, got:\n%s", got)
	}
}

// ── LoadGraph + RunFromArgs end-to-end ─────────────────────────────────────

func TestLoadGraph_GraphFileNotFound(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "graphify-out"), 0o755); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(dir, "graphify-out", "missing.json")
	_, err := LoadGraph(missing)
	if err == nil {
		t.Fatal("expected error for missing graph")
	}
	if !strings.Contains(err.Error(), "Graph file not found") {
		t.Fatalf("wrong error text: %v", err)
	}
}

func TestRunPathFromArgs_DispatchesAndPrints(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "graphify-out")
	if err := os.Mkdir(out, 0o755); err != nil {
		t.Fatal(err)
	}
	gp := filepath.Join(out, "graph.json")
	g := buildSampleGraph()
	bytes, err := g.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(gp, bytes, 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr writeBuf
	code := RunPathFromArgs([]string{"example.py", "Greeter", "--graph", gp}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("non-zero exit: %d, stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Shortest path (1 hops):") {
		t.Fatalf("unexpected stdout: %q", stdout.String())
	}
}

// writeBuf is a minimal io.Writer + Stringer used only by these tests.
type writeBuf struct {
	bytes.Buffer
}
