package main

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"
)

const (
	dbFile  = "tasks.rec"
	recType = "Task"

	// Lookalikes (0/o, 1/l/i) are left out so IDs survive being read aloud.
	// Must match the Id regexp in template.rec.
	idAlphabet = "abcdefghjkmnpqrstuvwxyz23456789"
	idLen      = 4
)

type db struct {
	path  string
	tasks []record
	graph
	schema
}

func newDB(path string, tasks []record, s schema) *db {
	return &db{path, tasks, newGraph(tasks), s}
}

// openDB finds the database and validates it before any command runs:
// hand edits and git merges bypass recutils' write-time checks, and recsel
// reads invalid files without complaint, so a broken file would otherwise
// surface later as a failure on some unrelated write. Graph problems only
// warn: unlink has to keep working to repair them.
func openDB() (*db, error) {
	path, err := findDB()
	if err != nil {
		return nil, err
	}
	d, err := loadDB(path)
	if err != nil {
		return nil, err
	}
	for _, v := range d.violations(d.tasks) {
		fmt.Fprintln(os.Stderr, "ptah: warning:", v)
	}
	return d, nil
}

func loadDB(path string) (*db, error) {
	if _, err := tool("recfix", path); err != nil {
		return nil, err
	}
	desc, tasks, err := readTasks(path)
	if err != nil {
		return nil, err
	}
	s, err := readSchema(desc)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return newDB(path, tasks, s), nil
}

// lockDB takes the write lock, waiting for any other ptah to finish. It locks
// the directory, not tasks.rec: transaction renames a new file over
// tasks.rec, and a lock on the old one would guard nothing.
func lockDB() (unlock func(), err error) {
	path, err := findDB()
	if err != nil {
		return nil, err
	}
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	fd := int(dir.Fd())
	if syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		fmt.Fprintln(os.Stderr, "ptah: waiting for another ptah to finish writing")
		if err := syscall.Flock(fd, syscall.LOCK_EX); err != nil {
			dir.Close()
			return nil, err
		}
	}
	return func() { dir.Close() }, nil
}

// findDB walks up from the working directory, stopping at the repository
// root: a tasks.rec above it belongs to some other project.
func findDB() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		path := filepath.Join(dir, dbFile)
		_, err := os.Stat(path)
		if err == nil {
			return path, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		_, gitErr := os.Stat(filepath.Join(dir, ".git"))
		parent := filepath.Dir(dir)
		if parent == dir || gitErr == nil {
			return "", fmt.Errorf("no %s here or in a parent directory up to the repository root (run ptah init)", dbFile)
		}
		dir = parent
	}
}

func (d *db) task(id string) (record, error) {
	if t, ok := d.byID[id]; ok {
		return t, nil
	}
	return nil, fmt.Errorf("no task %q", id)
}

func (d *db) has(id string) bool {
	_, err := d.task(id)
	return err == nil
}

// isOpen is false for missing tasks: a reference a merge left dangling
// can't block anything.
func (d *db) isOpen(id string) bool {
	t, err := d.task(id)
	return err == nil && !d.isClosed(t.status())
}

// openBlockers returns the open tasks blocking t or any of its ancestors: work
// under a blocked epic can't start either. An ancestor waiting on t itself,
// or on something under t, doesn't block t: that wait is what t is for.
func (d *db) openBlockers(t record) []string {
	var ids []string
	for _, a := range d.lineage(t.id()) {
		for _, b := range d.byID[a].blockedBy() {
			if d.isOpen(b) && !slices.Contains(ids, b) && !slices.Contains(d.lineage(b), t.id()) {
				ids = append(ids, b)
			}
		}
	}
	return ids
}

// lookup keeps missing IDs as placeholder rows so dangling references stay
// visible.
func (d *db) lookup(ids []string) []record {
	rs := make([]record, len(ids))
	for i, id := range ids {
		if t, err := d.task(id); err == nil {
			rs[i] = t
		} else {
			rs[i] = record{{"Id", id}, {"Title", "(no such task)"}}
		}
	}
	return rs
}

