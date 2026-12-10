package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"text/tabwriter"

	"golang.org/x/term"
)

// noTTYEnv lets edit run without a terminal, for an editor that is a script.
const noTTYEnv = "PTAH_EDIT_NO_TTY"

// cmdEdit reopens the editor with the error on top until the record is
// valid or emptied, so a typo never costs the rest of the edit. Without a
// terminal it refuses: an interactive editor there hangs its caller, which
// is how an agent would meet it.
func cmdEdit(d *db, args []string, _ io.Writer) error {
	if args = positional("edit", args); len(args) != 1 {
		return errUsage
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) && os.Getenv(noTTYEnv) == "" {
		return fmt.Errorf("edit needs a terminal; use ptah set or ptah note, or set %s=1 for a scripted editor", noTTYEnv)
	}
	id := args[0]
	orig, err := d.task(id)
	if err != nil {
		return err
	}

	f, err := os.CreateTemp("", "ptah-"+id+"-*.rec")
	if err != nil {
		return err
	}
	f.Close()
	defer os.Remove(f.Name())

	text := orig.String()
	for {
		if err := os.WriteFile(f.Name(), []byte(text+d.editGuide(id)), 0o600); err != nil {
			return err
		}
		if err := runEditor(f.Name()); err != nil {
			return err
		}
		b, err := os.ReadFile(f.Name())
		if err != nil {
			return err
		}
		edited := parseRecords(string(b))
		malformed := notAField(string(b))
		switch {
		case malformed != nil:
			err = malformed
		case len(edited) == 0:
			return errors.New("edit cancelled: empty record")
		case len(edited) == 1 && slices.Equal(edited[0], orig):
			return nil
		case len(edited) > 1:
			err = errors.New("one record only: remove the blank lines between fields")
		case edited[0].id() != id || len(edited[0].all("Id")) != 1:
			err = fmt.Errorf("Id must stay %s", id)
		default:
			var current record
			if current, err = saveEdit(d.path, orig, edited[0]); err == nil && current != nil {
				err = fmt.Errorf("%s changed while you were editing. Your version is below, the current one\n"+
					"after it in comments; whatever you save replaces the current one.", id)
				text = editorNote(err) + withoutComments(string(b)) + "#\n# The current version:\n" + commentOut(current.String())
				orig = current
				continue
			}
		}
		if err == nil {
			return nil
		}
		text = editorNote(err) + withoutComments(string(b))
	}
}

// saveEdit writes an edited task under the write lock, unless the task
// changed since the editor opened; then it writes nothing and returns the
// current version.
func saveEdit(path string, orig, edited record) (record, error) {
	unlock, err := lockDB()
	if err != nil {
		return nil, err
	}
	defer unlock()
	d, err := loadDB(path)
	if err != nil {
		return nil, err
	}
	current, err := d.task(orig.id())
	if err != nil {
		return nil, err
	}
	if !slices.Equal(current, orig) {
		return current, nil
	}
	return nil, d.change(orig.id(), edited)
}

// notAField catches a line parseRecords would read as a field named after
// the whole line: typically the second line of a value, missing its "+ ".
func notAField(s string) error {
	for line := range strings.Lines(s) {
		line = strings.TrimSuffix(line, "\n")
		if line != "" && !strings.HasPrefix(line, "#") && !strings.HasPrefix(line, "+") && !strings.Contains(line, ":") {
			return fmt.Errorf("not a field: %q (start a value's next line with \"+ \")", line)
		}
	}
	return nil
}

func runEditor(path string) error {
	editor := os.Getenv("VISUAL")
	if editor == "" {
		editor = os.Getenv("EDITOR")
	}
	if editor == "" {
		editor = "vi"
	}
	// Through sh so EDITOR can carry arguments, e.g. "code -w". Running the
	// user's own $EDITOR is the whole point, so exec on a built command is intended.
	c := exec.Command("sh", "-c", editor+` "$1"`, "sh", path)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	return c.Run()
}

// editorNote heads the reopened file with why the last save was refused.
func editorNote(err error) string {
	return commentOut("Not saved: "+err.Error()) + "# Fix it below and save again; the guide at the bottom says what each field\n# takes. Empty the file to cancel.\n"
}

func commentOut(s string) string {
	var b strings.Builder
	for line := range strings.Lines(strings.TrimSuffix(s, "\n") + "\n") {
		if strings.TrimSpace(line) == "" {
			b.WriteString("#\n")
		} else {
			b.WriteString("# " + line)
		}
	}
	return b.String()
}

// editGuide ends every editor session, as git's commit template does: the
// format, and what each field takes, read from this project's schema so it
// says what a save will check. It follows the record with no blank line,
// since a blank line would end the record and a field added below the guide
// would read as a second one.
func (d *db) editGuide(id string) string {
	var b strings.Builder
	b.WriteString("#\n")
	b.WriteString(commentOut(fmt.Sprintf(`Editing task %s. Lines starting with '#' are ignored, and an empty
file cancels the edit.

One field per line, as "Name: value". Start a line with "+ " to continue
the value above it. Fields not marked "once" can repeat, one value a line.
`, id)))
	b.WriteString("#\n")
	w := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	names := d.fields
	if !slices.Contains(names, "Note") {
		names = append(slices.Clone(names), "Note")
	}
	for _, name := range names {
		fmt.Fprintf(w, "#   %s\t%s\n", name, d.fieldHelp(name, id))
	}
	w.Flush()
	return b.String()
}

func (d *db) fieldHelp(name, id string) string {
	if name == "Id" {
		return "must stay " + id
	}
	def := d.defs[name]
	kind, rest, _ := strings.Cut(def, " ")
	var help string
	switch {
	case name == "Priority" && d.prange != nil:
		help = d.priorityValues()
	case d.enums[name] != nil:
		help = strings.Join(d.enums[name], " ")
		if name == "Priority" {
			help += ", most urgent first"
		}
	case def == "rec Task":
		help = "a task's Id"
	case def == "line":
		help = "one line of text"
	case def == "date":
		help = "a date, like 2026-12-09"
	case def == "int":
		help = "a whole number"
	case kind == "regexp":
		help = "matching " + rest
	case def == "":
		help = "any text"
	default:
		help = def
	}
	var marks []string
	if slices.Contains(d.required, name) {
		marks = append(marks, "required")
	}
	if slices.Contains(d.once, name) {
		marks = append(marks, "once")
	}
	if len(marks) > 0 {
		help += "; " + strings.Join(marks, ", ")
	}
	return help
}

func withoutComments(s string) string {
	var b strings.Builder
	for line := range strings.Lines(s) {
		if !strings.HasPrefix(line, "#") {
			b.WriteString(line)
		}
	}
	return b.String()
}
