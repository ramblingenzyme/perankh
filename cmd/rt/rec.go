package main

import (
	"bytes"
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
		fmt.Fprintln(os.Stderr, "rt: warning:", v)
	}
	return d, nil
}

func loadDB(path string) (*db, error) {
	if _, err := tool("recfix", path); err != nil {
		return nil, err
	}
	s, err := readSchema(path)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	out, err := tool("recsel", "-t", recType, path)
	if err != nil {
		return nil, err
	}
	return newDB(path, parseRecords(out), s), nil
}

// lockDB takes the write lock, waiting for any other rt to finish. It locks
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
		fmt.Fprintln(os.Stderr, "rt: waiting for another rt to finish writing")
		if err := syscall.Flock(fd, syscall.LOCK_EX); err != nil {
			dir.Close()
			return nil, err
		}
	}
	return func() { dir.Close() }, nil
}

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
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("no %s here or in any parent directory (run rt init)", dbFile)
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

// sortByStatus is stable: within a status, file order is creation order
// because recins appends.
func (d *db) sortByStatus(tasks []record) {
	slices.SortStableFunc(tasks, func(a, b record) int {
		return d.rank(a.status()) - d.rank(b.status())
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

// set runs recset on one task. id must belong to an existing task: the
// schema's Id regexp is what makes it safe to splice into the expression.
func (d *db) set(id string, args ...string) error {
	_, err := d.rec("recset", slices.Concat([]string{"--verbose", "-e", "Id = '" + id + "'"}, args)...)
	return err
}

// replace rewrites a task's fields in place, keeping its position in the
// file (ls relies on file order). Intermediate steps run with --force
// because the record is briefly missing mandatory fields; only use it inside
// a transaction, whose recfix checks the end result.
func (d *db) replace(id string, r record) error {
	old, _ := d.task(id)
	var names []string
	for _, f := range old {
		if f.name != "Id" && !slices.Contains(names, f.name) {
			names = append(names, f.name)
		}
	}
	if len(names) > 0 {
		if err := d.set(id, "--force", "-f", strings.Join(names, ","), "-d"); err != nil {
			return err
		}
	}
	for _, f := range r {
		if f.name == "Id" {
			continue
		}
		if err := d.set(id, "--force", "-f", f.name, "-a", f.value); err != nil {
			return err
		}
	}
	return nil
}

// freshID draws random IDs until taken says no. Ten misses in a row means
// the ID space is nearly full.
func freshID(taken func(id string) bool) (string, error) {
	for range 10 {
		b := make([]byte, idLen)
		for i := range b {
			b[i] = idAlphabet[rand.IntN(len(idAlphabet))]
		}
		if id := string(b); !taken(id) {
			return id, nil
		}
	}
	return "", errors.New("no free task ID after 10 tries")
}

// step is one change to the database: what it does, in words, and doing it.
// Commands build their steps first, so the same changes can be listed
// (rt fix) or applied together in one transaction.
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

// unclosedSteps drops Closed from open tasks. rt's own writes never leave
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

// unlinkSteps removes every relation field pointing at a task gone reports,
// skipping tasks gone reports themselves.
func (d *db) unlinkSteps(gone func(id string) bool) []step {
	var steps []step
	for _, t := range d.tasks {
		if gone(t.id()) {
			continue
		}
		for _, rel := range relationFields {
			refs := t.all(rel)
			// Highest index first so earlier indexes stay valid.
			for n := len(refs) - 1; n >= 0; n-- {
				if !gone(refs[n]) {
					continue
				}
				id, field := t.id(), fmt.Sprintf("%s[%d]", rel, n)
				steps = append(steps, step{
					fmt.Sprintf("unlink %s %s %s", id, rel, refs[n]),
					func(tx *db) error { return tx.set(id, "-f", field, "-d") },
				})
			}
		}
	}
	return steps
}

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

// dateFormat matches what recutils' %auto writes for Created.
const dateFormat = time.RFC1123Z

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

type field struct{ name, value string }

// Accessors for the fields rt gives meaning to. Any other field belongs to
// the user and only round-trips.
func (r record) id() string          { return r.get("Id") }
func (r record) title() string       { return r.get("Title") }
func (r record) status() string      { return r.get("Status") }
func (r record) typ() string         { return r.get("Type") }
func (r record) parent() string      { return r.get("Parent") }
func (r record) created() string     { return r.get("Created") }
func (r record) closed() string      { return r.get("Closed") }
func (r record) description() string { return r.get("Description") }
func (r record) labels() []string    { return r.all("Label") }
func (r record) blockedBy() []string { return r.all("BlockedBy") }
func (r record) related() []string   { return r.all("Related") }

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

func (r record) String() string {
	var b strings.Builder
	for _, f := range r {
		fmt.Fprintf(&b, "%s: %s\n", f.name, strings.ReplaceAll(f.value, "\n", "\n+ "))
	}
	return b.String()
}

// parseRecords reads recsel/recinf output, which is normalized: one field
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

func tool(name string, args ...string) (string, error) {
	var stdout, stderr bytes.Buffer
	c := exec.Command(name, args...)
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
