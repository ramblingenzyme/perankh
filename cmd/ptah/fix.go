package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ramblingenzyme/perankh/internal/cli"
)

// cmdFix reports every problem in tasks.rec. With -write it repairs what has
// one right answer: a conflicted git merge, duplicate IDs no link depends on,
// links to deleted tasks, and Closed dates on open tasks. Cycles and level
// breaks need a human to choose which link goes, so they're only reported.
func cmdFix(_ *db, args []string, out io.Writer) error {
	fl := newFlags("fix")
	write := fl.Bool("write", false, "repair what can be repaired")
	fl.Parse(args)
	if fl.NArg() > 0 {
		return cli.ErrUsage
	}
	path, err := findDB()
	if err != nil {
		return err
	}

	if *write {
		unlock, err := lockDB()
		if err != nil {
			return err
		}
		defer unlock()
		if err := resolveMerge(path, out); err != nil {
			return err
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if marks := conflictMarkers(string(data)); len(marks) > 0 {
		hint := "resolve by hand"
		if !*write {
			hint = "ptah fix -write during the merge resolves what it can"
		}
		return fmt.Errorf("unresolved conflict markers at %s:%s (%s)", dbFile, strings.Join(marks, ","), hint)
	}

	// Repairs are steps: applied with -write, listed without it.
	var preview []step
	repair := func(d *db, steps []step) error {
		if !*write {
			preview = append(preview, steps...)
			return nil
		}
		if len(steps) == 0 {
			return nil
		}
		return d.apply(steps, out)
	}

	dupDB, dupSteps, err := dedupe(path)
	if err != nil {
		return err
	}
	if err := repair(dupDB, dupSteps); err != nil {
		return err
	}

	d, err := loadDB(path)
	if err != nil {
		printPreview(out, preview)
		return err
	}
	dangling := d.unlinkSteps(func(id string) bool { return !d.has(id) })
	if err := repair(d, append(dangling, d.unclosedSteps()...)); err != nil {
		return err
	}
	if *write {
		if d, err = loadDB(path); err != nil {
			return err
		}
	}

	vs := d.violations(d.tasks)
	printLines(out, vs)
	printPreview(out, preview)
	switch {
	case len(vs) > 0 && *write:
		return fmt.Errorf("%d problem(s) need a human", len(vs))
	case len(vs) > 0:
		return fmt.Errorf("%d problem(s)", len(vs))
	case len(preview) == 0:
		fmt.Fprintln(out, "no problems")
	}
	return nil
}

// printPreview lists planned steps. A rename shows the ID this run drew;
// -write draws again.
func printPreview(out io.Writer, steps []step) {
	if len(steps) == 0 {
		return
	}
	fmt.Fprintln(out, "ptah fix -write would:")
	for _, s := range steps {
		fmt.Fprintln(out, "  "+s.desc)
	}
}

// unclosedSteps drops Closed from open tasks. ptah's own writes never leave
// one (see stampClosed); hand edits and merges can.
func (d *db) unclosedSteps() []step {
	var steps []step
	for _, t := range d.tasks {
		if id := t.id(); t.closed() != "" && !d.isClosed(t.status()) {
			steps = append(steps, step{
				fmt.Sprintf("clear Closed on %s (%s)", id, t.status()),
				func(tx *db) error { return tx.set(id, "-f", "Closed", "-d") },
			})
		}
	}
	return steps
}

// resolveMerge merges tasks.rec by record if git left it conflicted. It does
// nothing once ptah's own markers replace git's: git keeps the stages until the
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
	res, err := merge3(files[0], files[1], files[2], newIDPool(path))
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(res.text), 0o644); err != nil {
		return err
	}
	printLines(out, res.renamed)
	if len(res.conflicts) > 0 {
		return fmt.Errorf("merged by record; resolve these by hand, then run ptah fix again:\n  %s",
			strings.Join(res.conflicts, "\n  "))
	}
	fmt.Fprintln(out, "merged tasks.rec by record")
	return nil
}

// hasGitMarkers tells git's conflict markers from ptah's.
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
		return stages, false, nil //nolint:nilerr // no git, or not a git repo, means no merge to resolve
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

// dedupe plans repairs for duplicate IDs a merge git completed cleanly,
// where nothing records which branch each copy came from. Only cases that
// need no judgment: identical copies collapse to one, and distinct copies of
// an ID nothing references get fresh IDs. If any duplicated ID is referenced,
// it plans nothing: after the merge, no file says which copy a link meant.
// The returned db skips loadDB's recfix, which duplicates fail; recsel
// reads the file regardless, in the order recdel -n counts.
func dedupe(path string) (*db, []step, error) {
	desc, tasks, err := readTasks(path)
	if err != nil {
		return nil, nil, err
	}

	positions := map[string][]int{}
	for i, t := range tasks {
		positions[t.id()] = append(positions[t.id()], i)
	}
	g := newGraph(tasks)
	pool := newIDPool(path)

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
			if slices.Equal(tasks[p], tasks[ps[0]]) {
				planned = append(planned, placed{p, step{"remove identical copy of " + id, func(tx *db) error {
					_, err := tx.rec("recdel", "--force", "-n", n)
					return err
				}}})
				continue
			}
			fresh, err := pool.fresh(func(id string) bool { return len(positions[id]) > 0 })
			if err != nil {
				return nil, nil, err
			}
			positions[fresh] = []int{p}
			what := fmt.Sprintf("rename duplicate %s → %s (%s)", id, fresh, tasks[p].title())
			planned = append(planned, placed{p, step{what, func(tx *db) error {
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

	s, err := readSchema(desc)
	if err != nil {
		return nil, nil, err
	}
	// Last position first: deleting a record shifts the ones after it.
	slices.SortFunc(planned, func(a, b placed) int { return b.pos - a.pos })
	steps := make([]step, len(planned))
	for i, p := range planned {
		steps[i] = p.step
	}
	return newDB(path, tasks, s), steps, nil
}
