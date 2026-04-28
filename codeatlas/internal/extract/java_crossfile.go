package extract

import (
	"os"
	"strings"
	"unicode"

	ts "github.com/tree-sitter/go-tree-sitter"
	tree_sitter_java "github.com/tree-sitter/tree-sitter-java/bindings/go"

	"github.com/mihajlo-jovanovic/codeatlas/internal/build"
)

// ResolveCrossFileJavaImports turns Java `import a.b.C;` declarations into
// edges that point to internal nodes whose label matches `C`.
//
// Pass 1: index all internal class/interface labels (uppercase first
// letter, no `.java`, no `()`-suffixed labels) → list of node IDs.
//
// Pass 2: re-parse each .java file. For each `import_declaration`, strip
// "import"/"static"/";", drop wildcards, take the last `.`-segment (or
// second-to-last when the last starts with a lowercase letter — handles
// `import static a.b.C.method`). For each indexed nodeID matching that
// name, emit an edge `file_nid --imports--> nodeID`.
//
// **Bug preserved for parity (#502 tracked in spec §6):** the file_nid
// here is `MakeID(path.stem)` rather than `MakeID(displayPath)`, which
// produces edges whose source is not in the graph (e.g. `auth` instead
// of `auth_java`). The build pass drops these as dangling — exactly as
// in Python — so graph.json parity is unaffected. We could fix this in
// Go, but doing so would diverge from the extract.json golden generated
// by Python.
func ResolveCrossFileJavaImports(perFile []FileResult) []Edge {
	nameToIDs := map[string][]string{}
	for _, fr := range perFile {
		if fr.Suffix != ".java" {
			continue
		}
		for _, n := range fr.Nodes {
			label := n.Label
			id := n.ID
			src := n.SourceFile
			if label == "" || id == "" || src == "" {
				continue
			}
			if strings.HasSuffix(label, ")") || strings.HasSuffix(label, ".java") {
				continue
			}
			r := []rune(label)[0]
			if !unicode.IsLetter(r) || !unicode.IsUpper(r) {
				continue
			}
			nameToIDs[label] = append(nameToIDs[label], id)
		}
	}

	parser := ts.NewParser()
	parser.SetLanguage(ts.NewLanguage(tree_sitter_java.Language()))

	out := []Edge{}
	seenPairs := map[[2]string]struct{}{}

	for _, fr := range perFile {
		if fr.Suffix != ".java" {
			continue
		}
		// Bug preserved: stem-only file_nid.
		fileNID := build.MakeID(pythonStem(fr.SourceFile))

		src, err := os.ReadFile(fr.AbsolutePath)
		if err != nil {
			continue
		}
		tree := parser.Parse(src, nil)
		if tree == nil {
			continue
		}
		text := newSourceText(src)
		walkJavaImportsForResolve(tree.RootNode(), text, fr.SourceFile, fileNID, nameToIDs, seenPairs, &out)
		tree.Close()
	}
	return out
}

func walkJavaImportsForResolve(
	node *ts.Node,
	src sourceText,
	displayPath, fileNID string,
	nameToIDs map[string][]string,
	seenPairs map[[2]string]struct{},
	out *[]Edge,
) {
	if node.Kind() == "import_declaration" {
		raw := strings.TrimSpace(src.read(node))
		body := strings.TrimSpace(strings.TrimPrefix(raw, "import"))
		body = strings.TrimSpace(strings.TrimSuffix(body, ";"))
		if strings.HasPrefix(body, "static ") {
			body = strings.TrimSpace(strings.TrimPrefix(body, "static "))
		}
		if !strings.HasSuffix(body, ".*") && body != "" {
			parts := strings.Split(body, ".")
			last := parts[len(parts)-1]
			if last != "" && len(parts) >= 2 {
				r := []rune(last)[0]
				if unicode.IsLetter(r) && unicode.IsLower(r) {
					last = parts[len(parts)-2]
				}
			}
			line := int(node.StartPosition().Row) + 1
			for _, tgtID := range nameToIDs[last] {
				if tgtID == fileNID {
					continue
				}
				key := [2]string{fileNID, tgtID}
				if _, dup := seenPairs[key]; dup {
					continue
				}
				seenPairs[key] = struct{}{}
				*out = append(*out, Edge{
					Source:          fileNID,
					Target:          tgtID,
					Relation:        "imports",
					Confidence:      "EXTRACTED",
					ConfidenceScore: edgeWeight, // "1.0" — Python sets confidence_score=1.0 here
					SourceFile:      displayPath,
					SourceLocation:  lineLabel(line),
					Weight:          edgeWeight,
				})
			}
		}
	}

	for i := 0; i < int(node.ChildCount()); i++ {
		walkJavaImportsForResolve(node.Child(uint(i)), src, displayPath, fileNID, nameToIDs, seenPairs, out)
	}
}
