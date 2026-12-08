package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"golang.org/x/term"
)

// noTTYEnv lets edit run without a terminal, for an editor that is a script.
const noTTYEnv = "RT_EDIT_NO_TTY"

// cmdEdit reopens the editor with the error on top until the record is
// valid or emptied, so a typo never costs the rest of the edit. Without a
// terminal it refuses: an interactive editor there hangs its caller, which
// is how an agent would meet it.
func cmdEdit(d *db, args []string, _ io.Writer) error {
	if len(args) != 1 {
		return errUsage
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) && os.Getenv(noTTYEnv) == "" {
		return fmt.Errorf("edit needs a terminal; use rt set or rt note, or set %s=1 for a scripted editor", noTTYEnv)
	}
	id := args[0]
	orig, err := d.task(id)
	if err != nil {
		return err
	}

	f, err := os.CreateTemp("", "rt-"+id+"-*.rec")
	if err != nil {
		return err
	}
	f.Close()
	defer os.Remove(f.Name())

	text := orig.String()
	for {
		if err := os.WriteFile(f.Name(), []byte(text), 0o600); err != nil {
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
				text = editorNote(err) + withoutComments(string(b)) + "\n" + editorNote(errors.New(current.String()))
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
	next := d.stampClosed(orig, edited, time.Now())
	return nil, d.transaction(func(tx *db) error { return tx.replace(orig.id(), next) })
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
	// Through sh so EDITOR can carry arguments, e.g. "code -w".
	c := exec.Command("sh", "-c", editor+` "$1"`, "sh", path)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	return c.Run()
}

func editorNote(err error) string {
	var b strings.Builder
	for line := range strings.Lines(err.Error()) {
		b.WriteString("# " + line)
	}
	b.WriteString("\n# Fix and save, or empty the file to cancel.\n")
	return b.String()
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
