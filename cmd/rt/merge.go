package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Three-way merge of tasks.rec by task Id, for rt fix -write during a
// conflicted git merge. Git merges lines, so two branches that each append a
// task conflict at end of file; merging by record, then by field, leaves only
// real conflicts: one field changed differently on both sides.

const (
	markOurs   = "<<<<<<< ours\n"
	markSplit  = "=======\n"
	markTheirs = ">>>>>>> theirs\n"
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

// resolveMerge merges tasks.rec by record if git left it conflicted. It does
// nothing once rt's own markers replace git's: git keeps the stages until the
// file is added, and merging from them again would discard every edit since,
// hand resolutions included.
func resolveMerge(path string, out io.Writer) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if !hasGitMarkers(string(data)) {
		return nil
	}
	stages, merging, err := mergeStages(filepath.Dir(path))
	if err != nil || !merging {
		return err
	}
	var files [3]recFile
	for i, s := range stages {
		if files[i], err = parseRecFile(s); err != nil {
			return err
		}
	}
	res, err := merge3(files[0], files[1], files[2])
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(res.text), 0o644); err != nil {
		return err
	}
	printLines(out, res.renamed)
	if len(res.conflicts) > 0 {
		return fmt.Errorf("merged by record; resolve these by hand, then run rt fix again:\n  %s",
			strings.Join(res.conflicts, "\n  "))
	}
	fmt.Fprintln(out, "merged tasks.rec by record")
	return nil
}

// hasGitMarkers tells git's conflict markers from rt's, which say "ours".
func hasGitMarkers(s string) bool {
	for line := range strings.Lines(s) {
		if strings.HasPrefix(line, "<<<<<<<") && line != markOurs {
			return true
		}
	}
	return false
}

// conflictMarkers returns the line numbers of conflict-start markers.
func conflictMarkers(s string) []string {
	var lines []string
	n := 0
	for line := range strings.Lines(s) {
		n++
		if strings.HasPrefix(line, "<<<<<<<") {
			lines = append(lines, fmt.Sprint(n))
		}
	}
	return lines
}

// mergeStages reads git's three index stages for tasks.rec. ok is false when
// no merge is in progress for it, or there is no git at all.
func mergeStages(dir string) (stages [3]string, ok bool, err error) {
	unmerged, err := tool("git", "-C", dir, "ls-files", "-u", "--", dbFile)
	if err != nil || unmerged == "" {
		return stages, false, nil
	}
	for i := range stages {
		stages[i], err = tool("git", "-C", dir, "show", fmt.Sprintf(":%d:./%s", i+1, dbFile))
		// Stage 1 is missing when both branches added the file: empty base.
		if err != nil && i > 0 {
			return stages, false, err
		}
	}
	return stages, true, nil
}

// parseRecFile reads a committed tasks.rec directly, not through recsel: the
// header comment and descriptor have to survive the merge. Comments between
// records don't.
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
			return f, errors.New("more than one record descriptor; rt fix merges a single Task set")
		default:
			f.desc = r
		}
	}
	return f, nil
}

func merge3(base, ours, theirs recFile) (mergeResult, error) {
	var res mergeResult
	var err error
	if theirs, res.renamed, err = renameCollisions(base, ours, theirs); err != nil {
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
	single := append(strings.Fields(desc.get("%unique")), "Id")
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
func renameCollisions(base, ours, theirs recFile) (recFile, []string, error) {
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
		fresh, err := freshID(func(id string) bool { return used[id] })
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

// dedupe plans repairs for duplicate IDs a merge git completed cleanly,
// where nothing records which branch each copy came from. Only cases that
// need no judgment: identical copies collapse to one, and distinct copies of
// an ID nothing references get fresh IDs. If any duplicated ID is referenced,
// it plans nothing: after the merge, no file says which copy a link meant.
// The returned db reads the file without validating it, since duplicates
// fail recfix.
func dedupe(path string) (*db, []step, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	f, err := parseRecFile(string(data))
	if err != nil {
		return nil, nil, err
	}

	positions := map[string][]int{}
	for i, t := range f.tasks {
		positions[t.id()] = append(positions[t.id()], i)
	}
	g := newGraph(f.tasks)

	type placed struct {
		pos int
		step
	}
	var planned []placed
	var blocked []string
	for id, ps := range positions {
		if len(ps) < 2 {
			continue
		}
		if refs := g.linkedFrom(id); len(refs) > 0 {
			blocked = append(blocked, fmt.Sprintf("duplicate ID %s is referenced by %s: rename one copy by hand",
				id, strings.Join(refs, ", ")))
			continue
		}
		for _, p := range ps[1:] {
			n := fmt.Sprint(p)
			if slices.Equal(f.tasks[p], f.tasks[ps[0]]) {
				planned = append(planned, placed{p, step{"remove identical copy of " + id, func(tx *db) error {
					_, err := tx.rec("recdel", "--force", "-n", n)
					return err
				}}})
				continue
			}
			fresh, err := freshID(func(id string) bool { return len(positions[id]) > 0 })
			if err != nil {
				return nil, nil, err
			}
			positions[fresh] = []int{p}
			desc := fmt.Sprintf("rename duplicate %s → %s (%s)", id, fresh, f.tasks[p].title())
			planned = append(planned, placed{p, step{desc, func(tx *db) error {
				_, err := tx.rec("recset", "--force", "-n", n, "-f", "Id", "-s", fresh)
				return err
			}}})
		}
	}
	if len(blocked) > 0 {
		slices.Sort(blocked)
		return nil, nil, errors.New(strings.Join(blocked, "\n"))
	}
	if len(planned) == 0 {
		return nil, nil, nil
	}

	s, err := readSchema(path)
	if err != nil {
		return nil, nil, err
	}
	// Last position first: deleting a record shifts the ones after it.
	slices.SortFunc(planned, func(a, b placed) int { return b.pos - a.pos })
	steps := make([]step, len(planned))
	for i, p := range planned {
		steps[i] = p.step
	}
	return newDB(path, f.tasks, s), steps, nil
}
