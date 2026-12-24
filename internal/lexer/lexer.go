// Package lexer turns Loch source code into tokens.
//
// Besides recognizing tokens, the lexer has two less obvious tasks: it inserts
// semicolons at the end of lines (SPEC.md, "Semicolons"), and it splits strings
// with interpolations into pieces (see token.StringHead).
package lexer

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/venerons/loch/internal/token"
)

const eof = -1

type lexer struct {
	source string
	offset int            // byte offset of the next character
	pos    token.Position // position of the next character
	start  int            // byte offset of the token being read

	tokens   []token.Token
	comments []token.Token

	// interpolations describes the "${" that are currently open, from the
	// outermost to the innermost. For each of them it counts the braces opened
	// inside the expression and not yet closed. A "}" found when the count is
	// zero closes the interpolation, and the lexer goes back to reading the
	// text of the string.
	interpolations []int
}

// Tokenize returns the tokens of a source file. The last one is always
// token.EOF. It stops at the first error, which is a *token.Error.
func Tokenize(file, source string) ([]token.Token, error) {
	tokens, _, err := Scan(file, source)
	return tokens, err
}

// Scan is like Tokenize, but it also returns the comments, which only matter to
// the tools that work on the source code.
func Scan(file, source string) (tokens, comments []token.Token, err error) {
	l := &lexer{
		source: strings.TrimPrefix(source, "\uFEFF"), // byte order mark
		pos:    token.Position{File: file, Line: 1, Column: 1},
	}

	// Errors are reported with a panic by fail, so that the scanning functions
	// need not pass them along; here the panic becomes an ordinary error.
	defer func() {
		if r := recover(); r != nil {
			lexError, ok := r.(*token.Error)
			if !ok {
				panic(r) // a bug in the lexer
			}
			tokens, comments, err = nil, nil, lexError
		}
	}()

	for {
		l.next()
		if l.tokens[len(l.tokens)-1].Kind == token.EOF {
			return l.tokens, l.comments, nil
		}
	}
}

func (l *lexer) fail(pos token.Position, format string, args ...any) {
	panic(&token.Error{Pos: pos, Message: fmt.Sprintf(format, args...)})
}

// failIncomplete reports that the file ends inside something that can span
// several lines.
func (l *lexer) failIncomplete(pos token.Position, message string) {
	panic(&token.Error{Pos: pos, Message: message, Incomplete: true})
}

// peek returns the next character without consuming it, or eof.
func (l *lexer) peek() rune {
	if l.offset >= len(l.source) {
		return eof
	}
	r, size := utf8.DecodeRuneInString(l.source[l.offset:])
	if r == utf8.RuneError && size == 1 {
		l.fail(l.pos, "invalid UTF-8 encoding")
	}
	return r
}

// advance consumes the next character and returns it.
func (l *lexer) advance() rune {
	r := l.peek()
	if r == eof {
		return eof
	}
	l.offset += utf8.RuneLen(r)
	if r == '\n' {
		l.pos.Line++
		l.pos.Column = 1
	} else {
		l.pos.Column++
	}
	return r
}

// hasPrefix reports whether the text still to be read starts with s.
func (l *lexer) hasPrefix(s string) bool {
	return strings.HasPrefix(l.source[l.offset:], s)
}

// skip consumes n characters.
func (l *lexer) skip(n int) {
	for range n {
		l.advance()
	}
}

func (l *lexer) emit(kind token.Kind, text string, pos token.Position) {
	l.tokens = append(l.tokens, token.Token{Kind: kind, Text: text, Pos: pos, Start: l.start, End: l.offset})
}

// addComment records the comment that has just been read.
func (l *lexer) addComment(pos token.Position, start int) {
	l.comments = append(l.comments, token.Token{
		Kind: token.Comment, Text: l.source[start:l.offset], Pos: pos, Start: start, End: l.offset,
	})
}

// next reads the next token and appends it to l.tokens.
func (l *lexer) next() {
	if l.skipSpace() {
		return // a semicolon was inserted
	}

	start := l.pos
	l.start = l.offset
	r := l.peek()
	switch {
	case r == eof:
		if len(l.interpolations) > 0 {
			l.fail(start, "string interpolation not closed")
		}
		l.emit(token.EOF, "", start)
	case isLetter(r):
		l.identifier()
	case isDecimal(r), r == '.' && l.offset+1 < len(l.source) && isDecimal(rune(l.source[l.offset+1])):
		l.number()
	case r == '"':
		l.advance()
		l.stringPiece(start, token.String, token.StringHead)
	case r == '`':
		l.rawString()
	default:
		l.operator()
	}
}

