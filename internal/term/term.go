// Package term is plain terminal output: colour that honours NO_COLOR and
// --no-color, column padding and short ages.
package term

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	xterm "golang.org/x/term"
)

// Style colours text when enabled.
type Style struct{ Enabled bool }

// NewStyle enables colour when w is a terminal, unless NO_COLOR is set or
// noColor.
func NewStyle(w io.Writer, noColor bool) Style {
	f, ok := w.(*os.File)
	return Style{Enabled: ok && !noColor && os.Getenv("NO_COLOR") == "" && xterm.IsTerminal(int(f.Fd()))}
}

func (s Style) wrap(code, text string) string {
	if !s.Enabled || text == "" {
		return text
	}
	return "\x1b[" + code + "m" + text + "\x1b[0m"
}

func (s Style) Bold(t string) string   { return s.wrap("1", t) }
func (s Style) Dim(t string) string    { return s.wrap("2", t) }
func (s Style) Red(t string) string    { return s.wrap("31", t) }
func (s Style) Green(t string) string  { return s.wrap("32", t) }
func (s Style) Yellow(t string) string { return s.wrap("33", t) }
func (s Style) Cyan(t string) string   { return s.wrap("36", t) }

// Link makes text a clickable OSC 8 hyperlink to url; terminals without OSC 8
// show the text alone.
func (s Style) Link(url, text string) string {
	if !s.Enabled || url == "" || text == "" {
		return text
	}
	return "\x1b]8;;" + url + "\x1b\\" + text + "\x1b]8;;\x1b\\"
}

// The operator's UI colours for what happened to a PR: the nearest of the 256
// terminal colours to its dark theme's purple, green, amber and orange.
func (s Style) Merged(t string) string        { return s.wrap("38;5;177", t) }
func (s Style) Created(t string) string       { return s.wrap("38;5;78", t) }
func (s Style) Updated(t string) string       { return s.wrap("38;5;214", t) }
func (s Style) NeedsApproval(t string) string { return s.wrap("38;5;209", t) }

// Clean makes text from elsewhere (PR titles, log messages) safe to print on
// one line: control characters, which could drive the terminal, become
// spaces, and so do the invisible ones that reorder text.
func Clean(text string) string {
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
			return ' '
		}
		return r
	}, text)), " ")
}

// Truncate shortens plain text to width runes.
func Truncate(text string, width int) string {
	if utf8.RuneCountInString(text) <= width {
		return text
	}
	return string([]rune(text)[:width-1]) + "…"
}

// Table lays out plain rows in columns. colour, if not nil, styles a padded
// cell.
func Table(w io.Writer, rows [][]string, colour func(row, col int, cell string) string) {
	var widths []int
	for _, row := range rows {
		for c, cell := range row {
			if c == len(widths) {
				widths = append(widths, 0)
			}
			widths[c] = max(widths[c], utf8.RuneCountInString(cell))
		}
	}
	for r, row := range rows {
		last := len(row) - 1
		for last >= 0 && row[last] == "" {
			last--
		}
		var b strings.Builder
		for c := 0; c <= last; c++ {
			cell := row[c]
			pad := ""
			if c < last {
				pad = strings.Repeat(" ", widths[c]-utf8.RuneCountInString(cell)+2)
			}
			if colour != nil {
				cell = colour(r, c, cell)
			}
			b.WriteString(cell + pad)
		}
		_, _ = fmt.Fprintln(w, b.String())
	}
}

// Age is a duration in its largest unit: 45s, 28m, 7h, 6d.
func Age(d time.Duration) string {
	switch {
	case d < 0:
		return "0s"
	case d < time.Minute:
		return fmt.Sprintf("%ds", d/time.Second)
	case d < time.Hour:
		return fmt.Sprintf("%dm", d/time.Minute)
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", d/time.Hour)
	}
	return fmt.Sprintf("%dd", d/(24*time.Hour))
}
