package main

import (
	"fmt"
	"strings"
	"time"
)

type field struct{ name, value string }

// record keeps fields in file order; names repeat for multi-valued fields.
type record []field

func (r record) get(name string) string {
	if v := r.all(name); len(v) > 0 {
		return v[0]
	}
	return ""
}

func (r record) all(name string) []string {
	var vs []string
	for _, f := range r {
		if f.name == name {
			vs = append(vs, f.value)
		}
	}
	return vs
}

func (r record) String() string {
	var b strings.Builder
	for _, f := range r {
		fmt.Fprintf(&b, "%s: %s\n", f.name, strings.ReplaceAll(f.value, "\n", "\n+ "))
	}
	return b.String()
}

// parseRecords reads recsel/recinf output, which is normalized: one field
// per line, multiline values continued with "+ ".
func parseRecords(s string) []record {
	var recs []record
	var cur record
	for line := range strings.SplitSeq(s, "\n") {
		switch {
		case line == "":
			if cur != nil {
				recs = append(recs, cur)
				cur = nil
			}
		case strings.HasPrefix(line, "#"):
		case strings.HasPrefix(line, "+") && len(cur) > 0:
			cont := strings.TrimPrefix(strings.TrimPrefix(line, "+"), " ")
			cur[len(cur)-1].value += "\n" + cont
		default:
			name, value, _ := strings.Cut(line, ":")
			cur = append(cur, field{name, strings.TrimPrefix(value, " ")})
		}
	}
	if cur != nil {
		recs = append(recs, cur)
	}
	return recs
}

// dateFormat matches what recutils' %auto writes for Created.
const dateFormat = time.RFC1123Z

// Accessors for the fields rt gives meaning to. Any other field belongs to
// the user and only round-trips.
func (r record) id() string { return r.get("Id") }

func (r record) title() string { return r.get("Title") }

func (r record) status() string { return r.get("Status") }

func (r record) typ() string { return r.get("Type") }

func (r record) parent() string { return r.get("Parent") }

func (r record) created() string { return r.get("Created") }

func (r record) closed() string { return r.get("Closed") }

func (r record) description() string { return r.get("Description") }

func (r record) labels() []string { return r.all("Label") }

func (r record) blockedBy() []string { return r.all("BlockedBy") }

func (r record) related() []string { return r.all("Related") }
