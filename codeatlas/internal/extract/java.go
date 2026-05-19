package extract

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	ts "github.com/tree-sitter/go-tree-sitter"
	tree_sitter_java "github.com/tree-sitter/tree-sitter-java/bindings/go"

	"github.com/mihajlo-jovanovic/codeatlas/internal/build"
)

// ExtractJava parses a single .java file and returns the per-file extraction.
//
// Mirrors Python's `_extract_generic` for Java: classes and interfaces both
// produce class-shaped nodes; method_declaration and constructor_declaration
// both produce function-shaped nodes (constructors get the class name as
// label, prefixed with ".").
//
// Inheritance (extends/implements) is intentionally not extracted in v1 —
// the corpus_simple and single_java fixtures don't exercise it, and the
// reduced-scope spec marks it as optional.
func ExtractJava(absPath, displayPath string) FileResult {
	src, err := os.ReadFile(absPath)
	if err != nil {
		return FileResult{Error: err.Error(), SourceFile: displayPath, AbsolutePath: absPath, Suffix: ".java"}
	}

	parser := ts.NewParser()
	parser.SetLanguage(ts.NewLanguage(tree_sitter_java.Language()))
	tree := parser.Parse(src, nil)
	if tree == nil {
		return FileResult{Error: "tree-sitter parse failed", SourceFile: displayPath, AbsolutePath: absPath, Suffix: ".java"}
	}
	defer tree.Close()

	stem := pythonStem(displayPath) // basename minus extension — Java uses the same logic
	str := newSourceText(src)

	nodes := []Node{}
	edges := []Edge{}
	rawCalls := []RawCall{}
	seenIDs := map[string]struct{}{}
	functionBodies := []functionBody{}

	addNodeWithAnnotations := func(nid, label string, line int, anns []string) {
		if _, ok := seenIDs[nid]; ok {
			return
		}
		seenIDs[nid] = struct{}{}
		nodes = append(nodes, Node{
			ID:             nid,
			Label:          label,
			FileType:       "code",
			SourceFile:     displayPath,
			SourceLocation: lineLabel(line),
			Annotations:    anns,
		})
	}
	addNode := func(nid, label string, line int) {
		addNodeWithAnnotations(nid, label, line, nil)
	}
	addEdge := func(srcID, tgtID, relation string, line int, confidence string, weight json.Number) {
		edges = append(edges, Edge{
			Source:         srcID,
			Target:         tgtID,
			Relation:       relation,
			Confidence:     confidence,
			SourceFile:     displayPath,
			SourceLocation: lineLabel(line),
			Weight:         weight,
		})
	}

	fileNID := build.MakeID(displayPath)
	fileLabel := filepath.Base(displayPath)
	addNode(fileNID, fileLabel, 1)

	ctx := &javaWalkCtx{
		stem:                   stem,
		fileNID:                fileNID,
		displayPath:            displayPath,
		src:                    str,
		nodes:                  &nodes,
		edges:                  &edges,
		seenIDs:                seenIDs,
		functionBodies:         &functionBodies,
		addNode:                addNode,
		addNodeWithAnnotations: addNodeWithAnnotations,
		addEdge:                addEdge,
	}

	root := tree.RootNode()
	walkJava(root, "", ctx)

	// Call-graph pass: walk every function body looking for method_invocation.
	labelToNID := map[string]string{}
	for _, n := range nodes {
		key := strings.ToLower(strings.TrimLeft(strings.Trim(n.Label, "()"), "."))
		labelToNID[key] = n.ID
	}
	seenCallPairs := map[[2]string]struct{}{}
	for _, fb := range functionBodies {
		walkJavaCalls(fb.body, fb.callerNID, str, displayPath, labelToNID,
			&edges, &rawCalls, seenCallPairs)
	}

	// Filter edges: keep only those whose source is in seen_ids; drop targets
	// missing from seen_ids unless the relation is an import (build will
	// drop those if the target file isn't part of the corpus).
	cleanEdges := edges[:0]
	for _, e := range edges {
		_, srcIn := seenIDs[e.Source]
		_, tgtIn := seenIDs[e.Target]
		if !srcIn {
			continue
		}
		if !tgtIn && e.Relation != "imports" && e.Relation != "imports_from" {
			continue
		}
		cleanEdges = append(cleanEdges, e)
	}
	edges = cleanEdges

	return FileResult{
		Nodes:        nodes,
		Edges:        edges,
		RawCalls:     rawCalls,
		SourceFile:   displayPath,
		AbsolutePath: absPath,
		Suffix:       ".java",
	}
}

