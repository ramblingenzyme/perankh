package main

import (
	"cmp"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

type schema struct {
	statuses []string            // workflow order, as declared in the Status enum
	closed   int                 // index of the first closed status
	types    []string            // nil when Type isn't an enum
	priority []string            // most urgent first; nil when Priority isn't an enum
	prange   *priorityRange      // when Priority is a range instead
	levels   map[string]int      // type → %ptah_level line, 0 at the top
	fields   []string            // every field the descriptor names, in order
	enums    map[string][]string // every enum field's values
	defs     map[string]string   // field → its %type definition
	required []string            // %mandatory fields
	once     []string            // fields %unique allows at most once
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
	if s.priority, s.prange, err = readPriority(desc); err != nil {
		return schema{}, err
	}

	closed := strings.TrimSpace(desc.get("%ptah_closed"))
	if closed == "" && desc.get("%rt_closed") != "" {
		return schema{}, errors.New(`this tasks.rec is from before rt was renamed ptah; rename its directives: sed -i 's/%rt_/%ptah_/' tasks.rec`)
	}
	s.closed = slices.Index(s.statuses, closed)
	if s.closed < 0 {
		return schema{}, fmt.Errorf("%%ptah_closed: %q is not a Status value", closed)
	}
	if s.closed == 0 {
		return schema{}, fmt.Errorf("%%ptah_closed: %q is the default for new tasks, so it must be open", closed)
	}

	s.fields = declaredFields(desc)
	s.required = strings.Fields(strings.Join(desc.all("%mandatory"), " "))
	s.once = strings.Fields(strings.Join(desc.all("%unique"), " "))
	s.enums = map[string][]string{}
	s.defs = map[string]string{}
	for _, name := range s.fields {
		s.defs[name] = typeOf(desc, name)
		if values, ok := enumDef(s.defs[name]); ok {
			s.enums[name] = values
		}
	}

	s.levels = map[string]int{}
	for i, line := range desc.all("%ptah_level") {
		for typ := range strings.FieldsSeq(line) {
			if !slices.Contains(s.types, typ) {
				return schema{}, fmt.Errorf("%%ptah_level: %q is not a Type value", typ)
			}
			if _, dup := s.levels[typ]; dup {
				return schema{}, fmt.Errorf("%%ptah_level: %q is on more than one level", typ)
			}
			s.levels[typ] = i
		}
	}
	return s, nil
}

// priorityRange is a Priority typed as recutils' range, with the end
// %ptah_urgent names as most urgent.
type priorityRange struct{ min, max, urgent int }

// readPriority accepts an enum, whose declared order is its urgency, or a
// range, whose direction %ptah_urgent declares: on a 1-100 scale people
// split on whether 1 or 100 is most urgent, so ptah doesn't guess. Without
// the directive the low end is most urgent, as P0 is.
func readPriority(desc record) ([]string, *priorityRange, error) {
	urgent := strings.TrimSpace(desc.get("%ptah_urgent"))
	kind, rest, _ := strings.Cut(typeOf(desc, "Priority"), " ")
	switch kind {
	case "":
		return nil, nil, nil
	case "enum":
		if urgent != "" {
			return nil, nil, errors.New("%ptah_urgent: only for a range Priority; an enum's declared order is its urgency, most urgent first")
		}
		values, _ := enumDef(kind + " " + rest)
		return values, nil, nil
	case "range":
		r := &priorityRange{}
		bounds := strings.Fields(rest)
		var errs [2]error
		switch len(bounds) {
		case 1: // recutils: "range MAX" means 0 to MAX
			r.max, errs[0] = strconv.Atoi(bounds[0])
		case 2:
			r.min, errs[0] = strconv.Atoi(bounds[0])
			r.max, errs[1] = strconv.Atoi(bounds[1])
		}
		if len(bounds) == 0 || len(bounds) > 2 || errors.Join(errs[:]...) != nil {
			return nil, nil, fmt.Errorf("%%type: Priority range %s: ptah needs whole-number bounds, like range 1 100", rest)
		}
		r.urgent = r.min
		if urgent != "" {
			n, err := strconv.Atoi(urgent)
			if err != nil || n != r.min && n != r.max {
				return nil, nil, fmt.Errorf("%%ptah_urgent: %q must be one end of the Priority range: %d or %d", urgent, r.min, r.max)
			}
			r.urgent = n
		}
		return nil, r, nil
	}
	return nil, nil, errors.New("Priority must be an enum or a range, e.g. %type: Priority enum P0 P1 P2 P3 P4 or %type: Priority range 1 100")
}

// enumValues returns nil if the field has no %type.
func enumValues(desc record, name string) ([]string, error) {
	def := typeOf(desc, name)
	if def == "" {
		return nil, nil
	}
	values, ok := enumDef(def)
	if !ok {
		return nil, fmt.Errorf("%s must be an enum", name)
	}
	return values, nil
}

// typeOf returns the definition in name's %type line, "" if it has none.
func typeOf(desc record, name string) string {
	for _, t := range desc.all("%type") {
		names, def, _ := strings.Cut(t, " ")
		if slices.Contains(strings.Split(names, ","), name) {
			return strings.TrimSpace(def)
		}
	}
	return ""
}

func enumDef(def string) (values []string, ok bool) {
	kind, list, _ := strings.Cut(def, " ")
	if kind != "enum" {
		return nil, false
	}
	return strings.Fields(enumComment.ReplaceAllString(list, " ")), true
}

// declaredFields lists the fields named in the descriptor's field lists, so
// a field only %prohibit names isn't one.
func declaredFields(desc record) []string {
	var names []string
	for _, f := range desc {
		var list string
		switch f.name {
		case "%type":
			list, _, _ = strings.Cut(f.value, " ")
		case "%key", "%mandatory", "%allowed", "%unique", "%auto":
			list = f.value
		default:
			continue
		}
		for _, n := range strings.FieldsFunc(list, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' }) {
			if !slices.Contains(names, n) {
				names = append(names, n)
			}
		}
	}
	return names
}

// enumComment matches recutils' parenthesised comments between enum values.
var enumComment = regexp.MustCompile(`\([^)]*\)`)

func (s schema) rank(status string) int { return slices.Index(s.statuses, status) }

func (s schema) isClosed(status string) bool { return s.rank(status) >= s.closed }

// urgency ranks by declared Priority order, or a range's distance from its
// urgent end; unset sorts after every value.
func (s schema) urgency(t record) int {
	if r := s.prange; r != nil {
		if n, ok := r.parse(t.priority()); ok {
			return max(n-r.urgent, r.urgent-n)
		}
		return r.max - r.min + 1
	}
	if i := slices.Index(s.priority, t.priority()); i >= 0 {
		return i
	}
	return len(s.priority)
}

// checkPriority refuses a priority the schema can't rank: one outside the
// enum or range, or any at all in a file whose schema predates Priority.
func (s schema) checkPriority(p string) error {
	if p == "" {
		return nil
	}
	if r := s.prange; r != nil {
		if _, ok := r.parse(p); !ok {
			return fmt.Errorf("unknown priority %q (%s)", p, s.priorityValues())
		}
		return nil
	}
	if s.priority == nil {
		return errors.New("no Priority in the schema; add %type: Priority enum P0 P1 P2 P3 P4 (or range 1 100) to tasks.rec")
	}
	return oneOf("priority", p, s.priority)
}

// priorityValues describes what -P accepts, for help and errors; "" when
// the schema has no Priority.
func (s schema) priorityValues() string {
	if r := s.prange; r != nil {
		return fmt.Sprintf("%d-%d, %d most urgent", r.min, r.max, r.urgent)
	}
	return strings.Join(s.priority, ", ")
}

func (r *priorityRange) parse(p string) (int, bool) {
	n, err := strconv.Atoi(p)
	return n, err == nil && n >= r.min && n <= r.max
}

// checkValues refuses enum values next brings in that the schema doesn't
// accept, naming the ones it does, which recfix's error doesn't. Values prev
// already had pass: a Priority from before the schema typed it still
// round-trips.
func (s schema) checkValues(prev, next record) error {
	var errs []error
	for i, f := range next {
		if slices.Contains(next[:i], f) || slices.Contains(prev.all(f.name), f.value) {
			continue
		}
		if f.name == "Priority" {
			errs = append(errs, s.checkPriority(f.value))
		} else {
			errs = append(errs, oneOf(strings.ToLower(f.name), f.value, s.enums[f.name]))
		}
	}
	return errors.Join(errs...)
}

// stampClosed keeps Closed in step with Status: stamped when a task closes,
// kept while it moves between closed statuses, dropped when it reopens. A
// Closed date already in next wins, so edit can backdate. Tasks closed
// before ptah tracked this stay undated rather than get a wrong date.
func (s schema) stampClosed(prev, next record, now time.Time) record {
	switch {
	case !s.isClosed(next.status()):
		return next.with("Closed", "")
	case !s.isClosed(prev.status()) && next.closed() == "":
		return next.plus("Closed", now.Format(dateFormat))
	}
	return next
}

// userFields parses -f Name=value flags. Only fields the schema declares
// and ptah gives no meaning to pass, so a typo can't start a new field.
func (s schema) userFields(args []string) ([]field, error) {
	var fields []field
	var errs []error
	for _, a := range args {
		name, value, ok := strings.Cut(a, "=")
		switch {
		case !ok:
			errs = append(errs, fmt.Errorf("-f %q: want Name=value", a))
		case ownFields[name] != "":
			errs = append(errs, fmt.Errorf("-f %s: ptah's own field; %s", name, ownFields[name]))
		case !slices.Contains(s.fields, name):
			errs = append(errs, fmt.Errorf("-f %s: not in the schema (fields -f can set: %s); declare it in tasks.rec first, e.g. %%type: %s line",
				name, cmp.Or(strings.Join(s.userFieldNames(), " "), "none"), name))
		case slices.ContainsFunc(fields, func(f field) bool { return f.name == name }):
			errs = append(errs, fmt.Errorf("-f %s given twice", name))
		default:
			fields = append(fields, field{name, value})
		}
	}
	return fields, errors.Join(errs...)
}

// userFieldNames are the declared fields ptah only round-trips.
func (s schema) userFieldNames() []string {
	return slices.DeleteFunc(slices.Clone(s.fields), func(n string) bool { return ownFields[n] != "" })
}

// ownFilter names the ls/board flag that selects an own field, so -f on one
// says where to look instead. It parallels ownFields, whose hints are for
// set (writes); here a filter has a dedicated flag.
var ownFilter = map[string]string{
	"Id":    "IDs are positional on show, mv and rm",
	"Title": "use -q", "Description": "use -q", "Note": "use -q",
	"Status": "use -s", "Type": "use -t", "Priority": "use -P",
	"Label": "use -l", "Parent": "use -p",
	"Created": "use -created", "Closed": "use -closed",
	"BlockedBy": "ptah next already skips blocked tasks", "Related": "ptah has no filter for it",
}

// checkFieldFilter rejects an -f that could only match nothing: malformed,
// an own field (which has its own flag), a name the schema never declared,
// or a value outside an enum's set. A typo deserves an error, not an empty
// list.
func (s schema) checkFieldFilter(ff fieldFilter) error {
	var errs []error
	for _, f := range ff {
		switch {
		case f.value == "":
			errs = append(errs, fmt.Errorf("-f %q: want Name=value", f.name))
		case ownFilter[f.name] != "":
			errs = append(errs, fmt.Errorf("-f %s: ptah's own field; %s", f.name, ownFilter[f.name]))
		case !slices.Contains(s.fields, f.name):
			errs = append(errs, fmt.Errorf("-f %s: not a field you can filter (filterable: %s); declare it in tasks.rec first, e.g. %%type: %s line",
				f.name, cmp.Or(strings.Join(s.userFieldNames(), " "), "none"), f.name))
		default:
			errs = append(errs, oneOf(f.name, f.value, s.enums[f.name]))
		}
	}
	return errors.Join(errs...)
}

// explainWrite adds the declared types of the -f fields to a failed write's
// error, because recutils' errors, like "invalid integer", don't name the
// field.
func (s schema) explainWrite(err error, fields []field) error {
	if err == nil || len(fields) == 0 {
		return err
	}
	var types []string
	for _, f := range fields {
		types = append(types, fmt.Sprintf("%s is %s", f.name, cmp.Or(s.defs[f.name], "untyped")))
	}
	return fmt.Errorf("%w\n(%s)", err, strings.Join(types, "; "))
}
