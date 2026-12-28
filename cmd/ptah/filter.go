package main

import (
	"errors"
	"flag"
	"fmt"
	"slices"
	"strings"
	"time"
)

// filter is search's task selection.
type filter struct {
	all                       bool
	status                    string // set, it overrides all
	typ, parent, priority     string
	q                         string // text in the title or description
	labels                    listFlag
	fields                    fieldFilter
	created, closed           string
	createdRange, closedRange dateRange
}

func filterFlags(fl *flag.FlagSet, d *db) *filter {
	f := &filter{}
	fl.BoolVar(&f.all, "a", false, "include closed tasks")
	fl.StringVar(&f.status, "s", "", choices("only this status", strings.Join(d.statuses, ", "))+", closed or not")
	fl.StringVar(&f.typ, "t", "", choices("only this type", strings.Join(d.types, ", ")))
	fl.Var(&f.labels, "l", "only tasks with this label (repeatable: all must match)")
	fl.StringVar(&f.parent, "p", "", "only direct children of this task")
	fl.StringVar(&f.priority, "P", "", choices("only this priority", d.priorityValues()))
	fl.Var(&f.fields, "f", "only tasks whose field equals this (Name=value, repeatable: same name is any-of, different names all must match)")
	fl.StringVar(&f.created, "created", "", "only tasks created in this date range: YYYY-MM-DD, or start..end with either side open")
	fl.StringVar(&f.closed, "closed", "", "only tasks closed in this date range (tasks with no Closed date are excluded)")
	return f
}

// check rejects values that could only match nothing: a typo deserves an
// error, not an empty list.
func (f *filter) check(d *db) error {
	var parentErr, createdErr, closedErr error
	if f.parent != "" {
		_, parentErr = d.task(f.parent)
	}
	f.createdRange, createdErr = parseRange("-created", f.created)
	f.closedRange, closedErr = parseRange("-closed", f.closed)
	return errors.Join(oneOf("status", f.status, d.statuses), oneOf("type", f.typ, d.types), d.checkPriority(f.priority), parentErr,
		d.checkFieldFilter(f.fields), createdErr, closedErr)
}

func (f *filter) match(d *db, t record) bool {
	return (t.status() == f.status || f.status == "" && (f.all || !d.isClosed(t.status()))) &&
		(f.typ == "" || t.typ() == f.typ) &&
		(f.parent == "" || t.parent() == f.parent) &&
		(f.priority == "" || t.priority() == f.priority) &&
		strings.Contains(strings.ToLower(t.title()+"\n"+t.description()), strings.ToLower(f.q)) &&
		!slices.ContainsFunc(f.labels, func(l string) bool { return !slices.Contains(t.labels(), l) }) &&
		f.fields.match(t) &&
		f.createdRange.has(t, "Created") &&
		f.closedRange.has(t, "Closed")
}

// fieldFilter is -f's Name=value list. Values under one name are alternatives
// (any matches), across names all must match.
type fieldFilter []field

func (ff *fieldFilter) String() string { return "" }
func (ff *fieldFilter) Set(v string) error {
	name, value, _ := strings.Cut(v, "=")
	*ff = append(*ff, field{name: name, value: value})
	return nil
}

// match reports whether t satisfies every field constraint. Repeating one
// name is any-of (an OR); different names all must match.
func (ff fieldFilter) match(t record) bool {
	byName := map[string][]string{}
	for _, want := range ff {
		byName[want.name] = append(byName[want.name], want.value)
	}
	for name, values := range byName {
		have := t.all(name)
		if !slices.ContainsFunc(values, func(v string) bool { return slices.Contains(have, v) }) {
			return false
		}
	}
	return true
}

// parseRange turns a "", "date", or "start..end" flag into an inclusive range.
// The end is stored as the next day, so a whole day matches without a time.
func parseRange(flag, v string) (r dateRange, err error) {
	start, end, found := strings.Cut(v, "..")
	if !found {
		end = start
	}
	day := func(s string, plus int) time.Time {
		if s == "" {
			return time.Time{}
		}
		at, perr := time.ParseInLocation(time.DateOnly, s, time.Local)
		if perr != nil {
			err = fmt.Errorf("%s: want YYYY-MM-DD or start..end, got %q", flag, v)
		}
		return at.AddDate(0, 0, plus)
	}
	r.from, r.until = day(start, 0), day(end, 1)
	return r, err
}

// dateRange is a [from, until) window; zero bounds are open.
type dateRange struct{ from, until time.Time }

func (r dateRange) open() bool { return r.from.IsZero() && r.until.IsZero() }

// has reports whether t's named date field falls in the range. An open range
// matches anything; a bounded one excludes a task missing that date.
func (r dateRange) has(t record, name string) bool {
	if r.open() {
		return true
	}
	at := recDate(t, name)
	if at.IsZero() {
		return false
	}
	return (r.from.IsZero() || !at.Before(r.from)) && (r.until.IsZero() || at.Before(r.until))
}