// skipSpace skips white space and comments. If it reaches the end of a line, or
// of the file, after a token that can end a statement, it inserts a semicolon
// and returns true.
func (l *lexer) skipSpace() bool {
	for {
		start, offset := l.pos, l.offset
		endOfLine := false
		switch {
		case l.peek() == ' ', l.peek() == '\t', l.peek() == '\r':
			l.advance()
		case l.peek() == '\n':
			l.advance()
			endOfLine = true
		case l.peek() == eof:
			if !l.endsStatement() {
				return false
			}
			endOfLine = true
		case l.hasPrefix("//"):
			for l.peek() != '\n' && l.peek() != eof {
				l.advance()
			}
			l.addComment(start, offset)
		case l.hasPrefix("/*"):
			l.generalComment()
			l.addComment(start, offset)
			// A comment that spans several lines counts as a newline.
			endOfLine = l.pos.Line > start.Line
		default:
			return false
		}

		if endOfLine && len(l.interpolations) > 0 {
			l.fail(start, "newline in string interpolation")
		}
		if endOfLine && l.endsStatement() && !l.nextLineContinues() {
			l.start = l.offset
			l.emit(token.Semicolon, "\n", start)
			return true
		}
	}
}

// endsStatement reports whether the last token requires a semicolon if it is
// followed by a newline.
func (l *lexer) endsStatement() bool {
	if len(l.tokens) == 0 {
		return false
	}
	switch l.tokens[len(l.tokens)-1].Kind {
	case token.Ident, token.Int, token.Float, token.String, token.StringTail,
		token.Break, token.Continue, token.Return,
		token.Increment, token.Decrement,
		token.RightParen, token.RightBracket, token.RightBrace:
		return true
	}
	return false
}

// nextLineContinues reports whether the next line that contains something, other
// than comments, continues the current one because it begins with a selector,
// such as .name or ?.name, or a type assertion. In an import, instead, the period is
// followed by a string:
//
//	import (
//	  "std/os"
//	  . "std/strings"
//	)
func (l *lexer) nextLineContinues() bool {
	ahead := *l
	ahead.tokens = nil // without tokens, skipSpace inserts no semicolons
	ahead.comments = nil
	ahead.skipSpace()
	if ahead.hasPrefix("?.") {
		return true // no statement can begin with it
	}
	if ahead.peek() != '.' {
		return false
	}
	ahead.advance()
	ahead.skipSpace()
	return isLetter(ahead.peek()) || ahead.peek() == '('
}

// generalComment skips a /* comment */, which may contain other comments.
func (l *lexer) generalComment() {
	start := l.pos
	depth := 0
	for {
		switch {
		case l.hasPrefix("/*"):
			l.skip(2)
			depth++
		case l.hasPrefix("*/"):
			l.skip(2)
			depth--
			if depth == 0 {
				return
			}
		case l.advance() == eof:
			l.failIncomplete(start, "comment not closed")
		}
	}
}

// identifier reads an identifier or a keyword. After a dot there can only be the
// name of a member, so a keyword is an identifier like any other: o.type.
func (l *lexer) identifier() {
	pos, start := l.pos, l.offset
	for isLetter(l.peek()) || unicode.IsDigit(l.peek()) {
		l.advance()
	}
	name := l.source[start:l.offset]
	afterDot := false
	if len(l.tokens) > 0 {
		previous := l.tokens[len(l.tokens)-1].Kind
		afterDot = previous == token.Dot || previous == token.OptionalDot
	}
	if keyword, ok := token.Keywords[name]; ok && !afterDot {
		l.emit(keyword, "", pos)
	} else {
		l.emit(token.Ident, name, pos)
	}
}

func (l *lexer) operator() {
	pos := l.pos

	// Braces matter for interpolations: see lexer.interpolations.
	if n := len(l.interpolations); n > 0 {
		switch {
		case l.peek() == '{':
			l.interpolations[n-1]++
		case l.peek() == '}' && l.interpolations[n-1] > 0:
			l.interpolations[n-1]--
		case l.peek() == '}':
			l.interpolations = l.interpolations[:n-1]
			l.advance()
			l.stringPiece(pos, token.StringTail, token.StringMiddle)
			return
		}
	}

	// The next token is the longest one that matches, so try 3 characters
	// first, then 2, then 1. Operators are ASCII, so characters are bytes.
	for length := 3; length >= 1; length-- {
		if l.offset+length > len(l.source) {
			continue
		}
		if kind, ok := token.Operators[l.source[l.offset:l.offset+length]]; ok {
			l.skip(length)
			l.emit(kind, "", pos)
			return
		}
	}
	l.fail(pos, "unexpected character %q", l.peek())
}

