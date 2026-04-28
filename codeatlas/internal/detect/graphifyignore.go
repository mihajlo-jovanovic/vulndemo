package detect

import (
	"os"
	"path/filepath"
	"strings"
)

// ignorePattern is a single .graphifyignore pattern paired with its anchor
// directory (the directory the .graphifyignore lives in). Matching is
// attempted relative to both the scan root and the anchor.
type ignorePattern struct {
	anchor  string
	pattern string
}

// loadGraphifyignore reads .graphifyignore from root and walks upward to the
// nearest .git directory (inclusive: that directory is the last one read).
// Patterns are returned with their anchor dir for two-level matching.
func loadGraphifyignore(absRoot string) ([]ignorePattern, error) {
	patterns := []ignorePattern{}
	current := absRoot
	for {
		ignoreFile := filepath.Join(current, ".graphifyignore")
		if data, err := os.ReadFile(ignoreFile); err == nil {
			for _, line := range strings.Split(string(data), "\n") {
				line = strings.TrimSpace(line)
				if line == "" || strings.HasPrefix(line, "#") {
					continue
				}
				patterns = append(patterns, ignorePattern{anchor: current, pattern: line})
			}
		}
		// Stop once we've processed the .git boundary.
		if _, err := os.Stat(filepath.Join(current, ".git")); err == nil {
			break
		}
		parent := filepath.Dir(current)
		if parent == current {
			break
		}
		current = parent
	}
	return patterns, nil
}

// isIgnored reports whether path matches any of the loaded patterns.
//
// Each pattern is checked against:
//   - the path relative to the scan root
//   - the path relative to the anchor dir (if different)
//
// And within each relative form: the full string, each path segment, and
// every prefix of segments — matching Python's per-segment fnmatch logic.
func isIgnored(path, root string, patterns []ignorePattern) bool {
	if len(patterns) == 0 {
		return false
	}
	name := filepath.Base(path)
	for _, ip := range patterns {
		p := strings.Trim(ip.pattern, "/")
		if p == "" {
			continue
		}

		if rel, err := filepath.Rel(root, path); err == nil && !strings.HasPrefix(rel, "..") {
			rel = filepath.ToSlash(rel)
			if matchesPattern(rel, name, p) {
				return true
			}
		}

		if ip.anchor != root {
			if relA, err := filepath.Rel(ip.anchor, path); err == nil && !strings.HasPrefix(relA, "..") {
				relA = filepath.ToSlash(relA)
				if matchesPattern(relA, name, p) {
					return true
				}
			}
		}
	}
	return false
}

// matchesPattern is the Python _matches helper: full match, basename match,
// per-segment match, plus per-prefix-of-segments match.
func matchesPattern(rel, name, pattern string) bool {
	if matched, _ := filepath.Match(pattern, rel); matched {
		return true
	}
	if matched, _ := filepath.Match(pattern, name); matched {
		return true
	}
	parts := strings.Split(rel, "/")
	for i, part := range parts {
		if matched, _ := filepath.Match(pattern, part); matched {
			return true
		}
		prefix := strings.Join(parts[:i+1], "/")
		if matched, _ := filepath.Match(pattern, prefix); matched {
			return true
		}
	}
	return false
}