// ── walk plumbing ──────────────────────────────────────────────────────────

type javaWalkCtx struct {
	stem                   string
	fileNID                string
	displayPath            string
	src                    sourceText
	nodes                  *[]Node
	edges                  *[]Edge
	seenIDs                map[string]struct{}
	functionBodies         *[]functionBody
	addNode                func(nid, label string, line int)
	addNodeWithAnnotations func(nid, label string, line int, anns []string)
	addEdge                func(src, tgt, relation string, line int, confidence string, weight json.Number)
}

func walkJava(node *ts.Node, parentClassNID string, ctx *javaWalkCtx) {
	t := node.Kind()
	switch t {
	case "import_declaration":
		handleJavaImport(node, ctx)
		return
	case "class_declaration", "interface_declaration":
		handleJavaClassOrInterface(node, ctx)
		return
	case "method_declaration", "constructor_declaration":
		handleJavaMethod(node, parentClassNID, ctx)
		return
	}
	for i := 0; i < int(node.NamedChildCount()); i++ {
		walkJava(node.NamedChild(uint(i)), "", ctx)
	}
}

func handleJavaClassOrInterface(node *ts.Node, ctx *javaWalkCtx) {
	nameNode := node.ChildByFieldName("name")
	if nameNode == nil {
		return
	}
	className := ctx.src.read(nameNode)
	if className == "" {
		return
	}
	classNID := build.MakeID(ctx.stem, className)
	line := int(node.StartPosition().Row) + 1
	ctx.addNodeWithAnnotations(classNID, className, line, readJavaAnnotations(node, ctx.src))
	ctx.addEdge(ctx.fileNID, classNID, "contains", line, "EXTRACTED", edgeWeight)

	body := node.ChildByFieldName("body")
	if body == nil {
		return
	}
	for i := 0; i < int(body.NamedChildCount()); i++ {
		child := body.NamedChild(uint(i))
		switch child.Kind() {
		case "method_declaration", "constructor_declaration":
			handleJavaMethod(child, classNID, ctx)
		case "class_declaration", "interface_declaration":
			// Nested types — recurse so they're emitted as their own classes.
			walkJava(child, "", ctx)
		}
	}
}

func handleJavaMethod(node *ts.Node, parentClassNID string, ctx *javaWalkCtx) {
	nameNode := node.ChildByFieldName("name")
	if nameNode == nil {
		return
	}
	funcName := ctx.src.read(nameNode)
	if funcName == "" {
		return
	}
	line := int(node.StartPosition().Row) + 1
	anns := readJavaAnnotations(node, ctx.src)
	var funcNID, funcLabel string
	if parentClassNID != "" {
		funcNID = build.MakeID(parentClassNID, funcName)
		funcLabel = "." + funcName + "()"
		ctx.addNodeWithAnnotations(funcNID, funcLabel, line, anns)
		ctx.addEdge(parentClassNID, funcNID, "method", line, "EXTRACTED", edgeWeight)
	} else {
		funcNID = build.MakeID(ctx.stem, funcName)
		funcLabel = funcName + "()"
		ctx.addNodeWithAnnotations(funcNID, funcLabel, line, anns)
		ctx.addEdge(ctx.fileNID, funcNID, "contains", line, "EXTRACTED", edgeWeight)
	}
	if body := node.ChildByFieldName("body"); body != nil {
		*ctx.functionBodies = append(*ctx.functionBodies, functionBody{callerNID: funcNID, body: body})
	}
}

// ── Java imports ───────────────────────────────────────────────────────────

func handleJavaImport(node *ts.Node, ctx *javaWalkCtx) {
	line := int(node.StartPosition().Row) + 1
	for i := 0; i < int(node.ChildCount()); i++ {
		child := node.Child(uint(i))
		if child.Kind() != "scoped_identifier" && child.Kind() != "identifier" {
			continue
		}
		pathStr := walkScopedJava(child, ctx.src)
		moduleName := lastSegment(pathStr)
		if moduleName == "" {
			parts := strings.Split(pathStr, ".")
			if len(parts) >= 2 {
				moduleName = parts[len(parts)-2]
			} else {
				moduleName = pathStr
			}
		}
		if moduleName == "" {
			break
		}
		tgtNID := build.MakeID(moduleName)
		ctx.addEdge(ctx.fileNID, tgtNID, "imports", line, "EXTRACTED", edgeWeight)
		break
	}
}

