// Package frontmatter reads the YAML frontmatter that opens a markdown file:
// the lines between a first "---" line and the next one.
//
// It scans line by line for top-level "key: value" pairs rather than parsing
// YAML. The tools read one key each, and nested values in other keys pass
// through untouched.
package frontmatter

import "strings"

const fence = "---\n"

// Split returns the frontmatter's lines, each ending in a newline, and the
// content after its closing "---". Content without frontmatter returns ""
// and all of content.
func Split(content string) (front, body string) {
	rest, ok := strings.CutPrefix(content, fence)
	if !ok {
		return "", content
	}
	end := strings.Index(rest, "\n"+fence)
	if end < 0 {
		return "", content
	}
	return rest[:end+1], rest[end+len("\n"+fence):]
}

// Get returns the value of key in front, as Split returns it, trimmed and
// without the quotes YAML allows around a value: bump: "minor" reads as
// minor. It returns "" if key isn't there.
func Get(front, key string) string {
	for line := range strings.Lines(front) {
		if v, ok := strings.CutPrefix(line, key+":"); ok {
			return unquote(strings.TrimSpace(v))
		}
	}
	return ""
}

func unquote(v string) string {
	if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
		return v[1 : len(v)-1]
	}
	return v
}
