package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Three-way merge of tasks.rec by task Id, for ptah fix -write during a
// conflicted git merge. Git merges lines, so two branches that each append a
// task conflict at end of file; merging by record, then by field, leaves only
// real conflicts: one field changed differently on both sides.

// ptah's markers carry an "(ptah)" label so fix can tell them from git's, which
// read "<<<<<<< ours" after git checkout --conflict=merge.
const (
	markOurs   = "<<<<<<< ours (ptah)\n"
	markSplit  = "=======\n"
	markTheirs = ">>>>>>> theirs (ptah)\n"
)

type recFile struct {
	header string // leading comment block
	desc   record
	tasks  []record
}

type mergeResult struct {
	text      string
	conflicts []string // "k7m2 Title", "schema", ...
	renamed   []string
}

// parseRecFile reads one of git's merge stages, a string rather than a file
// recsel could open. The header comment and descriptor have to survive the
// merge; comments between records don't.
func parseRecFile(s string) (recFile, error) {
	var f recFile
	lines := strings.SplitAfter(s, "\n")
	i := 0
	for i < len(lines) && (strings.HasPrefix(lines[i], "#") || strings.TrimSpace(lines[i]) == "") {
		i++
	}
	f.header = strings.TrimRight(strings.Join(lines[:i], ""), "\n")
	for _, r := range parseRecords(strings.Join(lines[i:], "")) {
		switch {
		case !strings.HasPrefix(r[0].name, "%"):
			f.tasks = append(f.tasks, r)
		case f.desc != nil:
			return f, errors.New("more than one record descriptor; ptah fix merges a single Task set")
		default:
			f.desc = r
		}
	}
	return f, nil
}

func merge3(base, ours, theirs recFile, pool *idPool) (mergeResult, error) {
	var res mergeResult
	var err error
	if theirs, res.renamed, err = renameCollisions(base, ours, theirs, pool); err != nil {
		return res, err
	}

	var b strings.Builder
	header := ours.header
	if header == "" {
		header = theirs.header
	}
	if header != "" {
		b.WriteString(header + "\n\n")
	}
	desc, ok := pick3(base.desc, ours.desc, theirs.desc, slices.Equal)
	if ok {
		b.WriteString(desc.String())
	} else {
		desc = ours.desc
		res.conflicts = append(res.conflicts, "schema (the %rec descriptor)")
		b.WriteString(markOurs + ours.desc.String() + markSplit + theirs.desc.String() + markTheirs)
	}

	// Single-valued fields merge as values; everything else as sets.
	single := append(strings.Fields(strings.Join(desc.all("%unique"), " ")), "Id")
	baseByID, oursByID, theirsByID := newGraph(base.tasks).byID, newGraph(ours.tasks).byID, newGraph(theirs.tasks).byID
	emit := func(text string) { b.WriteString("\n" + text) }

	for _, o := range ours.tasks {
		id := o.id()
		bt, inBase := baseByID[id]
		t, inTheirs := theirsByID[id]
		switch {
		case !inTheirs && !inBase: // added here
			emit(o.String())
		case !inTheirs && slices.Equal(o, bt): // deleted on theirs
		case !inTheirs:
			res.conflicts = append(res.conflicts, id+" (changed here, deleted on theirs)")
			emit(markOurs + o.String() + markSplit + markTheirs)
		default:
			text, fields := mergeRecord(bt, o, t, single)
			for _, f := range fields {
				res.conflicts = append(res.conflicts, id+" "+f)
			}
			emit(text)
		}
	}
	for _, t := range theirs.tasks {
		id := t.id()
		if _, inOurs := oursByID[id]; inOurs {
			continue
		}
		bt, inBase := baseByID[id]
		switch {
		case !inBase: // added on theirs
			emit(t.String())
		case slices.Equal(t, bt): // deleted here
		default:
			res.conflicts = append(res.conflicts, id+" (deleted here, changed on theirs)")
			emit(markOurs + markSplit + t.String() + markTheirs)
		}
	}
	res.text = b.String()
	return res, nil
}

// mergeRecord merges field by field, in ours' field order with fields new on
// theirs after. It returns the record text, with markers around any field
// both sides changed differently, and the names of those fields.
func mergeRecord(base, ours, theirs record, single []string) (string, []string) {
	var names []string
	for _, f := range slices.Concat(ours, theirs) {
		if !slices.Contains(names, f.name) {
			names = append(names, f.name)
		}
	}
	var b strings.Builder
	var conflicts []string
	for _, name := range names {
		vb, vo, vt := base.all(name), ours.all(name), theirs.all(name)
		if !slices.Contains(single, name) {
			b.WriteString(fields(name, mergeSet(vb, vo, vt)))
			continue
		}
		if v, ok := pick3(vb, vo, vt, slices.Equal); ok {
			b.WriteString(fields(name, v))
			continue
		}
		conflicts = append(conflicts, name)
		b.WriteString(markOurs + fields(name, vo) + markSplit + fields(name, vt) + markTheirs)
	}
	return b.String(), conflicts
}

// pick3 is the three-way rule for one value: whichever side changed it wins;
// both changing it differently is a conflict.
func pick3[T any](base, ours, theirs T, eq func(T, T) bool) (T, bool) {
	switch {
	case eq(ours, theirs), eq(theirs, base):
		return ours, true
	case eq(ours, base):
		return theirs, true
	}
	return ours, false
}

// mergeSet applies both sides' additions and removals; ours' order first.
func mergeSet(base, ours, theirs []string) []string {
	res := slices.DeleteFunc(slices.Clone(ours), func(v string) bool {
		return slices.Contains(base, v) && !slices.Contains(theirs, v)
	})
	for _, v := range theirs {
		if !slices.Contains(base, v) && !slices.Contains(res, v) {
			res = append(res, v)
		}
	}
	return res
}

// renameCollisions gives a fresh ID to each task both branches created with
// the same ID but different content. Theirs is renamed, along with every
// reference to it in theirs: since the ID isn't in base, every such
// reference was made on theirs and means theirs' task.
func renameCollisions(base, ours, theirs recFile, pool *idPool) (recFile, []string, error) {
	baseByID, oursByID := newGraph(base.tasks).byID, newGraph(ours.tasks).byID
	used := map[string]bool{}
	for _, f := range []recFile{base, ours, theirs} {
		for id := range newGraph(f.tasks).byID {
			used[id] = true
		}
	}
	var renamed []string
	tasks := slices.Clone(theirs.tasks)
	for _, t := range theirs.tasks {
		id := t.id()
		o, inOurs := oursByID[id]
		if _, inBase := baseByID[id]; inBase || !inOurs || slices.Equal(o, t) {
			continue
		}
		fresh, err := pool.fresh(func(id string) bool { return used[id] })
		if err != nil {
			return theirs, nil, err
		}
		used[fresh] = true
		for i, r := range tasks {
			tasks[i] = renameRefs(r, id, fresh)
		}
		renamed = append(renamed, fmt.Sprintf("rename %s → %s (both branches created %s)", id, fresh, id))
	}
	theirs.tasks = tasks
	return theirs, renamed, nil
}

func renameRefs(r record, from, to string) record {
	r = slices.Clone(r)
	for i, f := range r {
		if f.value == from && (f.name == "Id" || slices.Contains(relationFields, f.name)) {
			r[i].value = to
		}
	}
	return r
}

func fields(name string, values []string) string {
	var r record
	for _, v := range values {
		r = append(r, field{name, v})
	}
	return r.String()
}