// readJavaAnnotations returns the verbatim source for every annotation
// directly under the declaration's `modifiers` node, in source order.
// Returns nil (not an empty slice) when there are no annotations so the
// JSON serializer drops the field via `omitempty`.
//
// tree-sitter-java exposes annotations in two kinds: `marker_annotation`
// (`@Override`) and `annotation` (`@GetMapping("/x")`). No third kind
// exists; `annotation_argument_list` is a child of `annotation`, not a
// sibling under `modifiers`, so it is not matched here.
func readJavaAnnotations(decl *ts.Node, src sourceText) []string {
	// tree-sitter-java exposes `modifiers` as a positional named child of
	// kind "modifiers" (NOT a labelled field), so ChildByFieldName won't
	// find it — scan named children by kind instead.
	var mods *ts.Node
	for i := 0; i < int(decl.NamedChildCount()); i++ {
		if c := decl.NamedChild(uint(i)); c.Kind() == "modifiers" {
			mods = c
			break
		}
	}
	if mods == nil {
		return nil
	}
	var out []string
	for i := 0; i < int(mods.NamedChildCount()); i++ {
		child := mods.NamedChild(uint(i))
		switch child.Kind() {
		case "marker_annotation", "annotation":
			text := strings.TrimSpace(src.read(child))
			if text != "" {
				out = append(out, text)
			}
		}
	}
	return out
}

// walkScopedJava reconstructs the dotted name from a scoped_identifier
// chain. Mirrors Python's `_walk_scoped` helper.
func walkScopedJava(n *ts.Node, src sourceText) string {
	var parts []string
	cur := n
	for cur != nil {
		switch cur.Kind() {
		case "scoped_identifier":
			if name := cur.ChildByFieldName("name"); name != nil {
				parts = append(parts, src.read(name))
			}
			cur = cur.ChildByFieldName("scope")
		case "identifier":
			parts = append(parts, src.read(cur))
			cur = nil
		default:
			cur = nil
		}
	}
	for i, j := 0, len(parts)-1; i < j; i, j = i+1, j-1 {
		parts[i], parts[j] = parts[j], parts[i]
	}
	return strings.Join(parts, ".")
}

func lastSegment(s string) string {
	idx := strings.LastIndex(s, ".")
	if idx == -1 {
		return strings.Trim(strings.Trim(s, "*"), ".")
	}
	tail := s[idx+1:]
	return strings.Trim(strings.Trim(tail, "*"), ".")
}

// ── Call-graph walk ────────────────────────────────────────────────────────

func walkJavaCalls(
	node *ts.Node,
	callerNID string,
	src sourceText,
	displayPath string,
	labelToNID map[string]string,
	edges *[]Edge,
	rawCalls *[]RawCall,
	seenPairs map[[2]string]struct{},
) {
	if node.Kind() == "method_declaration" || node.Kind() == "constructor_declaration" {
		// Don't descend into nested method/constructor declarations; each
		// gets its own walk_calls invocation.
		return
	}

	if node.Kind() == "method_invocation" {
		callee := javaResolveCallee(node, src)
		if callee != "" {
			line := int(node.StartPosition().Row) + 1
			tgt, ok := labelToNID[strings.ToLower(callee)]
			if ok && tgt != callerNID {
				key := [2]string{callerNID, tgt}
				if _, dup := seenPairs[key]; !dup {
					seenPairs[key] = struct{}{}
					*edges = append(*edges, Edge{
						Source:         callerNID,
						Target:         tgt,
						Relation:       "calls",
						Confidence:     "EXTRACTED",
						SourceFile:     displayPath,
						SourceLocation: lineLabel(line),
						Weight:         edgeWeight,
					})
				}
			} else if !ok {
				*rawCalls = append(*rawCalls, RawCall{
					CallerNID:      callerNID,
					Callee:         callee,
					SourceFile:     displayPath,
					SourceLocation: lineLabel(line),
				})
			}
		}
	}

	for i := 0; i < int(node.ChildCount()); i++ {
		walkJavaCalls(node.Child(uint(i)), callerNID, src, displayPath, labelToNID, edges, rawCalls, seenPairs)
	}
}

// javaResolveCallee reads the called method name from a method_invocation
// node. Java's grammar puts the bare method name in the `name` field
// regardless of whether the call is qualified (`obj.foo()`) or not (`foo()`).
func javaResolveCallee(node *ts.Node, src sourceText) string {
	if name := node.ChildByFieldName("name"); name != nil {
		return src.read(name)
	}
	return ""
}
