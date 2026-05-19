package extract

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	ts "github.com/tree-sitter/go-tree-sitter"
	tree_sitter_python "github.com/tree-sitter/tree-sitter-python/bindings/go"

	"github.com/mihajlo-jovanovic/codeatlas/internal/build"
)

// ExtractPython parses a single .py file and returns the per-file extraction.
//
// displayPath is the path used to populate node/edge SourceFile fields and
// to derive the file node ID. The orchestrator typically passes a path
// relative to the cache root so IDs are stable across machines.
//
// absPath is the on-disk file used by tree-sitter. May be the same string
// as displayPath when the orchestrator hasn't relativized.
func ExtractPython(absPath, displayPath string) FileResult {
	src, err := os.ReadFile(absPath)
	if err != nil {
		return FileResult{Error: err.Error(), SourceFile: displayPath, AbsolutePath: absPath, Suffix: ".py"}
	}

	parser := ts.NewParser()
	parser.SetLanguage(ts.NewLanguage(tree_sitter_python.Language()))
	tree := parser.Parse(src, nil)
	if tree == nil {
		return FileResult{Error: "tree-sitter parse failed", SourceFile: displayPath, AbsolutePath: absPath, Suffix: ".py"}
	}
	defer tree.Close()

	stem := pythonStem(displayPath)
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

	root := tree.RootNode()
	walkPython(root, "", &pythonWalkCtx{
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
	})

	// Call-graph pass: walk every function body looking for call nodes.
	labelToNID := map[string]string{}
	for _, n := range nodes {
		key := strings.ToLower(strings.TrimLeft(strings.Trim(n.Label, "()"), "."))
		labelToNID[key] = n.ID
	}
	seenCallPairs := map[[2]string]struct{}{}
	for _, fb := range functionBodies {
		walkPythonCalls(fb.body, fb.callerNID, str, displayPath, labelToNID,
			&edges, &rawCalls, seenCallPairs)
	}

	// Filter edges: keep src in seen, tgt in seen OR import edge to external.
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
		Suffix:       ".py",
	}
}

// ── walk plumbing ──────────────────────────────────────────────────────────

