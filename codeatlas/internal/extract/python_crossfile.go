package extract

import (
	"os"
	"strings"

	ts "github.com/tree-sitter/go-tree-sitter"
	tree_sitter_python "github.com/tree-sitter/tree-sitter-python/bindings/go"
)

// ResolveCrossFilePythonImports turns file-level `import_from_statement`
// edges into class-level INFERRED `uses` edges, mirroring Python's
// `_resolve_cross_file_imports`.
//
// Pass 1: index entities by `stem -> {ClassName -> nodeID}`. Skip labels
// ending in "()" or ".py" (functions and file nodes) and labels beginning
// with "_".
//
// Pass 2: re-parse each .py file. For each `import_from_statement`,
// determine the target stem, look up imported names, and emit one edge
// per (importing local class, resolved imported entity) pair.
func ResolveCrossFilePythonImports(perFile []FileResult) []Edge {
	stemToEntities := map[string]map[string]string{}
	for _, fr := range perFile {
		if fr.Suffix != ".py" {
			continue
		}
		for _, n := range fr.Nodes {
			if n.SourceFile == "" {
				continue
			}
			stem := pythonStem(n.SourceFile)
			label := n.Label
			if label == "" {
				continue
			}
			if strings.HasSuffix(label, ")") || strings.HasSuffix(label, ".py") {
				continue
			}
			if strings.HasPrefix(label, "_") {
				continue
			}
			if _, ok := stemToEntities[stem]; !ok {
				stemToEntities[stem] = map[string]string{}
			}
			stemToEntities[stem][label] = n.ID
		}
	}

	parser := ts.NewParser()
	parser.SetLanguage(ts.NewLanguage(tree_sitter_python.Language()))

	out := []Edge{}
	for _, fr := range perFile {
		if fr.Suffix != ".py" {
			continue
		}
		stem := pythonStem(fr.SourceFile)

		// Local classes in this file (the importers). Skip file node and
		// function nodes (label ends in "()") and external stub nodes
		// (empty SourceFile).
		var localClasses []string
		for _, n := range fr.Nodes {
			if n.SourceFile != fr.SourceFile {
				continue
			}
			if strings.HasSuffix(n.Label, ")") || strings.HasSuffix(n.Label, ".py") {
				continue
			}
			// File-level node has id == MakeID(stem). Skip.
			// We can't easily import build here (cycle), but the label
			// suffix check above already excludes it (label ends ".py").
			_ = stem
			localClasses = append(localClasses, n.ID)
		}
		if len(localClasses) == 0 {
			continue
		}

		src, err := os.ReadFile(fr.AbsolutePath)
		if err != nil {
			continue
		}
		tree := parser.Parse(src, nil)
		if tree == nil {
			continue
		}
		text := newSourceText(src)
		walkPythonImports(tree.RootNode(), text, fr.SourceFile, stemToEntities, localClasses, &out)
		tree.Close()
	}
	return out
}

func walkPythonImports(
	node *ts.Node,
	src sourceText,
	displayPath string,
	stemToEntities map[string]map[string]string,
	localClasses []string,
	out *[]Edge,
) {
	if node.Kind() == "import_from_statement" {
		processPythonImportFromForResolve(node, src, displayPath, stemToEntities, localClasses, out)
	}
	for i := 0; i < int(node.ChildCount()); i++ {
		walkPythonImports(node.Child(uint(i)), src, displayPath, stemToEntities, localClasses, out)
	}
}

func processPythonImportFromForResolve(
	node *ts.Node,
	src sourceText,
	displayPath string,
	stemToEntities map[string]map[string]string,
	localClasses []string,
	out *[]Edge,
) {
	// Determine the target stem from `relative_import → dotted_name`
	// (relative) or first `dotted_name` child (absolute). Take the last
	// dot-segment.
	var targetStem string
	for i := 0; i < int(node.ChildCount()); i++ {
		child := node.Child(uint(i))
		if child.Kind() == "relative_import" {
			for j := 0; j < int(child.ChildCount()); j++ {
				sub := child.Child(uint(j))
				if sub.Kind() == "dotted_name" {
					raw := src.read(sub)
					parts := strings.Split(raw, ".")
					targetStem = parts[len(parts)-1]
					break
				}
			}
			break
		}
		if child.Kind() == "dotted_name" && targetStem == "" {
			raw := src.read(child)
			parts := strings.Split(raw, ".")
			targetStem = parts[len(parts)-1]
			// Don't break — Python's loop also doesn't break, but the
			// guard `target_stem is None` keeps us at the first one.
		}
	}

	if targetStem == "" {
		return
	}
	entities, ok := stemToEntities[targetStem]
	if !ok {
		return
	}

	// Collect imported names: dotted_name / aliased_import children that
	// appear AFTER the `import` keyword token.
	var imported []string
	pastImportKW := false
	for i := 0; i < int(node.ChildCount()); i++ {
		child := node.Child(uint(i))
		if child.Kind() == "import" {
			pastImportKW = true
			continue
		}
		if !pastImportKW {
			continue
		}
		switch child.Kind() {
		case "dotted_name":
			imported = append(imported, src.read(child))
		case "aliased_import":
			if name := child.ChildByFieldName("name"); name != nil {
				imported = append(imported, src.read(name))
			}
		}
	}

	line := int(node.StartPosition().Row) + 1
	for _, name := range imported {
		tgtNID, ok := entities[name]
		if !ok {
			continue
		}
		for _, src := range localClasses {
			*out = append(*out, Edge{
				Source:         src,
				Target:         tgtNID,
				Relation:       "uses",
				Confidence:     "INFERRED",
				SourceFile:     displayPath,
				SourceLocation: lineLabel(line),
				Weight:         edgeWeightFractional,
			})
		}
	}
}
