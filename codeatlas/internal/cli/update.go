package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/mihajlo-jovanovic/codeatlas/internal/build"
	"github.com/mihajlo-jovanovic/codeatlas/internal/canonical"
	"github.com/mihajlo-jovanovic/codeatlas/internal/detect"
	"github.com/mihajlo-jovanovic/codeatlas/internal/extract"
)

// RunUpdateFromArgs runs the AST-only refresh pipeline (detect → extract →
// build) and writes graphify-out/graph.json under the resolved root. See
// FEATURE_EXPOSE_UPDATE_CLI_SPEC.md for the full surface.
func RunUpdateFromArgs(args []string, stdout, stderr io.Writer) int {
	var positional string
	followSymlinks := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch a {
		case "--help", "-h":
			fmt.Fprintln(stdout, "Usage: codeatlas update [<path>] [--follow-symlinks]")
			return 0
		case "--follow-symlinks":
			followSymlinks = true
		default:
			if positional == "" {
				positional = a
			} else {
				fmt.Fprintf(stderr, "error: unexpected argument %q\n", a)
				return 2
			}
		}
	}

	root := resolveUpdateRoot(positional)
	absRoot, err := filepath.Abs(root)
	if err != nil {
		fmt.Fprintf(stderr, "error: %s\n", err.Error())
		return 1
	}
	if _, err := os.Stat(absRoot); err != nil {
		if os.IsNotExist(err) {
			fmt.Fprintf(stderr, "error: path not found: %s\n", root)
			return 1
		}
		fmt.Fprintf(stderr, "error: %s\n", err.Error())
		return 1
	}
	if r, err := filepath.EvalSymlinks(absRoot); err == nil {
		absRoot = r
	}

	res, err := detect.Detect(absRoot, detect.Options{FollowSymlinks: followSymlinks})
	if err != nil {
		fmt.Fprintf(stderr, "error: %s\n", err.Error())
		return 1
	}
	if len(res.Files.Code) == 0 {
		fmt.Fprintln(stdout, "[codeatlas] No code files found - nothing to rebuild.")
		return 1
	}

	absPaths := make([]string, 0, len(res.Files.Code))
	for _, p := range res.Files.Code {
		absPaths = append(absPaths, filepath.Join(absRoot, p))
	}

	extracted, err := extract.Extract(absPaths, absRoot)
	if err != nil {
		fmt.Fprintf(stderr, "error: %s\n", err.Error())
		return 1
	}

	extraction, err := extractionToMap(extracted)
	if err != nil {
		fmt.Fprintf(stderr, "error: %s\n", err.Error())
		return 1
	}

	g := build.BuildFromJSON(extraction, false)
	nodeCount := g.NumNodes()
	edgeCount := g.NumEdges()

	graphRaw, err := json.Marshal(g)
	if err != nil {
		fmt.Fprintf(stderr, "error: %s\n", err.Error())
		return 1
	}
	dec := json.NewDecoder(bytes.NewReader(graphRaw))
	dec.UseNumber()
	var parsed any
	if err := dec.Decode(&parsed); err != nil {
		fmt.Fprintf(stderr, "error: %s\n", err.Error())
		return 1
	}
	canonBytes, err := canonical.Normalize(parsed, canonical.Default(absRoot))
	if err != nil {
		fmt.Fprintf(stderr, "error: %s\n", err.Error())
		return 1
	}

	outDir := filepath.Join(absRoot, "graphify-out")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		fmt.Fprintf(stderr, "error: %s\n", err.Error())
		return 1
	}
	if err := writeGraphJSON(outDir, canonBytes); err != nil {
		fmt.Fprintf(stderr, "error: %s\n", err.Error())
		return 1
	}

	rootPointer := filepath.Join(outDir, ".graphify_root")
	if err := os.WriteFile(rootPointer, []byte(absRoot), 0o644); err != nil {
		fmt.Fprintf(stderr, "error: %s\n", err.Error())
		return 1
	}

	if err := os.Remove(filepath.Join(outDir, "needs_update")); err != nil && !os.IsNotExist(err) {
		// best-effort; ignore non-existence, surface other errors silently
	}

	fmt.Fprintf(stdout, "[codeatlas] Rebuilt: %d nodes, %d edges in %s\n", nodeCount, edgeCount, outDir)
	return 0
}

// resolveUpdateRoot picks the scan root per spec: CLI arg > .graphify_root
// pointer > ".".
func resolveUpdateRoot(positional string) string {
	if positional != "" {
		return positional
	}
	pointer := filepath.Join("graphify-out", ".graphify_root")
	if data, err := os.ReadFile(pointer); err == nil {
		s := string(data)
		if s != "" {
			return s
		}
	}
	return "."
}

// extractionToMap round-trips an *extract.Result through JSON so build
// can consume it as a map[string]any (same trick as fileResultToCachedDict).
func extractionToMap(r *extract.Result) (map[string]any, error) {
	data, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var out map[string]any
	if err := dec.Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

// writeGraphJSON writes graph.json atomically: write tmp, then rename.
// On rename failure the tmp file is removed.
func writeGraphJSON(outDir string, data []byte) error {
	finalPath := filepath.Join(outDir, "graph.json")
	tmpPath := finalPath + ".tmp"
	if err := os.WriteFile(tmpPath, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, finalPath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}
