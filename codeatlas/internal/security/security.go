// Package security implements the path-sandbox and label-sanitisation
// helpers described in PORTING_IMPLEMENTATION_SPEC.md section 2.
package security

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const maxLabelLen = 256

// SanitizeLabel strips ASCII control characters and truncates the input to
// 256 Unicode code points. nil/empty input returns "".
func SanitizeLabel(s string) string {
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		// Strip [\x00-\x1f] and \x7f. Match Python's _CONTROL_CHAR_RE exactly.
		if (r >= 0 && r <= 0x1f) || r == 0x7f {
			continue
		}
		b.WriteRune(r)
	}
	out := b.String()
	if utf8.RuneCountInString(out) > maxLabelLen {
		// Truncate to maxLabelLen runes, not bytes.
		count := 0
		for i := range out {
			if count == maxLabelLen {
				return out[:i]
			}
			count++
		}
	}
	return out
}

// ValidateGraphPath resolves path and verifies it stays inside base.
//
// If base is empty, walk upward from resolve(path) looking for a directory
// named "graphify-out"; use it as base. If none found, default base is
// resolve("graphify-out").
func ValidateGraphPath(path, base string) (string, error) {
	if path == "" {
		return "", fmt.Errorf("graph path is empty")
	}

	resolvedPath, err := resolveAbs(path)
	if err != nil {
		return "", err
	}

	if base == "" {
		base = inferBase(resolvedPath)
	}

	resolvedBase, err := resolveAbs(base)
	if err != nil {
		return "", err
	}
	if !pathExists(resolvedBase) {
		return "", fmt.Errorf("Graph base directory does not exist: %s. Run /graphify first to build the graph.", resolvedBase)
	}

	if !isUnderOrEqual(resolvedPath, resolvedBase) {
		return "", fmt.Errorf("Path '%s' escapes the allowed directory %s. Only paths inside graphify-out/ are permitted.", path, resolvedBase)
	}

	if !pathExists(resolvedPath) {
		return "", fmt.Errorf("Graph file not found: %s", resolvedPath)
	}

	return resolvedPath, nil
}

// inferBase walks upward from p looking for a directory named "graphify-out".
// Falls back to resolve("graphify-out") relative to CWD if none found.
func inferBase(p string) string {
	cur := p
	for {
		if filepath.Base(cur) == "graphify-out" {
			return cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	abs, _ := filepath.Abs("graphify-out")
	return abs
}

// resolveAbs returns the absolute, symlink-resolved path. If the path itself
// does not exist, walk upward to the nearest existing ancestor, resolve its
// symlinks, then re-attach the missing tail. This matches Python's
// Path.resolve() and ensures the prefix-check in ValidateGraphPath compares
// like-for-like (e.g. on macOS /var → /private/var) even when the leaf is
// missing — a real concern, since the "graph file not found" error is one
// of the cases this helper is designed to surface cleanly.
func resolveAbs(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return resolved, nil
	}
	cur := abs
	tail := ""
	for {
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			if tail == "" {
				return resolved, nil
			}
			return filepath.Join(resolved, tail), nil
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return abs, nil
		}
		tail = filepath.Join(filepath.Base(cur), tail)
		cur = parent
	}
}

func pathExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// isUnderOrEqual reports whether sub is base or a descendant of base.
func isUnderOrEqual(sub, base string) bool {
	if sub == base {
		return true
	}
	rel, err := filepath.Rel(base, sub)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	if strings.HasPrefix(rel, "..") {
		return false
	}
	return true
}
