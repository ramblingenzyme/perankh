package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/term"
)

const (
	closedShown   = 5
	minColumnWide = 18
)

func cmdBoard(d *db, args []string, out io.Writer) error {
	fl := flag.NewFlagSet("board", flag.ExitOnError)
	all := fl.Bool("a", false, fmt.Sprintf("show every closed task, not just the latest %d", closedShown))
	width := fl.Int("w", 0, "board width (default: terminal width)")
	f := filterFlags(fl)
	fl.Parse(args)
	if fl.NArg() > 0 {
		return errUsage
	}
	if err := f.check(d); err != nil {
		return err
	}
	if *width == 0 {
		*width = termWidth(out)
	}

	cols := d.columns(f, *all)
	colWide := max(*width/len(cols), minColumnWide)
	_, tty := terminal(out)
	p := painter{color: tty && os.Getenv("NO_COLOR") == ""}
	drawn := make([][]line, len(cols))
	height := 0
	for i, c := range cols {
		drawn[i] = d.drawColumn(c, colWide)
		height = max(height, len(drawn[i])+1) // +1 for the closing border
	}
	for row := range height {
		var b strings.Builder
		for _, col := range drawn {
			b.WriteString(p.render(padColumn(col, height, colWide)[row]))
		}
		fmt.Fprintln(out, b.String())
	}
	return nil
}

type column struct {
	title  string
	closed bool
	cards  []record
	more   int // closed cards not shown
}

// columns gives one column per open status, in workflow order, most urgent
// first, and folds every closed status into a last column, most recently
// closed first.
func (d *db) columns(f *filter, all bool) []column {
	var cols []column
	for _, s := range d.statuses[:d.closed] {
		cols = append(cols, column{title: s})
	}
	closed := column{title: "Closed", closed: true}
	for _, t := range d.tasks {
		switch {
		case !f.match(t):
		case d.isClosed(t.status()):
			closed.cards = append(closed.cards, t)
		default:
			c := &cols[d.rank(t.status())]
			c.cards = append(c.cards, t)
		}
	}
	for _, c := range cols {
		slices.SortStableFunc(c.cards, func(a, b record) int { return d.urgency(a) - d.urgency(b) })
	}
	// Undated closes, from before ptah stamped Closed, parse as zero: oldest.
	slices.SortStableFunc(closed.cards, func(a, b record) int {
		return closedAt(b).Compare(closedAt(a))
	})
	if !all && len(closed.cards) > closedShown {
		closed.more = len(closed.cards) - closedShown
		closed.cards = closed.cards[:closedShown]
	}
	return append(cols, closed)
}

// span is a run of text in one style; sgr is an ANSI style code, "" for
// plain. Widths are measured on text alone, so styling never shifts layout.
type span struct{ text, sgr string }

type line []span

const (
	dim  = "2"
	bold = "1"
	red  = "31"
)

// ponytail: width is rune count, so wide characters (CJK, most emoji) push
// their column out of line. go-runewidth or x/text/width would fix it.
func (l line) width() int {
	n := 0
	for _, s := range l {
		n += utf8.RuneCountInString(s.text)
	}
	return n
}

type painter struct{ color bool }

func (p painter) render(l line) string {
	var b strings.Builder
	for _, s := range l {
		if p.color && s.sgr != "" {
			b.WriteString("\x1b[" + s.sgr + "m" + s.text + "\x1b[0m")
		} else {
			b.WriteString(s.text)
		}
	}
	return b.String()
}

func (d *db) drawColumn(c column, wide int) []line {
	title := fit(fmt.Sprintf("%s (%d)", c.title, len(c.cards)+c.more), wide-5)
	lines := []line{{
		{"╭─ ", dim}, {title, bold}, {" " + strings.Repeat("─", wide-5-runes(title)) + "╮", dim},
	}}
	inner := wide - 2
	for _, t := range c.cards {
		for _, l := range d.drawCard(t, inner, c.closed) {
			lines = append(lines, slices.Concat(line{{"│", dim}}, l, line{{"│", dim}}))
		}
	}
	if c.more > 0 {
		lines = append(lines, framed(line{{fmt.Sprintf("  …%d more", c.more), dim}}, inner))
	}
	return lines
}

