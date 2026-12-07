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
	levels   map[string]int // type → %rt_level line, 0 at the top
}

func readSchema(path string) (schema, error) {
	out, err := tool("recinf", "-d", "-t", recType, path)
	if err != nil {
		return schema{}, err
	}
	descs := parseRecords(out)
	if len(descs) == 0 {
		return schema{}, fmt.Errorf("no %%rec: %s descriptor", recType)
	}
	desc := descs[0]

	var s schema
	if s.statuses, err = enumValues(desc, "Status"); err != nil {
		return schema{}, err
	}
	if len(s.statuses) == 0 {
		return schema{}, errors.New("missing %type: Status enum ...")
	}
	if s.types, err = enumValues(desc, "Type"); err != nil {
		return schema{}, err
	}

	closed := strings.TrimSpace(desc.get("%rt_closed"))
	s.closed = slices.Index(s.statuses, closed)
	if s.closed < 0 {
		return schema{}, fmt.Errorf("%%rt_closed: %q is not a Status value", closed)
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

// stampClosed keeps Closed in step with Status: stamped when a task closes,
// kept while it moves between closed statuses, dropped when it reopens. A
// Closed date already in next wins, so edit can backdate. Tasks closed
// before rt tracked this stay undated rather than get a wrong date.
func (s schema) stampClosed(prev, next record, now time.Time) record {
	next = slices.Clone(next)
	switch {
	case !s.isClosed(next.status()):
		return slices.DeleteFunc(next, func(f field) bool { return f.name == "Closed" })
	case !s.isClosed(prev.status()) && next.closed() == "":
		return append(next, field{"Closed", now.Format(dateFormat)})
	}
	return next
}
