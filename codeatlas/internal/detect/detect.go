// Package detect implements the file-discovery walker described in
// PORTING_IMPLEMENTATION_SPEC.md section 5.
//
// Reduced-scope: Python, Java, and JavaScript source files only. Document,
// paper, image, and video buckets from the Python implementation are
// dropped — the Go port emits a single "code" bucket plus the
// sensitive-skip list and the .graphifyignore pattern count.
package detect

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Result is the detect output projected to the reduced-scope shape.
//
// Field names line up with the JSON keys used by the parity goldens
// (files.code, total_files, skipped_sensitive, graphifyignore_patterns).
// File ordering is filesystem-dependent within Files.Code; callers that
// need stable ordering should run the result through internal/canonical.
type Result struct {
	Files                  Buckets  `json:"files"`
	TotalFiles             int      `json:"total_files"`
	SkippedSensitive       []string `json:"skipped_sensitive"`
	GraphifyignorePatterns int      `json:"graphifyignore_patterns"`
}

// Buckets is the file-type → path-list map. The Go port populates only the
// "code" bucket, but the wrapping object is kept so the JSON shape matches
// Python's projected output.
type Buckets struct {
	Code []string `json:"code"`
}

// Options for Detect; defaults are zero-valued.
type Options struct {
	FollowSymlinks bool
}

// _SKIP_DIRS are directory names that detect must never descend into.
var skipDirs = map[string]struct{}{
	"venv": {}, ".venv": {}, "env": {}, ".env": {},
	"node_modules": {}, "__pycache__": {}, ".git": {},
	"dist": {}, "build": {}, "target": {}, "out": {},
	"site-packages": {}, "lib64": {},
	".pytest_cache": {}, ".mypy_cache": {}, ".ruff_cache": {},
	".tox": {}, ".eggs": {},
	"graphify-out": {}, // never re-scan our own output (#524)
}

// _SKIP_FILES — filenames silently skipped (large generated lockfiles).
var skipFiles = map[string]struct{}{
	"package-lock.json": {}, "yarn.lock": {}, "pnpm-lock.yaml": {},
	"Cargo.lock": {}, "poetry.lock": {}, "Gemfile.lock": {},
	"composer.lock": {}, "go.sum": {}, "go.work.sum": {},
}

// codeExtensions in scope for the Go reduced port — Python, Java, and
// JavaScript. JS suffixes match Python's CODE_EXTENSIONS
// (graphify/detect.py:21) intersected with `_DISPATCH`
// (graphify/extract.py:3327-3329). `.cjs` is omitted because Python's
// CODE_EXTENSIONS doesn't list it; including it here would emit files
// Python's detector skipped and break detect parity.
var codeExtensions = map[string]struct{}{
	".py":   {},
	".java": {},
	".js":   {},
	".jsx":  {},
	".mjs":  {},
}

