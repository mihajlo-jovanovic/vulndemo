package extract

import (
	"encoding/json"
	"path/filepath"
	"strings"

	"github.com/mihajlo-jovanovic/codeatlas/internal/cache"
)

// Extract is the top-level entry point. It runs per-file extraction over
// the supplied paths (dispatched by extension), applies path-relative ID
// remapping for portability, then runs cross-file resolution passes
// (Python imports, Python calls — Java in Phase 3).
//
// cacheRoot controls where per-file cache entries are written; if empty,
// it's inferred from the path list (longest common path prefix; "." for
// empty / single-file inputs that's the file's parent).
func Extract(paths []string, cacheRoot string) (*Result, error) {
	root := inferCacheRoot(paths, cacheRoot)
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}

	var perFile []FileResult
	for _, p := range paths {
		absPath, err := filepath.Abs(p)
		if err != nil {
			continue
		}
		displayPath := pathRelativeOrAbs(absPath, absRoot)

		// Cache lookup. The cache key is computed from absPath/absRoot —
		// stable across machines via the relative-path component.
		if cached, ok := cache.LoadCached(absPath, absRoot); ok {
			fr := fileResultFromCachedDict(cached, absPath, displayPath)
			perFile = append(perFile, fr)
			continue
		}

		ext := strings.ToLower(filepath.Ext(p))
		var result FileResult
		switch ext {
		case ".py":
			result = ExtractPython(absPath, displayPath)
		case ".java":
			result = ExtractJava(absPath, displayPath)
		case ".js", ".jsx", ".mjs":
			result = ExtractJavaScript(absPath, displayPath)
		default:
			// Silently skip unknown extensions — matches Python's dispatch miss.
			continue
		}

		if result.Error == "" {
			if dict, err := fileResultToCachedDict(result); err == nil {
				_ = cache.SaveCached(absPath, dict, absRoot)
			}
		}
		perFile = append(perFile, result)
	}

	allNodes := []Node{}
	allEdges := []Edge{}
	for _, fr := range perFile {
		allNodes = append(allNodes, fr.Nodes...)
		allEdges = append(allEdges, fr.Edges...)
	}

	// Cross-file imports. Each pass returns supplemental edges; we append
	// them to the running list.
	pyEdges := ResolveCrossFilePythonImports(perFile)
	allEdges = append(allEdges, pyEdges...)

	javaEdges := ResolveCrossFileJavaImports(perFile)
	allEdges = append(allEdges, javaEdges...)

	jsEdges := ResolveCrossFileJavaScriptImports(perFile)
	allEdges = append(allEdges, jsEdges...)

	// Cross-file calls: resolve each unresolved RawCall against a global
	// label-to-nid index. The lookup key is the same one each per-file
	// extractor used (lowercased label, stripped of "()" and leading ".").
	globalLabelToNID := map[string]string{}
	for _, n := range allNodes {
		key := strings.ToLower(strings.TrimLeft(strings.Trim(n.Label, "()"), "."))
		if key == "" {
			continue
		}
		globalLabelToNID[key] = n.ID
	}
	existingPairs := map[[2]string]struct{}{}
	for _, e := range allEdges {
		existingPairs[[2]string{e.Source, e.Target}] = struct{}{}
	}
	for _, fr := range perFile {
		for _, rc := range fr.RawCalls {
			if rc.Callee == "" {
				continue
			}
			tgt, ok := globalLabelToNID[strings.ToLower(rc.Callee)]
			if !ok || tgt == rc.CallerNID {
				continue
			}
			pair := [2]string{rc.CallerNID, tgt}
			if _, dup := existingPairs[pair]; dup {
				continue
			}
			existingPairs[pair] = struct{}{}
			allEdges = append(allEdges, Edge{
				Source:          rc.CallerNID,
				Target:          tgt,
				Relation:        "calls",
				Confidence:      "INFERRED",
				ConfidenceScore: edgeWeightFractional,
				SourceFile:      rc.SourceFile,
				SourceLocation:  rc.SourceLocation,
				Weight:          edgeWeight,
			})
		}
	}

	return &Result{
		Nodes:        allNodes,
		Edges:        allEdges,
		InputTokens:  0,
		OutputTokens: 0,
	}, nil
}

// inferCacheRoot mirrors Python's logic: empty paths → ".", single path →
// parent dir, N paths → longest common path prefix component-wise.
func inferCacheRoot(paths []string, override string) string {
	if override != "" {
		return override
	}
	if len(paths) == 0 {
		return "."
	}
	if len(paths) == 1 {
		dir := filepath.Dir(paths[0])
		if dir == "" {
			return "."
		}
		return dir
	}
	parts := make([][]string, len(paths))
	min := -1
	for i, p := range paths {
		parts[i] = splitPathParts(p)
		if min == -1 || len(parts[i]) < min {
			min = len(parts[i])
		}
	}
	commonLen := 0
	for i := 0; i < min; i++ {
		seg := parts[0][i]
		same := true
		for _, ps := range parts {
			if ps[i] != seg {
				same = false
				break
			}
		}
		if !same {
			break
		}
		commonLen++
	}
	if commonLen == 0 {
		return "."
	}
	return filepath.Join(parts[0][:commonLen]...)
}

func splitPathParts(p string) []string {
	clean := filepath.ToSlash(filepath.Clean(p))
	if clean == "." || clean == "" {
		return nil
	}
	parts := strings.Split(clean, "/")
	out := parts[:0]
	for _, seg := range parts {
		if seg == "" {
			continue
		}
		out = append(out, seg)
	}
	return out
}

func pathRelativeOrAbs(absPath, absRoot string) string {
	rel, err := filepath.Rel(absRoot, absPath)
	if err != nil {
		return absPath
	}
	if strings.HasPrefix(rel, "..") {
		return absPath
	}
	return filepath.ToSlash(rel)
}

// fileResultToCachedDict converts a FileResult into the JSON shape used
// by the cache (matches Python's per-file extraction dict).
func fileResultToCachedDict(fr FileResult) (map[string]any, error) {
	data, err := json.Marshal(fr)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// fileResultFromCachedDict rehydrates a FileResult from a cache hit.
// AbsolutePath / SourceFile / Suffix aren't serialized in cache — they're
// re-derived from the live path the orchestrator was handed.
func fileResultFromCachedDict(dict map[string]any, absPath, displayPath string) FileResult {
	data, _ := json.Marshal(dict)
	var fr FileResult
	_ = json.Unmarshal(data, &fr)
	fr.AbsolutePath = absPath
	fr.SourceFile = displayPath
	fr.Suffix = strings.ToLower(filepath.Ext(absPath))
	return fr
}
