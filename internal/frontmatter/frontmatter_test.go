package frontmatter

import "testing"

func TestSplit(t *testing.T) {
	cases := []struct{ content, front, body string }{
		{"---\nstatus: accepted\ndate: 2026-01-01\n---\n# Title\n", "status: accepted\ndate: 2026-01-01\n", "# Title\n"},
		{"# No frontmatter\n", "", "# No frontmatter\n"},
		{"---\nstatus: accepted\nnever closed\n", "", "---\nstatus: accepted\nnever closed\n"},
	}
	for _, c := range cases {
		front, body := Split(c.content)
		if front != c.front || body != c.body {
			t.Errorf("Split(%q) = %q, %q; want %q, %q", c.content, front, body, c.front, c.body)
		}
	}
}

func TestGet(t *testing.T) {
	front := "status: accepted\nbump: \"minor\"\nnote: 'quoted'\nodd: \"unbalanced'\nshort: \"\n"
	cases := []struct {
		key, want string
		ok        bool
	}{
		{"status", "accepted", true},
		{"bump", "minor", true},
		{"note", "quoted", true},
		{"odd", "\"unbalanced'", true},
		{"short", "\"", true},
		{"missing", "", false},
	}
	for _, c := range cases {
		if got, ok := Get(front, c.key); got != c.want || ok != c.ok {
			t.Errorf("Get(%q) = %q, %v; want %q, %v", c.key, got, ok, c.want, c.ok)
		}
	}
}
