// Package format rewrites Loch programs in the canonical format, described in
// SPEC.md, "Formatting".
//
// A formatter could print the syntax tree, but the tree does not contain what
// the author has chosen and the format preserves: comments, line breaks, the
// spelling of strings and numbers. So this one works on the tokens. It copies
// the text of each token and comment from the source, and only decides the white
// space between them:
//
//   - this file decides the indentation and the empty lines;
//   - spacing.go decides the spaces between the tokens of a line;
//   - lines.go collects the lines and aligns the comments at their end.
//
// The parser is only needed to reject the files that are not valid, and to tell
// apart the tokens that have several uses (see parser.Role).
package format

import (
	"cmp"
	"errors"
	"slices"
	"strings"

	"github.com/venerons/loch/internal/lexer"
	"github.com/venerons/loch/internal/parser"
	"github.com/venerons/loch/internal/token"
)

// Source returns the canonical format of a program. The file name is only used
// in errors. If the program contains a syntax error, the error returned is a
// *token.Error.
func Source(file, source string) (string, error) {
	items, err := read(file, source)
	if err != nil {
		return "", err
	}
	f := &formatter{items: items, brackets: []*bracket{{kind: block, fresh: true}}}
	for f.index = range f.items {
		f.item()
	}
	result := f.output.String()

	// A mistake in this package must not damage the program of the user.
	written, err := read(file, result)
	if err != nil || !slices.Equal(significant(items), significant(written)) {
		return "", errors.New(file + ": cannot be formatted without changing the program, because of a bug in loch fmt")
	}
	return result, nil
}

// item is a token or a comment.
type item struct {
	token.Token
	source  string // as written by the author
	role    parser.Role
	endLine int // the line where it ends, which is not the first one for a raw string
}

// isAutomatic reports whether the item is a semicolon inserted by the lexer.
func (i item) isAutomatic() bool {
	return i.Kind == token.Semicolon && i.source == ""
}

// read divides a program into items, in the order in which they are written.
// The last one is always token.EOF.
func read(file, source string) ([]item, error) {
	tokens, comments, err := lexer.Scan(file, source)
	if err != nil {
		return nil, err
	}
	roles, err := parser.Roles(file, tokens)
	if err != nil {
		return nil, err
	}

	source = strings.TrimPrefix(source, "\uFEFF") // as the lexer does
	var items []item
	add := func(t token.Token, role parser.Role) {
		text := source[t.Start:t.End]
		items = append(items, item{Token: t, source: text, role: role, endLine: t.Pos.Line + strings.Count(text, "\n")})
	}
	for index, t := range tokens {
		add(t, roles[index])
	}
	for _, comment := range comments {
		if strings.HasPrefix(comment.Text, "//") {
			// Spaces at the end of a line, including the "\r" of Windows files.
			comment.End = comment.Start + len(strings.TrimRight(comment.Text, " \t\r"))
		}
		add(comment, 0)
	}
	// The end of the file can be in the same place as a semicolon, which was
	// added before it: hence the sort must be stable.
	slices.SortStableFunc(items, func(a, b item) int { return cmp.Compare(a.Start, b.Start) })
	return items, nil
}

// significant returns the texts of the items that must be the same before and
// after formatting: all of them, except the semicolons that have no effect.
func significant(items []item) []string {
	var texts []string
	semicolon := false // a semicolon has been found, and not yet added
	last := token.Semicolon
	for _, i := range items {
		switch i.Kind {
		case token.Semicolon:
			semicolon = true
			continue
		case token.Comment:
			texts = append(texts, i.source)
			continue
		case token.RightBrace, token.RightParen, token.EOF:
			semicolon = false
		}
		if semicolon && last != token.Semicolon && last != token.LeftBrace && last != token.Colon {
			texts = append(texts, ";")
		}
		semicolon = false
		texts = append(texts, i.source)
		last = i.Kind
	}
	return texts
}

// kind is a kind of brackets.
type kind int