type pythonWalkCtx struct {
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

type functionBody struct {
	callerNID string
	body      *ts.Node
}

func walkPython(node *ts.Node, parentClassNID string, ctx *pythonWalkCtx) {
	t := node.Kind()

	switch t {
	case "import_statement":
		handlePythonImport(node, ctx)
		return
	case "import_from_statement":
		handlePythonImportFrom(node, ctx)
		return
	case "class_definition":
		handlePythonClass(node, ctx)
		return
	case "function_definition":
		handlePythonFunction(node, parentClassNID, ctx)
		return
	}

	for i := 0; i < int(node.NamedChildCount()); i++ {
		walkPython(node.NamedChild(uint(i)), "", ctx)
	}
}

func handlePythonClass(node *ts.Node, ctx *pythonWalkCtx) {
	nameNode := node.ChildByFieldName("name")
	if nameNode == nil {
		return
	}
	className := ctx.src.read(nameNode)
	classNID := build.MakeID(ctx.stem, className)
	line := int(node.StartPosition().Row) + 1
	ctx.addNodeWithAnnotations(classNID, className, line, readPythonAnnotations(node, ctx.src))
	ctx.addEdge(ctx.fileNID, classNID, "contains", line, "EXTRACTED", edgeWeight)

	// Inheritance: superclasses field → identifier children → emit
	// `class --inherits--> base` edges. Unknown bases get a stub node so
	// the build-pass dangling-edge filter doesn't drop them prematurely.
	if sup := node.ChildByFieldName("superclasses"); sup != nil {
		for i := 0; i < int(sup.ChildCount()); i++ {
			arg := sup.Child(uint(i))
			if arg.Kind() != "identifier" {
				continue
			}
			base := ctx.src.read(arg)
			baseNID := build.MakeID(ctx.stem, base)
			if _, ok := ctx.seenIDs[baseNID]; !ok {
				baseNID = build.MakeID(base)
				if _, ok := ctx.seenIDs[baseNID]; !ok {
					*ctx.nodes = append(*ctx.nodes, Node{
						ID: baseNID, Label: base, FileType: "code",
					})
					ctx.seenIDs[baseNID] = struct{}{}
				}
			}
			ctx.addEdge(classNID, baseNID, "inherits", line, "EXTRACTED", edgeWeight)
		}
	}

	// Recurse into class body for methods.
	body := node.ChildByFieldName("body")
	if body == nil {
		return
	}
	for i := 0; i < int(body.NamedChildCount()); i++ {
		child := body.NamedChild(uint(i))
		if child.Kind() == "function_definition" {
			handlePythonFunction(child, classNID, ctx)
			continue
		}
		walkPython(child, classNID, ctx)
	}
}

func handlePythonFunction(node *ts.Node, parentClassNID string, ctx *pythonWalkCtx) {
	nameNode := node.ChildByFieldName("name")
	if nameNode == nil {
		return
	}
	funcName := ctx.src.read(nameNode)
	if funcName == "" {
		return
	}
	line := int(node.StartPosition().Row) + 1
	anns := readPythonAnnotations(node, ctx.src)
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

// ── Python imports ─────────────────────────────────────────────────────────

func handlePythonImport(node *ts.Node, ctx *pythonWalkCtx) {
	line := int(node.StartPosition().Row) + 1
	for i := 0; i < int(node.ChildCount()); i++ {
		child := node.Child(uint(i))
		switch child.Kind() {
		case "dotted_name", "aliased_import":
			raw := ctx.src.read(child)
			moduleName := strings.TrimLeft(strings.Split(raw, " as ")[0], ".")
			moduleName = strings.TrimSpace(moduleName)
			tgtNID := build.MakeID(moduleName)
			ctx.addEdge(ctx.fileNID, tgtNID, "imports", line, "EXTRACTED", edgeWeight)
		}
	}
}

func handlePythonImportFrom(node *ts.Node, ctx *pythonWalkCtx) {
	line := int(node.StartPosition().Row) + 1
	moduleNode := node.ChildByFieldName("module_name")
	if moduleNode == nil {
		return
	}
	raw := ctx.src.read(moduleNode)
	var tgtNID string
	if strings.HasPrefix(raw, ".") {
		// Relative import — resolve to a path-derived ID so it matches the
		// target file's file-level node ID.
		dots := 0
		for dots < len(raw) && raw[dots] == '.' {
			dots++
		}
		moduleName := strings.TrimLeft(raw, ".")
		base := filepath.Dir(ctx.displayPath)
		for i := 0; i < dots-1; i++ {
			base = filepath.Dir(base)
		}
		var rel string
		if moduleName == "" {
			rel = "__init__.py"
		} else {
			rel = strings.ReplaceAll(moduleName, ".", "/") + ".py"
		}
		joined := filepath.ToSlash(filepath.Join(base, rel))
		tgtNID = build.MakeID(joined)
	} else {
		tgtNID = build.MakeID(raw)
	}
	ctx.addEdge(ctx.fileNID, tgtNID, "imports_from", line, "EXTRACTED", edgeWeight)
}

// ── Call-graph walk ────────────────────────────────────────────────────────

func walkPythonCalls(
	node *ts.Node,
	callerNID string,
	src sourceText,
	displayPath string,
	labelToNID map[string]string,
	edges *[]Edge,
	rawCalls *[]RawCall,
	seenPairs map[[2]string]struct{},
) {
	if node.Kind() == "function_definition" {
		// Don't descend into nested functions when looking for calls — each
		// function gets its own walk_calls invocation in Python's pass.
		return
	}

	if node.Kind() == "call" {
		callee := pythonResolveCallee(node, src)
		if callee != "" {
			tgt, ok := labelToNID[strings.ToLower(callee)]
			line := int(node.StartPosition().Row) + 1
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
		walkPythonCalls(node.Child(uint(i)), callerNID, src, displayPath, labelToNID, edges, rawCalls, seenPairs)
	}
}

// pythonResolveCallee reads the callee name from a Python `call` node.
//
// Two common shapes:
//   - identifier:                  foo(...) → "foo"
//   - attribute (dotted access):   x.foo(...) → "foo" (the .attribute child)
func pythonResolveCallee(node *ts.Node, src sourceText) string {
	fn := node.ChildByFieldName("function")
	if fn == nil {
		return ""
	}
	switch fn.Kind() {
	case "identifier":
		return src.read(fn)
	case "attribute":
		if attr := fn.ChildByFieldName("attribute"); attr != nil {
			return src.read(attr)
		}
	}
	return ""
}

// readPythonAnnotations returns the verbatim source for every decorator
// applied to a class/function definition, in source order. Returns nil
// (not an empty slice) when there are none so the JSON serializer drops
// the field via `omitempty`.
//
// Decorated definitions are wrapped by tree-sitter-python in a
// `decorated_definition` parent whose `decorator` children precede the
// inner `class_definition` / `function_definition`. We reach the wrapper
// via `decl.Parent()` (option B in the feature plan — no walker-dispatch
// change). Bare (un-decorated) definitions have no such wrapper.
//
// The grammar absorbs the decorator's trailing line terminator into the
// `decorator` node, so the slice can include a trailing newline;
// strings.TrimSpace drops it (and any indentation).
func readPythonAnnotations(decl *ts.Node, src sourceText) []string {
	parent := decl.Parent()
	if parent == nil || parent.Kind() != "decorated_definition" {
		return nil
	}
	var out []string
	for i := 0; i < int(parent.NamedChildCount()); i++ {
		child := parent.NamedChild(uint(i))
		if child.Kind() != "decorator" {
			continue
		}
		text := strings.TrimSpace(src.read(child))
		if text != "" {
			out = append(out, text)
		}
	}
	return out
}

// pythonStem returns the stem (filename without extension) of a path.
// Mirrors Path(p).stem in Python: works on the basename only.
func pythonStem(p string) string {
	base := filepath.Base(p)
	ext := filepath.Ext(base)
	if ext == "" {
		return base
	}
	return strings.TrimSuffix(base, ext)
}