// Sensitive-file regexes match against the filename only (path.Base).
var sensitivePatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)(^|[\\/])\.(env|envrc)(\.|$)`),
	regexp.MustCompile(`(?i)\.(pem|key|p12|pfx|cert|crt|der|p8)$`),
	regexp.MustCompile(`(?i)(credential|secret|passwd|password|token|private_key)`),
	regexp.MustCompile(`(id_rsa|id_dsa|id_ecdsa|id_ed25519)(\.pub)?$`),
	regexp.MustCompile(`(?i)(\.netrc|\.pgpass|\.htpasswd)$`),
	regexp.MustCompile(`(?i)(aws_credentials|gcloud_credentials|service.account)`),
}

// isNoiseDir reports whether a directory name should be pruned during walk.
// Hidden directories (starting with ".") are handled by the caller.
func isNoiseDir(name string) bool {
	if _, ok := skipDirs[name]; ok {
		return true
	}
	if strings.HasSuffix(name, "_venv") || strings.HasSuffix(name, "_env") {
		return true
	}
	if strings.HasSuffix(name, ".egg-info") {
		return true
	}
	return false
}

func isSensitive(name string) bool {
	for _, p := range sensitivePatterns {
		if p.MatchString(name) {
			return true
		}
	}
	return false
}

// Detect walks root and returns the reduced-scope detect result.
//
// Side effects: reads root and any .graphifyignore files encountered while
// walking upward to the .git boundary. No writes.
//
// Symlinks: by default not followed; with Options.FollowSymlinks the walker
// detects ancestor cycles via realpath comparison and prunes them.
func Detect(root string, opts Options) (Result, error) {
	res := Result{Files: Buckets{Code: []string{}}, SkippedSensitive: []string{}}

	absRoot, err := filepath.Abs(root)
	if err != nil {
		return res, err
	}
	if r, err := filepath.EvalSymlinks(absRoot); err == nil {
		absRoot = r
	}

	patterns, err := loadGraphifyignore(absRoot)
	if err != nil {
		return res, err
	}
	res.GraphifyignorePatterns = len(patterns)

	memoryDir := filepath.Join(absRoot, "graphify-out", "memory")

	scanRoots := []string{absRoot}
	if info, err := os.Stat(memoryDir); err == nil && info.IsDir() {
		scanRoots = append(scanRoots, memoryDir)
	}

	seen := map[string]struct{}{}
	all := []string{}

	for _, scanRoot := range scanRoots {
		inMemoryTree := pathStartsWith(scanRoot, memoryDir)
		err := walkDir(scanRoot, opts.FollowSymlinks, func(path string, d fs.DirEntry) error {
			if d.IsDir() {
				name := d.Name()
				// Always descend into the scan root itself.
				if path == scanRoot {
					return nil
				}
				if !inMemoryTree {
					if strings.HasPrefix(name, ".") || isNoiseDir(name) {
						return fs.SkipDir
					}
					if isIgnored(path, absRoot, patterns) {
						return fs.SkipDir
					}
				}
				return nil
			}
			name := d.Name()
			if _, skip := skipFiles[name]; skip {
				return nil
			}
			if _, dup := seen[path]; dup {
				return nil
			}
			seen[path] = struct{}{}
			all = append(all, path)
			return nil
		})
		if err != nil {
			return res, err
		}
	}

	convertedDir := filepath.Join(absRoot, "graphify-out", "converted")

	for _, p := range all {
		inMemory := pathStartsWith(p, memoryDir)
		name := filepath.Base(p)
		if !inMemory {
			if strings.HasPrefix(name, ".") {
				continue
			}
			if pathStartsWith(p, convertedDir) {
				continue
			}
		}
		if isIgnored(p, absRoot, patterns) {
			continue
		}
		if isSensitive(name) {
			rel := relOrAbs(p, absRoot)
			res.SkippedSensitive = append(res.SkippedSensitive, rel)
			continue
		}
		ext := strings.ToLower(filepath.Ext(name))
		if _, isCode := codeExtensions[ext]; !isCode {
			continue
		}
		res.Files.Code = append(res.Files.Code, relOrAbs(p, absRoot))
	}

	res.TotalFiles = len(res.Files.Code)
	return res, nil
}

// walkDir is filepath.WalkDir with optional symlink-following + cycle pruning.
func walkDir(root string, followSymlinks bool, fn func(path string, d fs.DirEntry) error) error {
	if !followSymlinks {
		return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				if d != nil && d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			return fn(path, d)
		})
	}

	// Symlink-following walker with cycle detection. Track real paths of
	// directories we've already entered; prune any that match an ancestor's
	// realpath (loop) or one we've visited (avoid double-counting).
	seenReal := map[string]struct{}{}
	var walk func(path string) error
	walk = func(path string) error {
		info, err := os.Stat(path)
		if err != nil {
			return nil
		}
		if !info.IsDir() {
			d := fs.FileInfoToDirEntry(info)
			return fn(path, d)
		}
		real, err := filepath.EvalSymlinks(path)
		if err == nil {
			if _, dup := seenReal[real]; dup {
				return nil
			}
			seenReal[real] = struct{}{}
		}
		d := fs.FileInfoToDirEntry(info)
		if err := fn(path, d); err != nil {
			if err == fs.SkipDir {
				return nil
			}
			return err
		}
		entries, err := os.ReadDir(path)
		if err != nil {
			return nil
		}
		for _, e := range entries {
			if err := walk(filepath.Join(path, e.Name())); err != nil {
				return err
			}
		}
		return nil
	}
	return walk(root)
}

// pathStartsWith reports whether p == prefix or p is a descendant of prefix.
// Both arguments must already be absolute (caller's responsibility).
func pathStartsWith(p, prefix string) bool {
	if prefix == "" {
		return false
	}
	if p == prefix {
		return true
	}
	withSep := prefix
	if !strings.HasSuffix(withSep, string(filepath.Separator)) {
		withSep += string(filepath.Separator)
	}
	return strings.HasPrefix(p, withSep)
}

// relOrAbs returns p relative to root if possible, else the absolute p.
func relOrAbs(p, root string) string {
	rel, err := filepath.Rel(root, p)
	if err != nil || strings.HasPrefix(rel, "..") {
		return p
	}
	return rel
}
