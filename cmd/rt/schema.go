package main

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

type schema struct {
	statuses []string       // workflow order, as declared in the Status enum
	closed   int            // index of the first closed status
	types    []string       // nil when Type isn't an enum
	priority []string       // most urgent first; nil when Priority isn't an enum
	levels   map[string]int // type → %rt_level line, 0 at the top
}

// readTasks returns the Task descriptor and records in one recsel call.
func readTasks(path string) (desc record, tasks []record, err error) {
	out, err := tool("recsel", "-d", "-t", recType, path)
	if err != nil {
		return nil, nil, err
	}
	recs := parseRecords(out)
	if len(recs) == 0 || recs[0].get("%rec") == "" {
		return nil, nil, fmt.Errorf("%s: no %%rec: %s descriptor", path, recType)
	}
	return recs[0], recs[1:], nil
}

func readSchema(desc record) (schema, error) {
	var s schema
	var err error
	if s.statuses, err = enumValues(desc, "Status"); err != nil {
		return schema{}, err
	}
	if len(s.statuses) == 0 {
		return schema{}, errors.New("missing %type: Status enum ...")
	}
	if s.types, err = enumValues(desc, "Type"); err != nil {
		return schema{}, err
	}
	if s.priority, err = enumValues(desc, "Priority"); err != nil {
		return schema{}, err
	}

	closed := strings.TrimSpace(desc.get("%rt_closed"))
	s.closed = slices.Index(s.statuses, closed)
	if s.closed < 0 {
		return schema{}, fmt.Errorf("%%rt_closed: %q is not a Status value", closed)
	}
	if s.closed == 0 {
		return schema{}, fmt.Errorf("%%rt_closed: %q is the default for new tasks, so it must be open", closed)
	}

	s.levels = map[string]int{}
	for i, line := range desc.all("%rt_level") {
		for _, typ := range strings.Fields(line) {
			if !slices.Contains(s.types, typ) {
				return schema{}, fmt.Errorf("%%rt_level: %q is not a Type value", typ)
			}
			if _, dup := s.levels[typ]; dup {
				return schema{}, fmt.Errorf("%%rt_level: %q is on more than one level", typ)
			}
			s.levels[typ] = i
		}
	}
	return s, nil
}

// enumValues returns nil if the field has no %type.
func enumValues(desc record, name string) ([]string, error) {
	for _, t := range desc.all("%type") {
		names, def, _ := strings.Cut(t, " ")
		if !slices.Contains(strings.Split(names, ","), name) {
			continue
		}
		kind, values, _ := strings.Cut(strings.TrimSpace(def), " ")
		if kind != "enum" {
			return nil, fmt.Errorf("%s must be an enum", name)
		}
		return strings.Fields(enumComment.ReplaceAllString(values, " ")), nil
	}
	return nil, nil
}

// enumComment matches recutils' parenthesised comments between enum values.
var enumComment = regexp.MustCompile(`\([^)]*\)`)

func (s schema) rank(status string) int { return slices.Index(s.statuses, status) }

func (s schema) isClosed(status string) bool { return s.rank(status) >= s.closed }

// urgency ranks by declared Priority order; unset sorts after every value.
func (s schema) urgency(t record) int {
	if i := slices.Index(s.priority, t.priority()); i >= 0 {
		return i
	}
	return len(s.priority)
}

// checkPriority refuses a priority the schema can't rank: one outside the
// enum, or any at all in a file whose schema predates Priority.
func (s schema) checkPriority(p string) error {
	if p != "" && s.priority == nil {
		return errors.New("no Priority in the schema; add %type: Priority enum P0 P1 P2 P3 P4 to tasks.rec")
	}
	return oneOf("priority", p, s.priority)
}

// checkValues refuses enum values next brings in that the schema doesn't
// accept, naming the ones it does, which recfix's error doesn't. Values prev
// already had pass: a Priority from before the schema typed it still
// round-trips.
func (s schema) checkValues(prev, next record) error {
	added := func(get func(record) string) string {
		if v := get(next); v != get(prev) {
			return v
		}
		return ""
	}
	return errors.Join(
		oneOf("status", added(record.status), s.statuses),
		oneOf("type", added(record.typ), s.types),
		s.checkPriority(added(record.priority)))
}

// stampClosed keeps Closed in step with Status: stamped when a task closes,
// kept while it moves between closed statuses, dropped when it reopens. A
// Closed date already in next wins, so edit can backdate. Tasks closed
// before rt tracked this stay undated rather than get a wrong date.
func (s schema) stampClosed(prev, next record, now time.Time) record {
	switch {
	case !s.isClosed(next.status()):
		return next.with("Closed", "")
	case !s.isClosed(prev.status()) && next.closed() == "":
		return next.plus("Closed", now.Format(dateFormat))
	}
	return next
}
