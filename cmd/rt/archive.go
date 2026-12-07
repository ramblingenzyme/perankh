package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const archiveFile = "tasks-archive.rec"

// cmdArchive moves closed tasks out of tasks.rec, so every command stops
// re-reading them. A closed task whose children stay behind stays too, so
// no Parent link dangles; links from remaining tasks to archived ones are
// dropped, as rm drops them, and the archived tasks keep their own.
func cmdArchive(d *db, args []string, out io.Writer) error {
	fl := flag.NewFlagSet("archive", flag.ExitOnError)
	before := fl.String("before", "", "only tasks closed before this date (YYYY-MM-DD); undated closes count as old")
	fl.Parse(args)
	if fl.NArg() > 0 {
		return errUsage
	}
	cutoff := time.Now()
	if *before != "" {
		var err error
		if cutoff, err = time.ParseInLocation(time.DateOnly, *before, time.Local); err != nil {
			return fmt.Errorf("-before: want YYYY-MM-DD, got %q", *before)
		}
	}

	var ids []string
	for _, t := range d.tasks {
		if d.isClosed(t.status()) && closedAt(t).Before(cutoff) {
			ids = append(ids, t.id())
		}
	}
	ids = d.withoutStayingChildren(ids)
	if len(ids) == 0 {
		fmt.Fprintln(out, "nothing to archive")
		return nil
	}

	// Archive first: if removing from tasks.rec then fails, a retry finds the
	// copies already archived, rather than the tasks being lost.
	desc, _, err := readTasks(d.path)
	if err != nil {
		return err
	}
	if err := appendArchive(filepath.Join(filepath.Dir(d.path), archiveFile), desc, d.lookup(ids)); err != nil {
		return err
	}
	if err := d.apply(d.removeSteps(ids), out); err != nil {
		return err
	}
	fmt.Fprintf(out, "archived %d task(s) to %s\n", len(ids), archiveFile)
	return nil
}

// withoutStayingChildren drops from ids every task with a child not in ids,
// repeating until none is left, since dropping one can strand its parent.
func (d *db) withoutStayingChildren(ids []string) []string {
	for {
		n := len(ids)
		ids = slices.DeleteFunc(ids, func(id string) bool {
			return slices.ContainsFunc(d.from("Parent", id), func(c string) bool { return !slices.Contains(ids, c) })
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
		data = []byte("# Closed tasks moved out of tasks.rec by rt archive. Query it with recsel.\n\n" + desc.String())
	case err != nil:
		return err
	default:
		if _, archived, err = readTasks(path); err != nil {
			return err
		}
	}
	byID := newGraph(archived).byID

	text := strings.TrimRight(string(data), "\n") + "\n"
	for _, t := range tasks {
		prev, ok := byID[t.id()]
		switch {
		case ok && slices.Equal(prev, t):
			continue
		case ok:
			return fmt.Errorf("%s is already in %s with different content; reconcile by hand", t.id(), archiveFile)
		}
		text += "\n" + t.String()
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), "."+archiveFile+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.WriteString(text)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if _, err := tool("recfix", tmp.Name()); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// archivedIDs reports whether an ID is taken in the archive, so add never
// reuses one: a reused ID would collide the next time its task is archived.
func archivedIDs(dbPath string) (func(id string) bool, error) {
	path := filepath.Join(filepath.Dir(dbPath), archiveFile)
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return func(string) bool { return false }, nil
	}
	_, tasks, err := readTasks(path)
	if err != nil {
		return nil, err
	}
	byID := newGraph(tasks).byID
	return func(id string) bool { _, ok := byID[id]; return ok }, nil
}