// number reads an integer or floating-point literal.
func (l *lexer) number() {
	pos, start := l.pos, l.offset

	if l.peek() == '0' && l.offset+1 < len(l.source) {
		base, isDigit := "", isDecimal
		switch l.source[l.offset+1] {
		case 'b', 'B':
			base, isDigit = "binary", func(r rune) bool { return r == '0' || r == '1' }
		case 'o', 'O':
			base, isDigit = "octal", func(r rune) bool { return r >= '0' && r <= '7' }
		case 'x', 'X':
			base, isDigit = "hexadecimal", isHex
		}
		if base != "" {
			l.skip(2)
			if l.peek() == '_' {
				l.advance()
			}
			l.digits(isDigit, base+" literal")
			if isDecimal(l.peek()) {
				l.fail(l.pos, "invalid digit %q in %s literal", l.peek(), base)
			}
			l.emit(token.Int, l.source[start:l.offset], pos)
			return
		}
	}

	kind := token.Int
	if l.peek() != '.' {
		l.digits(isDecimal, "number")
	}
	// In 0..10 the dot belongs to the range operator, not to the number.
	if l.peek() == '.' && !l.hasPrefix("..") {
		kind = token.Float
		l.advance()
		if isDecimal(l.peek()) {
			l.digits(isDecimal, "number")
		}
	}
	if l.peek() == 'e' || l.peek() == 'E' {
		kind = token.Float
		l.advance()
		if l.peek() == '+' || l.peek() == '-' {
			l.advance()
		}
		l.digits(isDecimal, "exponent")
	}

	text := l.source[start:l.offset]
	if kind == token.Int && len(text) > 1 && text[0] == '0' {
		l.fail(pos, "invalid number %s: use the prefix 0o for octal numbers", text)
	}
	l.emit(kind, text, pos)
}

// digits reads one or more digits, which may be separated by single
// underscores. The description of what is being read is used in errors.
func (l *lexer) digits(isDigit func(rune) bool, what string) {
	for {
		if !isDigit(l.peek()) {
			if l.offset > 0 && l.source[l.offset-1] == '_' {
				l.fail(l.pos, "_ must separate successive digits")
			}
			l.fail(l.pos, "%s has no digits", what)
		}
		for isDigit(l.peek()) {
			l.advance()
		}
		if l.peek() != '_' {
			return
		}
		l.advance()
	}
}

func (l *lexer) rawString() {
	pos := l.pos
	l.advance()
	var text strings.Builder
	for {
		switch r := l.advance(); r {
		case eof:
			l.failIncomplete(pos, "string not closed")
		case '`':
			l.emit(token.String, text.String(), pos)
			return
		case '\r':
			// Discarded, so that the value does not depend on how the editor
			// ends lines.
		default:
			text.WriteRune(r)
		}
	}
}

// stringPiece reads the text of an interpreted string up to the closing quote,
// in which case it emits a token of kind atQuote, or up to the beginning of an
// interpolation, in which case it emits one of kind atInterpolation.
func (l *lexer) stringPiece(pos token.Position, atQuote, atInterpolation token.Kind) {
	var text strings.Builder
	for {
		if l.hasPrefix("${") {
			l.skip(2)
			l.interpolations = append(l.interpolations, 0)
			l.emit(atInterpolation, text.String(), pos)
			return
		}
		switch l.peek() {
		case eof, '\n':
			l.fail(pos, "string not closed")
		case '"':
			l.advance()
			l.emit(atQuote, text.String(), pos)
			return
		case '\\':
			l.escape(&text)
		default:
			text.WriteRune(l.advance())
		}
	}
}

var simpleEscapes = map[rune]byte{
	'a': '\a', 'b': '\b', 'f': '\f', 'n': '\n', 'r': '\r', 't': '\t', 'v': '\v',
	'\\': '\\', '"': '"', '$': '$',
}

// escape reads an escape sequence and writes the text it represents.
func (l *lexer) escape(text *strings.Builder) {
	pos := l.pos
	l.advance() // the backslash
	r := l.advance()
	if char, ok := simpleEscapes[r]; ok {
		text.WriteByte(char)
		return
	}

	length := map[rune]int{'x': 2, 'u': 4, 'U': 8}[r]
	if length == 0 {
		l.fail(pos, "unknown escape sequence")
	}
	code := uint32(0)
	for range length {
		if !isHex(l.peek()) {
			l.fail(pos, "escape sequence \\%c needs %d hexadecimal digits", r, length)
		}
		code = code*16 + hexValue(l.advance())
	}
	if r == 'x' {
		text.WriteByte(byte(code))
		return
	}
	// The first test avoids that a large value becomes a negative rune.
	if code > unicode.MaxRune || !utf8.ValidRune(rune(code)) {
		l.fail(pos, "invalid Unicode code point U+%04X", code)
	}
	text.WriteRune(rune(code))
}

func isLetter(r rune) bool {
	return r == '_' || unicode.IsLetter(r)
}

func isDecimal(r rune) bool {
	return r >= '0' && r <= '9'
}

func isHex(r rune) bool {
	return isDecimal(r) || r >= 'a' && r <= 'f' || r >= 'A' && r <= 'F'
}

func hexValue(r rune) uint32 {
	switch {
	case r >= 'a':
		return uint32(r-'a') + 10
	case r >= 'A':
		return uint32(r-'A') + 10
	}
	return uint32(r - '0')
}
