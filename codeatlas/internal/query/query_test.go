package query

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/mihajlo-jovanovic/codeatlas/internal/graph"
)

// buildSampleGraph builds a small undirected graph used by most tests:
//
//	(file)example.py [src=example.py]
//	   ├── contains → Greeter [src=example.py]
//	   │     └── method → .greet() [src=example.py]
//	   └── contains → main()  [src=example.py]
//	         └── calls → Greeter
func buildSampleGraph() *graph.Graph {
	g := graph.New(false)
	g.AddNode("example_py", map[string]any{
		"label":       "example.py",
		"file_type":   "code",
		"source_file": "example.py",
	})
	g.AddNode("example_greeter", map[string]any{
		"label":       "Greeter",
		"file_type":   "code",
		"source_file": "example.py",
	})
	g.AddNode("example_greeter_greet", map[string]any{
		"label":       ".greet()",
		"file_type":   "code",
		"source_file": "example.py",
	})
	g.AddNode("example_main", map[string]any{
		"label":       "main()",
		"file_type":   "code",
		"source_file": "example.py",
	})
	g.AddEdge("example_py", "example_greeter", map[string]any{"relation": "contains", "confidence": "EXTRACTED"})
	g.AddEdge("example_py", "example_main", map[string]any{"relation": "contains", "confidence": "EXTRACTED"})
	g.AddEdge("example_greeter", "example_greeter_greet", map[string]any{"relation": "method", "confidence": "EXTRACTED"})
	g.AddEdge("example_main", "example_greeter", map[string]any{"relation": "calls", "confidence": "EXTRACTED"})
	return g
}

// ── ScoreNodes ─────────────────────────────────────────────────────────────

func TestScoreNodes_LabelMatchScores1(t *testing.T) {
	g := buildSampleGraph()
	got := ScoreNodes(g, []string{"greeter"})
	if len(got) != 1 || got[0].NodeID != "example_greeter" {
		t.Fatalf("expected one match for 'greeter' on Greeter, got %+v", got)
	}
	if got[0].Score != 1.0 {
		t.Errorf("expected score 1.0, got %v", got[0].Score)
	}
}

func TestScoreNodes_SourceFileScoresHalf(t *testing.T) {
	g := buildSampleGraph()
	got := ScoreNodes(g, []string{"example.py"})
	// "example.py" is a substring of source_file (worth 0.5) for every
	// node. The "example.py" file node also has it in its label (worth 1.0),
	// so its total is 1.5; everyone else scores 0.5.
	scoreByID := map[string]float64{}
	for _, s := range got {
		scoreByID[s.NodeID] = s.Score
	}
	if scoreByID["example_py"] != 1.5 {
		t.Errorf("file node total mismatch: %v", scoreByID["example_py"])
	}
	if scoreByID["example_greeter"] != 0.5 {
		t.Errorf("greeter source_file score mismatch: %v", scoreByID["example_greeter"])
	}
}

func TestScoreNodes_SortedByScoreDesc(t *testing.T) {
	g := buildSampleGraph()
	got := ScoreNodes(g, []string{"greeter", "example.py"})
	for i := 1; i < len(got); i++ {
		if got[i-1].Score < got[i].Score {
			t.Fatalf("not sorted desc at index %d: %+v", i, got)
		}
	}
	// Tiebreak: ID ascending. Verify by constructing equal scores.
	prev := got[0]
	for _, s := range got[1:] {
		if s.Score == prev.Score && s.NodeID < prev.NodeID {
			t.Fatalf("tiebreak violated: %+v before %+v", prev, s)
		}
		prev = s
	}
}

func TestScoreNodes_DiacriticInsensitive(t *testing.T) {
	g := graph.New(false)
	g.AddNode("a", map[string]any{"label": "Café"})
	g.AddNode("b", map[string]any{"label": "Hôtel"})
	got := ScoreNodes(g, []string{"cafe"})
	if len(got) != 1 || got[0].NodeID != "a" {
		t.Fatalf("expected 'cafe' to match Café, got %+v", got)
	}
}

