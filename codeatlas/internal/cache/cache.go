// Package cache implements the per-file extraction cache described in
// PORTING_IMPLEMENTATION_SPEC.md section 4.
package cache

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// extractorVersion is mixed into the cache entry *filename* — never into
// FileHash. FileHash is parity-locked to Python's
// graphify.cache.file_hash (TestFileHash_GoldenTable), so changing it
// would break that golden. Versioning the filename instead fully
// invalidates entries written by an older binary without touching the
// hash contract. Bump whenever the per-file extraction output shape
// changes so stale entries don't mask new fields.
//
//	v2 — adds the optional Node.annotations attribute.
const extractorVersion = "v2"

// cacheEntryName is the on-disk filename for a cache entry: the
// content+path hash, the extractor version, then ".json".
func cacheEntryName(hash string) string {
	return hash + "." + extractorVersion + ".json"
}

// FileHash returns the SHA256 of (file_content || 0x00 || rel_path_string).
//
// rel_path is `path` made relative to `root` if possible, otherwise the
// resolved absolute path. The trailing path component makes hashes portable
// across machines while still distinguishing identical content at different
// relative locations.
//
// For .md files only, the YAML frontmatter (lines between leading "---" and
// the next "\n---") is stripped before hashing — this keeps metadata-only
// edits from invalidating the cache.
func FileHash(path, root string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		return "", fmt.Errorf("file_hash requires a file, got: %s", path)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}

	content := raw
	if strings.EqualFold(filepath.Ext(path), ".md") {
		content = stripMarkdownFrontmatter(raw)
	}

	rel := relPathForHash(path, root)

	h := sha256.New()
	h.Write(content)
	h.Write([]byte{0x00})
	h.Write([]byte(rel))
	return hex.EncodeToString(h.Sum(nil)), nil
}

// stripMarkdownFrontmatter strips a leading YAML frontmatter block, if any.
// If the file starts with "---", look for "\n---" beginning at byte 3; if
// found, return the slice starting at end + 4. Otherwise return content
// unchanged.
func stripMarkdownFrontmatter(content []byte) []byte {
	if len(content) < 3 || string(content[:3]) != "---" {
		return content
	}
	tail := content[3:]
	idx := strings.Index(string(tail), "\n---")
	if idx == -1 {
		return content
	}
	end := 3 + idx
	cut := end + 4
	if cut > len(content) {
		return content
	}
	return content[cut:]
}

// relPathForHash returns the path relative to root if possible, falling back
// to the resolved absolute path. Both are walked through symlinks first to
// match Python's Path.resolve().
func relPathForHash(path, root string) string {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	if r, err := filepath.EvalSymlinks(absPath); err == nil {
		absPath = r
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return absPath
	}
	if r, err := filepath.EvalSymlinks(absRoot); err == nil {
		absRoot = r
	}
	rel, err := filepath.Rel(absRoot, absPath)
	if err != nil || strings.HasPrefix(rel, "..") {
		return absPath
	}
	if rel == "." {
		return filepath.Base(absPath)
	}
	return rel
}

// CacheDir returns <root>/graphify-out/cache, creating it if needed.
func CacheDir(root string) (string, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	d := filepath.Join(absRoot, "graphify-out", "cache")
	if err := os.MkdirAll(d, 0o755); err != nil {
		return "", err
	}
	return d, nil
}

// LoadCached returns the cached extraction dict for `path` if the hash matches
// an existing entry. Read errors and JSON errors return (nil, false) — never
// raise.
func LoadCached(path, root string) (map[string]any, bool) {
	h, err := FileHash(path, root)
	if err != nil {
		return nil, false
	}
	dir, err := CacheDir(root)
	if err != nil {
		return nil, false
	}
	entry := filepath.Join(dir, cacheEntryName(h))
	data, err := os.ReadFile(entry)
	if err != nil {
		return nil, false
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, false
	}
	return out, true
}

// SaveCached writes `result` to
// <root>/graphify-out/cache/<hash>.<extractorVersion>.json.
//
// Atomic: writes to <entry>.tmp then renames. Falls back to copy+delete
// on Windows EACCES.
//
// No-op if `path` is not a regular file (defends against directory-typed
// source_file values from semantic fragments).
func SaveCached(path string, result map[string]any, root string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return nil
	}

	h, err := FileHash(path, root)
	if err != nil {
		return err
	}
	dir, err := CacheDir(root)
	if err != nil {
		return err
	}
	entry := filepath.Join(dir, cacheEntryName(h))
	tmp := entry + ".tmp"

	data, err := json.Marshal(result)
	if err != nil {
		return err
	}
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}

	if err := os.Rename(tmp, entry); err != nil {
		if errors.Is(err, fs.ErrPermission) {
			cpErr := copyFile(tmp, entry)
			_ = os.Remove(tmp)
			if cpErr != nil {
				return cpErr
			}
			return nil
		}
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}
