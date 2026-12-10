package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ramblingenzyme/perankh/internal/files"
)

const archiveFile = "tasks-archive.rec"

// cmdArchive moves closed tasks out of tasks.rec, so every command stops
// re-reading them. A closed task whose children stay behind stays too, so
// no Parent link dangles; links from remaining tasks to archived ones are
// dropped, as rm drops them, and the archived tasks keep their own.
func cmdArchive(d *db, args []string, out io.Writer) error {
	fl := newFlags("archive")
	before := fl.String("before", "", "only tasks closed before this date (YYYY-MM-DD); undated closes count as old. Not with IDs")
	ids, err := d.archiveSelection(*before, parseInterspersed(fl, args))
	if err != nil {
		return err
	}
	if len(ids) == 0 {
		fmt.Fprintln(out, "nothing to archive")
		return nil
	}

	// Archive first: if removing from tasks.rec then fails, a retry finds the
	// copies already archived, rather than the tasks being lost.
	if err := appendArchive(filepath.Join(filepath.Dir(d.path), archiveFile), d.desc, d.lookup(ids)); err != nil {
		return err
	}
	if err := d.apply(d.removeSteps(ids), out); err != nil {
		return err
	}
	fmt.Fprintf(out, "archived %d task(s) to %s\n", len(ids), archiveFile)
	return nil
}

// archiveSelection picks the tasks to archive: the named ones, or every closed
// task closed before the cutoff. Named tasks are refused rather than skipped
// when they can't go, since the caller asked for them by name.
func (d *db) archiveSelection(before string, named []string) ([]string, error) {
	if len(named) > 0 {
		if before != "" {
			return nil, errors.New("-before selects by date, IDs select by name: give one or the other")
		}
		return d.checkArchivable(named)
	}
	cutoff := time.Now()
	if before != "" {
		var err error
		if cutoff, err = time.ParseInLocation(time.DateOnly, before, time.Local); err != nil {
			return nil, fmt.Errorf("-before: want YYYY-MM-DD, got %q", before)
		}
	}
	var ids []string
	for _, t := range d.tasks {
		if d.isClosed(t.status()) && closedAt(t).Before(cutoff) {
			ids = append(ids, t.id())
		}
	}
	return d.withoutStayingChildren(ids), nil
}

// checkArchivable refuses named tasks that are missing, open, or have
// children left behind, which would leave a Parent link dangling.
func (d *db) checkArchivable(named []string) ([]string, error) {
	ids := union([]string(nil), named...)
	var errs []error
	for _, id := range ids {
		t, err := d.task(id)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if !d.isClosed(t.status()) {
			errs = append(errs, fmt.Errorf("%s is %s, not closed; close it first: ptah mv %s %s",
				id, t.status(), id, strings.Join(d.statuses[d.closed:], "|")))
		}
		staying := where(d.from("Parent", id), func(c string) bool { return !slices.Contains(ids, c) })
		if len(staying) > 0 {
			errs = append(errs, fmt.Errorf("%s has children you didn't name: %s; name them too: ptah archive %s",
				id, strings.Join(staying, " "), strings.Join(slices.Concat(ids, staying), " ")))
		}
	}
	return ids, errors.Join(errs...)
}

// withoutStayingChildren drops from ids every task with a child not in ids,
// repeating until none is left, since dropping one can strand its parent.
func (d *db) withoutStayingChildren(ids []string) []string {
	for {
		n := len(ids)
		ids = where(ids, func(id string) bool {
			return !slices.ContainsFunc(d.from("Parent", id), func(c string) bool { return !slices.Contains(ids, c) })
		})
		if len(ids) == n {
			return ids
		}
	}
}

// appendArchive adds tasks to the archive, creating it with the live
// descriptor so recsel can query it. A task already there unchanged is
// skipped, so a retry after a failed removal is harmless. The new file is
// checked with recfix before it replaces the old one.
func appendArchive(path string, desc record, tasks []record) error {
	var archived []record
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		data = []byte("# Closed tasks moved out of tasks.rec by ptah archive. Query it with recsel.\n\n" + desc.String())
	case err != nil:
		return err
	default:
		if _, archived, err = readTasks(path); err != nil {
			return err
		}
	}
	byID := newGraph(archived).byID

	var text strings.Builder
	text.WriteString(strings.TrimRight(string(data), "\n") + "\n")
	for _, t := range tasks {
		prev, ok := byID[t.id()]
		switch {
		case ok && slices.Equal(prev, t):
			continue
		case ok:
			return fmt.Errorf("%s is already in %s with different content; reconcile by hand", t.id(), archiveFile)
		}
		text.WriteString("\n" + t.String())
	}

	return files.Edit(path, text.String(), 0o644, func(tmp string) error {
		_, err := tool("recfix", tmp)
		return err
	})
}

// withArchive returns a db over the live tasks plus everything in
// tasks-archive.rec, so a command can resolve a task, and its relations, that
// only lives in the archive.
func (d *db) withArchive() (*db, error) {
	archived, err := readArchive(d.path)
	if err != nil {
		return nil, err
	}
	return newDB(d.path, slices.Concat(d.tasks, archived), d.schema), nil
}

// readArchive returns the tasks in the archive beside dbPath, none if it
// doesn't exist. It refuses conflict markers, which would hide tasks from the
// reader.
func readArchive(dbPath string) ([]record, error) {
	path := filepath.Join(filepath.Dir(dbPath), archiveFile)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if marks := conflictMarkers(string(data)); len(marks) > 0 {
		return nil, fmt.Errorf("unresolved conflict markers at %s:%s; resolve them by hand", archiveFile, strings.Join(marks, ","))
	}
	_, tasks, err := readTasks(path)
	return tasks, err
}