// padColumn fills a column with blank rows up to height and closes it.
func padColumn(col []line, height, wide int) []line {
	padded := slices.Clone(col)
	for len(padded) < height-1 {
		padded = append(padded, framed(nil, wide-2))
	}
	return append(padded, line{{"╰" + strings.Repeat("─", wide-2) + "╯", dim}})
}

func framed(content line, inner int) line {
	gap := strings.Repeat(" ", max(inner-content.width(), 0))
	return slices.Concat(line{{"│", dim}}, content, line{{gap, ""}, {"│", dim}})
}

// drawCard renders a task as a box: ID, type and any marker; the title in
// up to two lines; then labels, or for closed tasks when they closed.
func (d *db) drawCard(t record, wide int, closed bool) []line {
	text := wide - 4
	style := ""
	if closed {
		style = dim
	}

	var head line
	if !closed && len(d.openBlockers(t)) > 0 {
		head = append(head, span{"! ", red})
	}
	meta := []string{t.id()}
	for _, v := range []string{t.priority(), t.typ()} {
		if v != "" {
			meta = append(meta, v)
		}
	}
	if closed && t.status() != d.statuses[d.closed] {
		meta = append(meta, t.status())
	}
	head = append(head, span{fit(strings.Join(meta, " · "), text-head.width()), style})

	body := []line{head}
	for _, l := range wrap(t.title(), text, 2) {
		body = append(body, line{{l, style}})
	}
	switch {
	case closed && !closedAt(t).IsZero():
		body = append(body, line{{"closed " + shortDate(closedAt(t)), dim}})
	case !closed && len(t.labels()) > 0:
		body = append(body, line{{fit(strings.Join(t.labels(), ", "), text), dim}})
	}

	rule := strings.Repeat("─", wide-2)
	lines := []line{{{"╭" + rule + "╮", dim}}}
	for _, l := range body {
		lines = append(lines, framed(slices.Concat(line{{" ", ""}}, l), wide-2))
	}
	return append(lines, line{{"╰" + rule + "╯", dim}})
}

func shortDate(t time.Time) string {
	if t.Year() == time.Now().Year() {
		return t.Format("2 Jan")
	}
	return t.Format("2 Jan 2006")
}

// wrap breaks s into at most maxLines lines of width w, ending in … if cut.
func wrap(s string, w, maxLines int) []string {
	var lines []string
	cur := ""
	for word := range strings.FieldsSeq(s) {
		for runes(word) > w { // a word longer than a line breaks mid-word
			if cur != "" {
				lines, cur = append(lines, cur), ""
			}
			r := []rune(word)
			lines, word = append(lines, string(r[:w])), string(r[w:])
		}
		switch {
		case cur == "":
			cur = word
		case runes(cur)+1+runes(word) <= w:
			cur += " " + word
		default:
			lines, cur = append(lines, cur), word
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	if len(lines) > maxLines {
		lines = lines[:maxLines]
		lines[maxLines-1] = fit(lines[maxLines-1], w-1) + "…"
	}
	return lines
}

// fit cuts s to w runes, marking the cut with ….
func fit(s string, w int) string {
	if runes(s) <= w {
		return s
	}
	if w <= 0 {
		return ""
	}
	return string([]rune(s)[:w-1]) + "…"
}

func runes(s string) int { return utf8.RuneCountInString(s) }

func terminal(out io.Writer) (fd int, ok bool) {
	f, ok := out.(*os.File)
	if !ok || !term.IsTerminal(int(f.Fd())) {
		return 0, false
	}
	return int(f.Fd()), true
}

// termWidth falls back to $COLUMNS, then 100, when out isn't a terminal.
func termWidth(out io.Writer) int {
	if fd, ok := terminal(out); ok {
		if w, _, err := term.GetSize(fd); err == nil {
			return w
		}
	}
	if w, err := strconv.Atoi(os.Getenv("COLUMNS")); err == nil && w > 0 {
		return w
	}
	return 100
}