const (
	block   kind = iota // statements, or the clauses of a switch or select; also the whole file
	body                // the content of a struct or interface type
	enum                // the enumerators
	literal             // the entries of a map or struct literal
	list                // everything in parentheses or square brackets, or in a "${...}"
)

// bracket is a pair of brackets that has been opened and not yet closed.
type bracket struct {
	kind    kind
	opening token.Kind

	// outer is the indentation of the closing bracket, if it begins a line, and
	// inner is that of the content. The content of several brackets opened on
	// the same line is indented only once:
	//
	//	list.each(fn (x) {
	//	  println(x)
	//	})
	outer, inner int

	// fresh is true if the next token begins a statement or an element of a
	// list. A line that does not begin with such a token continues the previous
	// one, and is indented by one more level.
	fresh bool

	// start is the indentation of the line where the current statement or
	// element begins.
	start int

	inHeader bool // in the header of an if, for or switch
	// conditional is the indentation of the line where the last if expression
	// begins: its branches are indented like that line.
	conditional int
	inClause    bool // for blocks: after a "case ...:" or "default:"
}

type formatter struct {
	items    []item
	index    int // of the current item
	brackets []*bracket
	output   output

	previous  item       // the last one written
	lastToken token.Kind // like previous, but not counting the comments
	lastLine  int        // the last line of the source used so far, even by a semicolon to remove
	// previousIsUnary is true if the last token is an operator with only one
	// operand, such as the "-" of "-x".
	previousIsUnary bool
	// atStart is true if nothing has been written after an opening bracket, or
	// the colon of a clause, except a comment on the same line.
	atStart bool
}

func (f *formatter) bracket() *bracket {
	return f.brackets[len(f.brackets)-1]
}

// next returns the first token after the current item.
func (f *formatter) next() item {
	for _, i := range f.items[f.index+1:] {
		if i.Kind != token.Comment {
			return i
		}
	}
	return f.items[f.index] // it is EOF
}

// item formats the current item.
func (f *formatter) item() {
	current := f.items[f.index]
	afterBlank := current.Pos.Line > f.lastLine+1
	f.lastLine = max(f.lastLine, current.endLine)
	switch {
	case current.Kind == token.EOF:
		return
	case current.isAutomatic():
		f.endStatement()
		return
	case current.Kind == token.Semicolon && f.isRedundant(current):
		f.endStatement()
		return
	}

	b := f.bracket()
	first := len(f.output.lines) == 0
	if first || current.Pos.Line > f.previous.endLine {
		if afterBlank && !first && !f.atStart && !isClosing(current.Kind) {
			f.output.blankLine()
		}
		f.output.newLine(f.indentation(current))
		f.atStart = false
	} else if f.spaceBefore(current) {
		f.output.write(" ")
	}

	if current.Kind == token.Comment {
		f.comment(current)
		f.previous = current
		return
	}

	f.output.write(current.source)
	f.atStart = false
	if b.fresh {
		b.start = f.output.indentation()
	}
	if current.role == parser.Conditional {
		b.inHeader = true
		b.conditional = f.output.indentation()
	} else if b.kind == block {
		switch current.Kind {
		case token.If, token.For, token.Switch:
			b.inHeader = true
		case token.Case, token.Default:
			b.inClause = true
		}
	}
	b.fresh = false

	switch current.Kind {
	case token.LeftParen, token.LeftBracket, token.LeftBrace, token.StringHead:
		f.open(current)
	case token.RightParen, token.RightBracket, token.RightBrace, token.StringTail:
		f.brackets = f.brackets[:len(f.brackets)-1]
	case token.Semicolon:
		f.endStatement()
	case token.Comma:
		b.fresh = b.kind == list || b.kind == literal || b.kind == enum
	case token.Colon: // of a clause, or of a label
		b.fresh = b.kind == block
		f.atStart = b.fresh
	}
	f.previousIsUnary = !endsOperand(f.lastToken)
	f.previous, f.lastToken = current, current.Kind
}

