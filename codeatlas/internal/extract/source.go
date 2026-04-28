package extract

import (
	"fmt"

	ts "github.com/tree-sitter/go-tree-sitter"
)

// sourceText is a thin wrapper over the source bytes that knows how to
// read the slice covered by a tree-sitter node.
type sourceText struct {
	bytes []byte
}

func newSourceText(b []byte) sourceText { return sourceText{bytes: b} }

func (s sourceText) read(n *ts.Node) string {
	if n == nil {
		return ""
	}
	start := int(n.StartByte())
	end := int(n.EndByte())
	if start < 0 || end > len(s.bytes) || start > end {
		return ""
	}
	return string(s.bytes[start:end])
}

func lineLabel(line int) string {
	return fmt.Sprintf("L%d", line)
}
