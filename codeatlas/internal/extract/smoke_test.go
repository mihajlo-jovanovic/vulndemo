package extract

import (
	"testing"

	ts "github.com/tree-sitter/go-tree-sitter"
	tree_sitter_javascript "github.com/tree-sitter/tree-sitter-javascript/bindings/go"
	tree_sitter_python "github.com/tree-sitter/tree-sitter-python/bindings/go"
)

func TestTreeSitterSmoke(t *testing.T) {
	parser := ts.NewParser()
	parser.SetLanguage(ts.NewLanguage(tree_sitter_python.Language()))
	tree := parser.Parse([]byte("def foo(): pass\n"), nil)
	if tree == nil {
		t.Fatal("parse returned nil tree")
	}
	root := tree.RootNode()
	if root.Kind() != "module" {
		t.Errorf("expected root type 'module', got %q", root.Kind())
	}
	if root.NamedChildCount() != 1 {
		t.Errorf("expected 1 named child, got %d", root.NamedChildCount())
	}
	if root.NamedChild(0).Kind() != "function_definition" {
		t.Errorf("expected function_definition, got %q", root.NamedChild(0).Kind())
	}
}

func TestTreeSitterJavaScriptSmoke(t *testing.T) {
	parser := ts.NewParser()
	parser.SetLanguage(ts.NewLanguage(tree_sitter_javascript.Language()))
	tree := parser.Parse([]byte("class Foo {}\n"), nil)
	if tree == nil {
		t.Fatal("parse returned nil tree")
	}
	root := tree.RootNode()
	if root.Kind() != "program" {
		t.Errorf("expected root type 'program', got %q", root.Kind())
	}
	if root.NamedChildCount() != 1 {
		t.Errorf("expected 1 named child, got %d", root.NamedChildCount())
	}
	if root.NamedChild(0).Kind() != "class_declaration" {
		t.Errorf("expected class_declaration, got %q", root.NamedChild(0).Kind())
	}
}