func TestScoreNodes_NoMatchReturnsEmpty(t *testing.T) {
	g := buildSampleGraph()
	got := ScoreNodes(g, []string{"nonexistent"})
	if len(got) != 0 {
		t.Errorf("expected empty result, got %+v", got)
	}
}

// ── BFS ────────────────────────────────────────────────────────────────────

func TestBFS_DepthZeroReturnsOnlyStarts(t *testing.T) {
	g := buildSampleGraph()
	visited, edges := BFS(g, []string{"example_py"}, 0)
	if len(visited) != 1 || len(edges) != 0 {
		t.Fatalf("depth=0 should return only start nodes; got visited=%v edges=%v", visited, edges)
	}
}

func TestBFS_DepthOneAddsDirectNeighbors(t *testing.T) {
	g := buildSampleGraph()
	visited, _ := BFS(g, []string{"example_py"}, 1)
	want := map[string]struct{}{"example_py": {}, "example_greeter": {}, "example_main": {}}
	if !reflect.DeepEqual(visited, want) {
		t.Errorf("depth=1 mismatch: got %v want %v", visited, want)
	}
}

func TestBFS_DepthTwoReachesAll(t *testing.T) {
	g := buildSampleGraph()
	visited, _ := BFS(g, []string{"example_py"}, 2)
	if len(visited) != g.NumNodes() {
		t.Errorf("depth=2 should reach all 4 nodes, got %d", len(visited))
	}
}

func TestBFS_DeterministicEdgeOrder(t *testing.T) {
	g := buildSampleGraph()
	_, edges1 := BFS(g, []string{"example_py"}, 2)
	_, edges2 := BFS(g, []string{"example_py"}, 2)
	if !reflect.DeepEqual(edges1, edges2) {
		t.Errorf("non-deterministic BFS edge order across runs:\n  %v\n  %v", edges1, edges2)
	}
}

// ── DFS ────────────────────────────────────────────────────────────────────

func TestDFS_DepthZeroVisitsStartsOnly(t *testing.T) {
	g := buildSampleGraph()
	visited, edges := DFS(g, []string{"example_py"}, 0)
	if len(visited) != 1 {
		t.Fatalf("depth=0 should visit only start; got %v edges=%v", visited, edges)
	}
}

func TestDFS_VisitsAllReachable(t *testing.T) {
	g := buildSampleGraph()
	visited, _ := DFS(g, []string{"example_py"}, 5)
	if len(visited) != g.NumNodes() {
		t.Errorf("depth=5 should visit all 4 nodes, got %d", len(visited))
	}
}

// ── ShortestPath ───────────────────────────────────────────────────────────

func TestShortestPath_DirectNeighbor(t *testing.T) {
	g := buildSampleGraph()
	path, err := ShortestPath(g, "example_py", "example_greeter")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []string{"example_py", "example_greeter"}
	if !reflect.DeepEqual(path, want) {
		t.Errorf("path mismatch: got %v want %v", path, want)
	}
}

func TestShortestPath_IndirectViaTwoHops(t *testing.T) {
	g := buildSampleGraph()
	path, err := ShortestPath(g, "example_py", "example_greeter_greet")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(path) != 3 || path[0] != "example_py" || path[2] != "example_greeter_greet" {
		t.Errorf("unexpected path: %v", path)
	}
}

func TestShortestPath_SameSourceAndTarget(t *testing.T) {
	g := buildSampleGraph()
	path, err := ShortestPath(g, "example_py", "example_py")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(path) != 1 || path[0] != "example_py" {
		t.Errorf("expected single-node path, got %v", path)
	}
}

func TestShortestPath_NoPathDisconnectedComponent(t *testing.T) {
	g := buildSampleGraph()
	g.AddNode("orphan", map[string]any{"label": "Orphan"})
	_, err := ShortestPath(g, "example_py", "orphan")
	var noPath ErrNoPath
	if !errors.As(err, &noPath) {
		t.Errorf("expected ErrNoPath, got %v", err)
	}
}

func TestShortestPath_SourceMissing(t *testing.T) {
	g := buildSampleGraph()
	_, err := ShortestPath(g, "missing", "example_py")
	var nf ErrNodeNotFound
	if !errors.As(err, &nf) {
		t.Errorf("expected ErrNodeNotFound, got %v", err)
	}
}