// endStatement records that the next token begins a statement. The semicolons in
// the header of a for statement do not end it.
func (f *formatter) endStatement() {
	b := f.bracket()
	b.fresh = !b.inHeader
}

// isRedundant reports whether a semicolon can be removed: it is an empty
// statement, or a line break or a closing bracket makes it unnecessary.
func (f *formatter) isRedundant(semicolon item) bool {
	next := f.next()
	return !f.bracket().inHeader &&
		(f.bracket().fresh || next.Pos.Line > semicolon.Pos.Line || isClosing(next.Kind) || next.Kind == token.EOF)
}

// open begins a pair of brackets.
func (f *formatter) open(opening item) {
	current := f.bracket()
	inner := &bracket{kind: list, opening: opening.Kind, outer: f.output.indentation(), fresh: true}
	if opening.Kind == token.LeftBrace {
		switch {
		case opening.role == parser.Literal:
			inner.kind = literal
		case f.lastToken == token.Enum:
			inner.kind = enum
		case f.lastToken == token.Struct, f.lastToken == token.Interface:
			inner.kind = body
		case opening.role == parser.LiteralBody:
			inner.kind = block
		case opening.role == parser.Branch:
			inner.kind = block
			inner.outer = current.conditional
			current.inHeader = false
		default:
			// The block of a statement is indented like the statement, even if
			// its header continues on more lines.
			inner.kind = block
			inner.outer = current.start
			current.inHeader = false
		}
	}
	inner.inner = inner.outer + 1
	f.brackets = append(f.brackets, inner)
	f.atStart = true
}

// indentation returns the indentation of a line that begins with an item.
func (f *formatter) indentation(first item) int {
	b := f.bracket()
	if isClosing(first.Kind) {
		return b.outer
	}
	if !b.fresh {
		return b.start + 1
	}
	if !b.inClause {
		return b.inner
	}

	if first.Kind == token.Case || first.Kind == token.Default ||
		first.Kind == token.Comment && f.refersToClause(first) {
		return b.inner
	}
	return b.inner + 1
}

// refersToClause reports whether a comment on its own line introduces the clause
// that follows it, if there is one. It could also be the end of the previous
// clause: the author says it with the indentation.
func (f *formatter) refersToClause(comment item) bool {
	previousLine := comment.endLine
	for _, i := range f.items[f.index+1:] {
		switch i.Kind {
		case token.Case, token.Default:
			startsLine := i.Pos.Line > previousLine
			return !startsLine || comment.Pos.Column <= i.Pos.Column
		case token.Comment:
			previousLine = i.endLine
		default:
			return false
		}
	}
	return false
}

// comment writes a comment. If it ends a line, the output will align it with
// those of the lines next to it.
func (f *formatter) comment(comment item) {
	startsLine := f.output.atLineStart()
	switch {
	case startsLine && f.continuesPrevious(comment):
		f.output.endWithComment(comment.source)
	case startsLine, comment.endLine > comment.Pos.Line, !f.endsLine(comment):
		f.output.write(comment.source)
	default:
		f.output.endWithComment(comment.source)
	}
}

// continuesPrevious reports whether a comment on its own line continues the one
// at the end of the line above, because the author has aligned them:
//
//	x.f() // a comment that
//	      // needs two lines
func (f *formatter) continuesPrevious(comment item) bool {
	return f.output.previousEndsWithComment() && f.previous.Kind == token.Comment &&
		comment.Pos.Line == f.previous.Pos.Line+1 && comment.Pos.Column == f.previous.Pos.Column
}

// endsLine reports whether nothing follows a comment on its line, except
// semicolons that will be removed.
func (f *formatter) endsLine(comment item) bool {
	for _, i := range f.items[f.index+1:] {
		if i.isAutomatic() || i.Kind == token.Semicolon && !f.bracket().inHeader {
			continue
		}
		return i.Kind == token.EOF || i.Pos.Line > comment.endLine
	}
	return true
}

func isClosing(k token.Kind) bool {
	return k == token.RightParen || k == token.RightBracket || k == token.RightBrace
}
