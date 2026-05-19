package extract

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	ts "github.com/tree-sitter/go-tree-sitter"
	tree_sitter_javascript "github.com/tree-sitter/tree-sitter-javascript/bindings/go"

	"github.com/mihajlo-jovanovic/codeatlas/internal/build"
)

// ExtractJavaScript parses a single .js/.jsx/.mjs file and returns the
// per-file extraction.
//
// Mirrors Python's `_extract_generic` driven by `_JS_CONFIG`
// (graphify/extract.py:490). Classes produce class-shaped nodes;
// `function_declaration`, `method_definition`, and named arrow functions
// (`const foo = () => {}`) produce function-shaped nodes. Inheritance is
// not extracted — `_JS_CONFIG` doesn't include it.
//
// Imports are emitted inline in the per-file walk via `handleJSImport`
// (matching Python's `_import_js`). There is no separate JS cross-file
// resolver — Python only runs cross-file resolution for Python and Java.
func ExtractJavaScript(absPath, displayPath string) FileResult {
	suffix := strings.ToLower(filepath.Ext(absPath))
	src, err := os.ReadFile(absPath)
	if err != nil {
		return FileResult{Error: err.Error(), SourceFile: displayPath, AbsolutePath: absPath, Suffix: suffix}
	}

	parser := ts.NewParser()
	parser.SetLanguage(ts.NewLanguage(tree_sitter_javascript.Language()))
	tree := parser.Parse(src, nil)
	if tree == nil {
		return FileResult{Error: "tree-sitter parse failed", SourceFile: displayPath, AbsolutePath: absPath, Suffix: suffix}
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

	ctx := &jsWalkCtx{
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
	walkJS(root, "", ctx)

	// Call-graph pass: walk each function body for call_expression nodes.
	labelToNID := map[string]string{}
	for _, n := range nodes {
		key := strings.ToLower(strings.TrimLeft(strings.Trim(n.Label, "()"), "."))
		labelToNID[key] = n.ID
	}
	seenCallPairs := map[[2]string]struct{}{}
	for _, fb := range functionBodies {
		walkJSCalls(fb.body, fb.callerNID, str, displayPath, labelToNID,
			&edges, &rawCalls, seenCallPairs)
	}

	// Filter edges: same rule as Python and the other extractors.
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
		Suffix:       suffix,
	}
}

// isJSSuffix reports whether the suffix is one the JS extractor handles.
// Mirrors Python's `_DISPATCH` JS entries (graphify/extract.py:3327-3329):
// `.js`, `.jsx`, `.mjs`. `.cjs` is intentionally excluded — Python's
// `CODE_EXTENSIONS` (graphify/detect.py:21) doesn't list it, so dropping
// it keeps detect parity.
func isJSSuffix(s string) bool {
	switch strings.ToLower(s) {
	case ".js", ".jsx", ".mjs":
		return true
	}
	return false
}

// ── walk plumbing ──────────────────────────────────────────────────────────

type jsWalkCtx struct {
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

func walkJS(node *ts.Node, parentClassNID string, ctx *jsWalkCtx) {
	t := node.Kind()
	switch t {
	case "import_statement":
		handleJSImport(node, ctx)
		return
	case "class_declaration":
		handleJSClass(node, ctx)
		return
	case "function_declaration":
		handleJSFunction(node, parentClassNID, ctx)
		return
	case "method_definition":
		handleJSMethod(node, parentClassNID, ctx)
		return
	case "lexical_declaration":
		// `const foo = () => {}` — mirrors Python's `_js_extra_walk`.
		if handleJSLexicalDeclaration(node, ctx) {
			return
		}
	}
	for i := 0; i < int(node.NamedChildCount()); i++ {
		walkJS(node.NamedChild(uint(i)), "", ctx)
	}
}

func handleJSClass(node *ts.Node, ctx *jsWalkCtx) {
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
	ctx.addNodeWithAnnotations(classNID, className, line, readJSAnnotations(node, ctx.src))
	ctx.addEdge(ctx.fileNID, classNID, "contains", line, "EXTRACTED", edgeWeight)

	body := node.ChildByFieldName("body")
	if body == nil {
		return
	}
	for i := 0; i < int(body.NamedChildCount()); i++ {
		child := body.NamedChild(uint(i))
		switch child.Kind() {
		case "method_definition":
			handleJSMethod(child, classNID, ctx)
		case "class_declaration":
			walkJS(child, "", ctx)
		}
	}
}

func handleJSFunction(node *ts.Node, parentClassNID string, ctx *jsWalkCtx) {
	nameNode := node.ChildByFieldName("name")
	if nameNode == nil {
		return
	}
	funcName := ctx.src.read(nameNode)
	if funcName == "" {
		return
	}
	emitJSFunctionNode(funcName, node, parentClassNID, ctx)
}

func handleJSMethod(node *ts.Node, parentClassNID string, ctx *jsWalkCtx) {
	nameNode := node.ChildByFieldName("name")
	if nameNode == nil {
		return
	}
	// Skip `["foo"]() {}` — computed_property_name has no readable identifier.
	if nameNode.Kind() == "computed_property_name" {
		return
	}
	funcName := ctx.src.read(nameNode)
	if funcName == "" {
		return
	}
	emitJSFunctionNode(funcName, node, parentClassNID, ctx)
}

// handleJSLexicalDeclaration emits a function node for each `const foo =
// () => {}` declarator inside a `lexical_declaration`. Mirrors Python's
// `_js_extra_walk` (graphify/extract.py:411-431).
func handleJSLexicalDeclaration(node *ts.Node, ctx *jsWalkCtx) bool {
	handled := false
	for i := 0; i < int(node.NamedChildCount()); i++ {
		child := node.NamedChild(uint(i))
		if child.Kind() != "variable_declarator" {
			continue
		}
		value := child.ChildByFieldName("value")
		if value == nil || value.Kind() != "arrow_function" {
			continue
		}
		nameNode := child.ChildByFieldName("name")
		if nameNode == nil {
			continue
		}
		funcName := ctx.src.read(nameNode)
		if funcName == "" {
			continue
		}
		// Python uses the variable_declarator's start, not the lexical_declaration's.
		line := int(child.StartPosition().Row) + 1
		funcNID := build.MakeID(ctx.stem, funcName)
		ctx.addNode(funcNID, funcName+"()", line)
		ctx.addEdge(ctx.fileNID, funcNID, "contains", line, "EXTRACTED", edgeWeight)
		if body := value.ChildByFieldName("body"); body != nil {
			*ctx.functionBodies = append(*ctx.functionBodies, functionBody{callerNID: funcNID, body: body})
		}
		handled = true
	}
	return handled
}

func emitJSFunctionNode(funcName string, node *ts.Node, parentClassNID string, ctx *jsWalkCtx) {
	line := int(node.StartPosition().Row) + 1
	anns := readJSAnnotations(node, ctx.src)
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

// ── JS imports ─────────────────────────────────────────────────────────────

// handleJSImport walks an import_statement, finds the first `string`
// child, strips quotes, and emits a single imports_from edge.
//
// Mirrors Python's `_import_js` (graphify/extract.py:184-226) including
// the `.js`→`.ts` and `.jsx`→`.tsx` extension swap. The swap is a
// TypeScript-ESM detail that, in pure-JS code, produces dangling targets
// the build pass drops — but emitting it keeps extract.json byte-stable
// against Python.
//
// tsconfig.json path-alias resolution (Python's _load_tsconfig_aliases) is
// intentionally not ported. JS-only fixtures don't carry tsconfig.json,
// so the alias map is empty in Python and the bare-import branch wins
// either way.
func handleJSImport(node *ts.Node, ctx *jsWalkCtx) {
	line := int(node.StartPosition().Row) + 1
	for i := 0; i < int(node.ChildCount()); i++ {
		child := node.Child(uint(i))
		if child.Kind() != "string" {
			continue
		}
		raw := strings.Trim(ctx.src.read(child), "'\"` ")
		if raw == "" {
			break
		}
		var tgtNID string
		if strings.HasPrefix(raw, ".") {
			parent := filepath.Dir(ctx.displayPath)
			joined := filepath.ToSlash(filepath.Clean(filepath.Join(parent, raw)))
			ext := filepath.Ext(joined)
			switch ext {
			case ".js":
				joined = strings.TrimSuffix(joined, ".js") + ".ts"
			case ".jsx":
				joined = strings.TrimSuffix(joined, ".jsx") + ".tsx"
			}
			tgtNID = build.MakeID(joined)
		} else {
			parts := strings.Split(raw, "/")
			moduleName := parts[len(parts)-1]
			if moduleName == "" {
				break
			}
			tgtNID = build.MakeID(moduleName)
		}
		ctx.addEdge(ctx.fileNID, tgtNID, "imports_from", line, "EXTRACTED", edgeWeight)
		break
	}
}

// ── Call-graph walk ────────────────────────────────────────────────────────

// walkJSCalls walks a function body looking for call_expression nodes.
// Boundaries (don't recurse into nested function-like nodes) match
// `_JS_CONFIG.function_boundary_types` plus `function_expression` per the
// plan's safety note.
func walkJSCalls(
	node *ts.Node,
	callerNID string,
	src sourceText,
	displayPath string,
	labelToNID map[string]string,
	edges *[]Edge,
	rawCalls *[]RawCall,
	seenPairs map[[2]string]struct{},
) {
	switch node.Kind() {
	case "function_declaration", "method_definition", "arrow_function", "function_expression":
		return
	}

	if node.Kind() == "call_expression" {
		callee := jsResolveCallee(node, src)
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
		walkJSCalls(node.Child(uint(i)), callerNID, src, displayPath, labelToNID, edges, rawCalls, seenPairs)
	}
}

// readJSAnnotations returns the verbatim source for every ES decorator
// applied to a class or method declaration, in source order. Returns nil
// (not an empty slice) when there are none so the JSON serializer drops
// the field via `omitempty`.
//
// Unlike Python, tree-sitter-javascript does NOT wrap decorated
// declarations in a parent node: `decorator` nodes are direct named
// children of `class_declaration` / `method_definition`, preceding
// `name` (verified by TestTreeSitterJavaScriptDecoratorSmoke against the
// pinned grammar). `function_declaration` never carries decorators in
// standard ES, so this safely returns nil for plain functions.
func readJSAnnotations(decl *ts.Node, src sourceText) []string {
	var out []string
	for i := 0; i < int(decl.NamedChildCount()); i++ {
		child := decl.NamedChild(uint(i))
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

// jsResolveCallee reads the called name from a call_expression's
// `function` field. Two shapes matter:
//   - identifier:       foo()      → "foo"
//   - member_expression: a.b.c()   → "c" (the .property field — never
//     "a" or "b", matching Python's `call_accessor_field="property"`).
func jsResolveCallee(node *ts.Node, src sourceText) string {
	fn := node.ChildByFieldName("function")
	if fn == nil {
		return ""
	}
	switch fn.Kind() {
	case "identifier":
		return src.read(fn)
	case "member_expression":
		if prop := fn.ChildByFieldName("property"); prop != nil {
			return src.read(prop)
		}
	}
	return ""
}