// sortByStatusPriority is stable: within a status and priority, file order
// is creation order because recins appends.
func (d *db) sortByStatusPriority(tasks []record) {
	slices.SortStableFunc(tasks, func(a, b record) int {
		return cmp.Or(d.rank(a.status())-d.rank(b.status()), d.urgency(a)-d.urgency(b))
	})
}

// rec runs a recutils tool on this database's Task records.
func (d *db) rec(cmd string, args ...string) (string, error) {
	return tool(cmd, slices.Concat([]string{"-t", recType}, args, []string{d.path})...)
}

func (d *db) insert(r record) error {
	args := []string{"--verbose"}
	for _, f := range r {
		args = append(args, "-f", f.name, "-v", f.value)
	}
	_, err := d.rec("recins", args...)
	return err
}

// transaction runs fn against a copy of the database and swaps it in only
// if the result passes recfix and adds no relation problems, so a change of
// several recutils calls lands whole or not at all. The caller holds lockDB.
func (d *db) transaction(fn func(tx *db) error) error {
	data, err := os.ReadFile(d.path)
	if err != nil {
		return err
	}
	info, err := os.Stat(d.path)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(d.path), "."+dbFile+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}

	// tx.tasks is the state before fn; fn's own writes don't refresh it.
	tx := newDB(tmp.Name(), d.tasks, d.schema)
	if err := fn(tx); err != nil {
		return err
	}
	if _, err := tool("recfix", tx.path); err != nil {
		// Positions in the scratch copy mean nothing to the user.
		pos := regexp.MustCompile(regexp.QuoteMeta(tx.path) + `:\d+: `)
		return errors.New(pos.ReplaceAllString(err.Error(), ""))
	}
	out, err := tx.rec("recsel")
	if err != nil {
		return err
	}
	if vs := newViolations(d.violations(d.tasks), d.violations(parseRecords(out))); len(vs) > 0 {
		return errors.New(strings.Join(vs, "\n"))
	}
	if err := os.Chmod(tx.path, info.Mode()); err != nil {
		return err
	}
	return os.Rename(tx.path, d.path)
}

// change turns task id into next under the rules every task write follows:
// enum values the schema accepts, Closed in step with Status, and a
// minimal-diff replace inside a transaction. The caller holds lockDB.
func (d *db) change(id string, next record) error {
	prev, err := d.task(id)
	if err != nil {
		return err
	}
	if err := d.checkValues(prev, next); err != nil {
		return err
	}
	next = d.stampClosed(prev, next, time.Now())
	return d.transaction(func(tx *db) error { return tx.replace(id, next) })
}

// set runs recset on one task. id must belong to an existing task: the
// schema's Id regexp is what makes it safe to splice into the expression.
func (d *db) set(id string, args ...string) error {
	_, err := d.rec("recset", slices.Concat([]string{"--verbose", "-e", "Id = '" + id + "'"}, args)...)
	return err
}

// replace turns a task into r, touching only the values that differ so the
// diff shows only what changed: a value at the same position under the same
// name is set where it sits, extra values are deleted, new ones appended.
// The order of fields within r is therefore not carried over. Steps run with
// --force because intermediate states may break the schema; only use it
// inside a transaction, whose recfix checks the end result.
func (d *db) replace(id string, r record) error {
	old, _ := d.task(id)
	var names []string
	for _, f := range slices.Concat(old, r) {
		if f.name != "Id" && !slices.Contains(names, f.name) {
			names = append(names, f.name)
		}
	}
	for _, name := range names {
		was, now := old.all(name), r.all(name)
		for k := range min(len(was), len(now)) {
			if was[k] != now[k] {
				if err := d.set(id, "--force", "-f", fmt.Sprintf("%s[%d]", name, k), "-s", now[k]); err != nil {
					return err
				}
			}
		}
		for k := len(was) - 1; k >= len(now); k-- {
			if err := d.set(id, "--force", "-f", fmt.Sprintf("%s[%d]", name, k), "-d"); err != nil {
				return err
			}
		}
		for _, v := range now[min(len(was), len(now)):] {
			if err := d.set(id, "--force", "-f", name, "-a", v); err != nil {
				return err
			}
		}
	}
	return nil
}

