package extract

// ResolveCrossFileJavaScriptImports is a no-op for parity. Python's
// `extract()` only runs `_resolve_cross_file_imports` for .py paths and
// `_resolve_cross_file_java_imports` for .java paths
// (graphify/extract.py:3415-3433); there is no JS equivalent. JS imports
// are emitted inline by `handleJSImport` in `javascript.go`, mirroring
// Python's per-file `_import_js` (graphify/extract.py:184-226).
//
// The function is kept (rather than dropped from the dispatch in
// `extract.go`) so the call site lines up symmetrically with the Python
// and Java cross-file resolvers — if a future Python release adds a
// cross-file JS pass, the wiring is already in place.
func ResolveCrossFileJavaScriptImports(perFile []FileResult) []Edge {
	return nil
}
