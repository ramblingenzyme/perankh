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
	cases := []struct{ key, want string }{
		{"status", "accepted"},
		{"bump", "minor"},
		{"note", "quoted"},
		{"odd", "\"unbalanced'"},
		{"short", "\""},
		{"missing", ""},
	}
	for _, c := range cases {
		if got := Get(front, c.key); got != c.want {
			t.Errorf("Get(%q) = %q, want %q", c.key, got, c.want)
		}
	}
}