// idPool hands out every new task ID, so none matches an archived task: that
// task's ID would collide the next time ptah archive ran.
type idPool struct {
	dbPath   string
	archived map[string]bool // read on the first draw
}

func newIDPool(dbPath string) *idPool { return &idPool{dbPath: dbPath} }

// fresh draws random IDs until one is neither archived nor taken. Ten misses
// in a row means the ID space is nearly full.
func (p *idPool) fresh(taken func(id string) bool) (string, error) {
	if err := p.readArchive(); err != nil {
		return "", err
	}
	for range 10 {
		b := make([]byte, idLen)
		for i := range b {
			b[i] = idAlphabet[rand.IntN(len(idAlphabet))]
		}
		if id := string(b); !p.archived[id] && !taken(id) {
			return id, nil
		}
	}
	return "", errors.New("no free task ID after 10 tries")
}

// readArchive refuses an archive with conflict markers rather than draw an
// ID it can't check against.
func (p *idPool) readArchive() error {
	if p.archived != nil {
		return nil
	}
	path := filepath.Join(filepath.Dir(p.dbPath), archiveFile)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		p.archived = map[string]bool{}
		return nil
	}
	if err != nil {
		return err
	}
	if marks := conflictMarkers(string(data)); len(marks) > 0 {
		return fmt.Errorf("unresolved conflict markers at %s:%s; resolve them by hand so new IDs can avoid archived ones",
			archiveFile, strings.Join(marks, ","))
	}
	_, tasks, err := readTasks(path)
	if err != nil {
		return err
	}
	p.archived = map[string]bool{}
	for _, t := range tasks {
		p.archived[t.id()] = true
	}
	return nil
}

// step is one change to the database: what it does, in words, and doing it.
// Commands build their steps first, so the same changes can be listed
// (ptah fix) or applied together in one transaction.
type step struct {
	desc  string // empty for steps not worth reporting
	apply func(tx *db) error
}

// apply runs steps in one transaction, then prints their descriptions.
func (d *db) apply(steps []step, out io.Writer) error {
	err := d.transaction(func(tx *db) error {
		for _, s := range steps {
			if err := s.apply(tx); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, s := range steps {
		if s.desc != "" {
			fmt.Fprintln(out, s.desc)
		}
	}
	return nil
}

// removeSteps deletes tasks and every link to them.
func (d *db) removeSteps(ids []string) []step {
	match := make([]string, len(ids))
	for i, id := range ids {
		match[i] = "Id = '" + id + "'"
	}
	return append(d.unlinkSteps(func(id string) bool { return slices.Contains(ids, id) }),
		step{"", func(tx *db) error {
			_, err := tx.rec("recdel", "-e", strings.Join(match, " || "))
			return err
		}})
}

// unlinkSteps removes every relation field pointing at a task gone reports,
// skipping tasks gone reports themselves.
func (d *db) unlinkSteps(gone func(id string) bool) []step {
	var steps []step
	for _, t := range d.tasks {
		if gone(t.id()) {
			continue
		}
		for _, rel := range relationFields {
			// Highest index first so earlier indexes stay valid.
			for n, ref := range slices.Backward(t.all(rel)) {
				if !gone(ref) {
					continue
				}
				id, field := t.id(), fmt.Sprintf("%s[%d]", rel, n)
				steps = append(steps, step{
					fmt.Sprintf("unlink %s %s %s", id, rel, ref),
					func(tx *db) error { return tx.set(id, "-f", field, "-d") },
				})
			}
		}
	}
	return steps
}

func tool(name string, args ...string) (string, error) {
	var stdout, stderr bytes.Buffer
	c := exec.Command(name, args...) //nolint:gosec // no shell: args reach recutils and git as argv
	c.Stdout, c.Stderr = &stdout, &stderr
	if err := c.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("%s: %s", name, msg)
	}
	return stdout.String(), nil
}
