package main

import (
	"fmt"
	"slices"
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

// words splits name's values, joined, on whitespace: how a descriptor lists
// field names.
func (r record) words(name string) []string {
	return strings.Fields(strings.Join(r.all(name), " "))
}

// with returns a copy of r with name's first value set to value, appended if
// absent, removed if value is empty.
func (r record) with(name, value string) record {
	r = slices.Clone(r)
	i := slices.IndexFunc(r, func(f field) bool { return f.name == name })
	switch {
	case i < 0 && value != "":
		return append(r, field{name, value})
	case i < 0:
		return r
	case value == "":
		return slices.Delete(r, i, i+1)
	}
	r[i].value = value
	return r
}

// plus returns a copy of r with value added under name, after its fields.
func (r record) plus(name, value string) record {
	return append(slices.Clone(r), field{name, value})
}

// without returns a copy of r with every name field holding value removed.
func (r record) without(name, value string) record {
	return where(r, func(f field) bool { return f != field{name, value} })
}

// fieldNames lists the names recs use, each once, in order of appearance.
func fieldNames(recs ...record) []string {
	var names []string
	for _, f := range slices.Concat(recs...) {
		names = union(names, f.name)
	}
	return names
}

func (r record) String() string {
	var b strings.Builder
	for _, f := range r {
		fmt.Fprintf(&b, "%s: %s\n", f.name, strings.ReplaceAll(f.value, "\n", "\n+ "))
	}
	return b.String()
}

// parseRecords reads recsel output, which is normalized: one field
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

// dateFormats: ptah writes dateFormat, but recfix accepts any date getdate
// parses, so hand-written dates come in other shapes. These are the common
// ones; anything else sorts as undated.
var dateFormats = []string{dateFormat, time.RFC1123, time.RFC3339, time.DateTime, time.DateOnly}

// recDate parses a date field (Created, Closed) through the accepted formats,
// returning zero when it is empty or unreadable. A date without a zone is local.
func recDate(t record, name string) time.Time {
	for _, f := range dateFormats {
		if at, err := time.ParseInLocation(f, t.get(name), time.Local); err == nil {
			return at
		}
	}
	return time.Time{}
}

// closedAt is zero for undated closes, from before ptah stamped Closed.
func closedAt(t record) time.Time { return recDate(t, "Closed") }

// noteDateFormat leads each note: sortable, and short enough to read inline.
const noteDateFormat = "2006-01-02 15:04"

func newNote(text string) string {
	return time.Now().Format(noteDateFormat) + " " + text
}

// Accessors for the fields ptah gives meaning to. Any other field belongs to
// the user and only round-trips.
func (r record) id() string { return r.get("Id") }

func (r record) title() string { return r.get("Title") }

func (r record) status() string { return r.get("Status") }

func (r record) typ() string { return r.get("Type") }

func (r record) priority() string { return r.get("Priority") }

func (r record) parent() string { return r.get("Parent") }

func (r record) created() string { return r.get("Created") }

func (r record) closed() string { return r.get("Closed") }

func (r record) description() string { return r.get("Description") }

func (r record) labels() []string { return r.all("Label") }

func (r record) blockedBy() []string { return r.all("BlockedBy") }

func (r record) related() []string { return r.all("Related") }

func (r record) notes() []string { return r.all("Note") }

const textFilter = "use ptah search <text>, or -q on board"

// ownFields maps each field ptah gives meaning to onto where to go instead
// of a generic -f: set says how to change it, filter how search and
// board select it. One table, so a new own field can't get one hint and not the
// other.
var ownFields = map[string]struct{ set, filter string }{
	"Id":          {"IDs never change", "IDs are positional on show, mv and rm"},
	"Title":       {"pass the title as an argument", textFilter},
	"Status":      {"use ptah mv", "use -s"},
	"Type":        {"use -t", "use -t"},
	"Priority":    {"use -P", "use -P"},
	"Description": {"use -d", textFilter},
	"Label":       {"use -l (and -L on set)", "use -l"},
	"Parent":      {"use ptah link (or -p on add)", "use -p"},
	"BlockedBy":   {"use ptah link (or -b on add)", "ptah next already skips blocked tasks"},
	"Related":     {"use ptah link", "ptah has no filter for it"},
	"Created":     {"ptah sets it", "use -created"},
	"Closed":      {"ptah stamps it when the task closes; ptah edit can backdate it", "use -closed"},
	"Note":        {"use ptah note", "ptah has no filter for it"},
}
