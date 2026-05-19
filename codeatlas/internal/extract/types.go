// Package extract implements tree-sitter AST extraction for the Go port,
// per PORTING_IMPLEMENTATION_SPEC.md section 6.
//
// Phase 2 covers Python only; Phase 3 will add Java. The shared types
// defined here are stable across both phases.
package extract

import "encoding/json"

// Node is a single emitted graph node from per-file extraction.
//
// All required fields are populated by the extractor. SourceFile is the
// path relative to the cache root (or whatever string the orchestrator
// hands the per-file extractor); SourceLocation is "L<line>".
type Node struct {
	ID             string `json:"id"`
	Label          string `json:"label"`
	FileType       string `json:"file_type"`
	SourceFile     string `json:"source_file"`
	SourceLocation string `json:"source_location"`
	// Annotations is the verbatim source text of the language-level
	// annotations / decorators on the declaration this node represents,
	// in source order. Optional: a nil or empty slice serializes to
	// nothing via omitempty, so un-annotated declarations stay
	// byte-identical (mirrors the ConfidenceScore precedent above).
	Annotations []string `json:"annotations,omitempty"`
}

// Edge is a single emitted graph edge.
//
// Weight and ConfidenceScore are json.Number so the textual form is
// preserved on round-trip — e.g. "1.0" doesn't get normalized to "1" by
// Go's float64 → JSON encoding. This matches Python's float repr and
// keeps the parity goldens byte-stable.
//
// ConfidenceScore is optional — Python emits it only on cross-file calls
// and helper-function references. The empty json.Number is treated as
// absent.
type Edge struct {
	Source          string      `json:"source"`
	Target          string      `json:"target"`
	Relation        string      `json:"relation"`
	Confidence      string      `json:"confidence"`
	ConfidenceScore json.Number `json:"confidence_score,omitempty"`
	SourceFile      string      `json:"source_file"`
	SourceLocation  string      `json:"source_location"`
	Weight          json.Number `json:"weight"`
}

// edgeWeight is the canonical "1.0" string used by every extractor edge.
const edgeWeight = json.Number("1.0")

// edgeWeightFractional is the canonical "0.8" used by INFERRED edges
// (cross-file imports and unresolved calls).
const edgeWeightFractional = json.Number("0.8")

// FileResult is the per-file extraction output before cross-file passes.
type FileResult struct {
	Nodes     []Node    `json:"nodes"`
	Edges     []Edge    `json:"edges"`
	RawCalls  []RawCall `json:"raw_calls,omitempty"`
	Error     string    `json:"error,omitempty"`
	// SourceFile is the displayed source-file path (relative to cache
	// root). Tracked so the orchestrator can match results to inputs and
	// run the right cross-file resolver per language.
	SourceFile string `json:"-"`
	// AbsolutePath is the on-disk path used for re-parsing in cross-file
	// resolution. Not serialized.
	AbsolutePath string `json:"-"`
	// Suffix is the path suffix, e.g. ".py" or ".java", used to dispatch
	// cross-file resolvers. Not serialized.
	Suffix string `json:"-"`
}

// RawCall is an unresolved call from per-file extraction. The orchestrator
// resolves Callee against the global label-to-nodeID map after all files
// are processed and all cross-file imports added.
type RawCall struct {
	CallerNID      string `json:"caller_nid"`
	Callee         string `json:"callee"`
	SourceFile     string `json:"source_file"`
	SourceLocation string `json:"source_location"`
}

// Result is the top-level extraction output. JSON shape matches Python's
// orchestrator, including the unused token counters kept for compatibility.
type Result struct {
	Nodes        []Node `json:"nodes"`
	Edges        []Edge `json:"edges"`
	InputTokens  int    `json:"input_tokens"`
	OutputTokens int    `json:"output_tokens"`
}
