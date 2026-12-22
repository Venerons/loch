package format

import (
	"strings"
	"unicode/utf8"
)

const indentUnit = "  "

// output collects the lines of the formatted program. The comments at the end
// of the lines are kept apart until all the lines are known, to align them.
type output struct {
	lines []line
}

// line is a line of the program. The code contains line breaks if there are raw
// strings or general comments that span several lines. An empty line has
// neither code nor comment.
type line struct {
	indentation int
	code        string
	comment     string // at the end of the line; the code is empty if it continues the one above
}

func (o *output) last() *line {
	return &o.lines[len(o.lines)-1]
}

func (o *output) blankLine() {
	o.lines = append(o.lines, line{})
}

func (o *output) newLine(indentation int) {
	o.lines = append(o.lines, line{indentation: indentation})
}

// indentation returns the indentation of the current line.
func (o *output) indentation() int {
	return o.last().indentation
}

// atLineStart reports whether nothing has been written in the current line.
func (o *output) atLineStart() bool {
	return o.last().code == ""
}

// write adds a text to the current line.
func (o *output) write(text string) {
	o.last().code += text
}

// endWithComment adds a comment to the current line, after which there can only
// be a new line.
func (o *output) endWithComment(comment string) {
	o.last().code = strings.TrimRight(o.last().code, " ")
	o.last().comment = comment
}

// previousEndsWithComment reports whether the line before the current one ends
// with a comment that the current one can continue. That must be to the right of
// the indentation of the current line, otherwise it would not be possible to
// tell whether the author has aligned the two comments, as in:
//
//	{ // a comment
//	  // another comment
func (o *output) previousEndsWithComment() bool {
	i := len(o.lines) - 2
	for i >= 0 && o.lines[i].comment != "" && o.lines[i].code == "" {
		i-- // it continues a comment too: look for the first one
	}
	return i >= 0 && o.lines[i].comment != "" &&
		o.lines[i].width()+1 > o.indentation()*len(indentUnit)
}

// width returns the width in characters of the code of a line, which is that of
// its last part if it contains line breaks.
func (l line) width() int {
	if l.code == "" {
		return 0
	}
	if end := strings.LastIndexByte(l.code, '\n'); end >= 0 {
		return utf8.RuneCountInString(l.code[end+1:])
	}
	return l.indentation*len(indentUnit) + utf8.RuneCountInString(l.code)
}

// String returns the program. The comments at the end of consecutive lines
// begin in the same column, one space after the longest of those lines.
func (o *output) String() string {
	var text strings.Builder
	column := 0 // where to put the comments of the current group of lines
	for i, l := range o.lines {
		startsGroup := i == 0 || o.lines[i-1].comment == "" || strings.Contains(l.code, "\n")
		if l.comment != "" && startsGroup {
			column = 0
			for j := i; j < len(o.lines) && o.lines[j].comment != ""; j++ {
				if j > i && strings.Contains(o.lines[j].code, "\n") {
					break // it starts another group
				}
				column = max(column, o.lines[j].width()+1)
			}
		}

		if l.code != "" {
			text.WriteString(strings.Repeat(indentUnit, l.indentation))
			text.WriteString(l.code)
		}
		if l.comment != "" {
			text.WriteString(strings.Repeat(" ", column-l.width()))
			text.WriteString(l.comment)
		}
		text.WriteByte('\n')
	}
	return text.String()
}