func TestShortestPath_TargetMissing(t *testing.T) {
	g := buildSampleGraph()
	_, err := ShortestPath(g, "example_py", "missing")
	var nf ErrNodeNotFound
	if !errors.As(err, &nf) {
		t.Errorf("expected ErrNodeNotFound, got %v", err)
	}
}

// ── FindNode ───────────────────────────────────────────────────────────────

func TestFindNode_LabelSubstringMatch(t *testing.T) {
	g := buildSampleGraph()
	got := FindNode(g, "Greet")
	want := []string{"example_greeter", "example_greeter_greet"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v want %v", got, want)
	}
}

func TestFindNode_IDExactMatch(t *testing.T) {
	g := buildSampleGraph()
	// "example_py" substring is in every node's source_file but not in any
	// label. ID match: lowercased input must EQUAL the lowercased ID.
	got := FindNode(g, "example_py")
	// Substring match against norm_label: "example.py" stripped of
	// diacritics is "example.py" lowercased. The input "example_py" is
	// not a substring of "example.py" (underscore vs dot). So only the ID
	// match fires, returning just example_py.
	want := []string{"example_py"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v want %v", got, want)
	}
}

func TestFindNode_DiacriticInsensitive(t *testing.T) {
	g := graph.New(false)
	g.AddNode("a", map[string]any{"label": "Café"})
	got := FindNode(g, "cafe")
	if !reflect.DeepEqual(got, []string{"a"}) {
		t.Errorf("expected ['a'], got %v", got)
	}
}

func TestFindNode_NoMatches(t *testing.T) {
	g := buildSampleGraph()
	got := FindNode(g, "zzz")
	if len(got) != 0 {
		t.Errorf("expected empty, got %v", got)
	}
}

// ── SubgraphToText ─────────────────────────────────────────────────────────

func TestSubgraphToText_FormatsNodesAndEdges(t *testing.T) {
	g := buildSampleGraph()
	visited, edges := BFS(g, []string{"example_py"}, 2)
	out := SubgraphToText(g, visited, edges, 2000)
	if !strings.Contains(out, "NODE example.py [src=example.py loc= community=]") {
		t.Errorf("missing file node line:\n%s", out)
	}
	if !strings.Contains(out, "EDGE example.py --contains [EXTRACTED]--> Greeter") {
		t.Errorf("missing contains edge line:\n%s", out)
	}
}

func TestSubgraphToText_NodesSortedByDegreeDesc(t *testing.T) {
	g := buildSampleGraph()
	visited, edges := BFS(g, []string{"example_py"}, 2)
	out := SubgraphToText(g, visited, edges, 2000)
	lines := strings.Split(out, "\n")
	// First NODE line is the highest-degree node — example_py and
	// example_greeter both have degree 3 in this graph; ID tiebreak
	// pushes example_greeter ahead alphabetically.
	if !strings.HasPrefix(lines[0], "NODE Greeter ") {
		t.Errorf("expected first NODE to be Greeter (highest degree, ID tiebreak); got %q", lines[0])
	}
}

func TestSubgraphToText_TruncatesAtBudget(t *testing.T) {
	g := buildSampleGraph()
	visited, edges := BFS(g, []string{"example_py"}, 2)
	out := SubgraphToText(g, visited, edges, 5) // 15 chars
	if !strings.Contains(out, "(truncated to ~5 token budget)") {
		t.Errorf("expected truncation footer, got:\n%s", out)
	}
}

func TestSubgraphToText_DropsEdgeIfEndpointMissing(t *testing.T) {
	g := buildSampleGraph()
	visited := map[string]struct{}{"example_py": {}, "example_main": {}}
	edges := []EdgeRef{
		{Source: "example_py", Target: "example_greeter"}, // greeter not in visited
		{Source: "example_py", Target: "example_main"},
	}
	out := SubgraphToText(g, visited, edges, 2000)
	if strings.Contains(out, "Greeter") {
		t.Errorf("edge with missing endpoint should be dropped:\n%s", out)
	}
	if !strings.Contains(out, "EDGE example.py --contains [EXTRACTED]--> main()") {
		t.Errorf("expected main edge line:\n%s", out)
	}
}
