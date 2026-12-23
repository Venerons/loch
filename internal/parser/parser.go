// Package parser turns the tokens of a Loch program into a syntax tree.
//
// It is a recursive descent parser: each production of the grammar in SPEC.md
// corresponds, more or less, to a method that consumes the tokens of that
// production and returns its node. This file contains the common machinery; the
// productions are in statements.go, expressions.go and types.go.
package parser

import (
	"fmt"

	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/lexer"
	"github.com/venerons/loch/internal/token"
)

type parser struct {
	tokens []token.Token
	index  int // index of the current token

	// interactive is true at the top level of an entry of the interactive
	// session, where any expression can be a statement.
	interactive bool

	// inHeader is true in the header of an if, for or switch statement, where
	// a "{" begins the block and not a map literal: in "for x in items {" the
	// brace does not belong to the expression. Inside parentheses or brackets
	// there is no ambiguity, and the flag is temporarily cleared.
	inHeader bool

	// blockDepth is the number of blocks that contain the current statement.
	blockDepth int

	// typeSwitch is the position of an "x.(type)" that has been read, but not
	// yet accepted as the header of a switch.
	typeSwitch *token.Position

	// function describes the function being parsed, or the top level.
	function *functionContext

	// bodiless is true if functions can be declared without a body, which only
	// the standard library does: see ParseLibrary.
	bodiless bool

	// roles is only used by Roles, and nil otherwise.
	roles map[int]Role
}

// functionContext is the information that does not cross function boundaries.
type functionContext struct {
	topLevel     bool
	returnsValue bool        // a return statement with values has been found
	yields       int         // the number of values of the first yield statement
	enclosing    []enclosing // statements that contain the current one
}

// enclosing is a statement that break and continue can refer to.
type enclosing struct {
	label  string
	isLoop bool
}

// Parse parses a source file. The error, if any, is a *token.Error that
// describes the first problem found.
func Parse(file, source string) (*ast.File, error) {
	return parse(file, source, &parser{})
}

// ParseEntry parses an entry of the interactive session. Unlike a file, an
// entry may contain expressions that are not calls, whose value is printed.
func ParseEntry(name, source string) (*ast.File, error) {
	return parse(name, source, &parser{interactive: true})
}

// ParseLibrary parses a module of the standard library. Its functions can have no
// body, if they are implemented in Go: in this case, the body is nil.
func ParseLibrary(name, source string) (*ast.File, error) {
	return parse(name, source, &parser{bodiless: true})
}

func parse(file, source string, p *parser) (*ast.File, error) {
	tokens, err := lexer.Tokenize(file, source)
	if err != nil {
		return nil, err
	}
	p.tokens = tokens
	return parseTokens(file, p)
}

func parseTokens(file string, p *parser) (tree *ast.File, err error) {
	// As in the lexer, fail reports errors with a panic, recovered here.
	defer func() {
		if r := recover(); r != nil {
			syntaxError, ok := r.(*token.Error)
			if !ok {
				panic(r) // a bug in the parser
			}
			tree, err = nil, syntaxError
		}
	}()

	p.function = &functionContext{topLevel: true}
	tree = &ast.File{Name: file}
	for !p.at(token.EOF) {
		switch {
		case p.accept(token.Semicolon): // an empty statement
			continue
		case p.at(token.Import) && len(tree.Statements) == 0:
			tree.Imports = append(tree.Imports, p.importDeclaration()...)
		case p.at(token.Ident) && p.peek(1).Kind == token.Define:
			p.fail(p.peek(1).Pos, "module variables must be declared with var, not :=")
		default:
			tree.Statements = append(tree.Statements, p.statement())
		}
		p.endOfStatement()
	}
	tree.HasDefer = hasDefer(tree.Statements)
	return tree, nil
}

func (p *parser) fail(pos token.Position, format string, args ...any) {
	panic(&token.Error{
		Pos:        pos,
		Message:    fmt.Sprintf(format, args...),
		Incomplete: p.at(token.EOF) && pos == p.current().Pos,
	})
}

// current returns the token to be parsed next.
func (p *parser) current() token.Token {
	return p.tokens[p.index]
}

// peek returns the token n places after the current one.
func (p *parser) peek(n int) token.Token {
	if p.index+n >= len(p.tokens) {
		return p.tokens[len(p.tokens)-1] // EOF
	}
	return p.tokens[p.index+n]
}

// at reports whether the current token is of the given kind.
func (p *parser) at(kind token.Kind) bool {
	return p.current().Kind == kind
}

// advance consumes the current token and returns it.
func (p *parser) advance() token.Token {
	t := p.current()
	if t.Kind != token.EOF {
		p.index++
	}
	return t
}

// accept consumes the current token if it is of the given kind.
func (p *parser) accept(kind token.Kind) bool {
	if p.at(kind) {
		p.advance()
		return true
	}
	return false
}

// expect consumes a token of the given kind, or fails if there is another one.
func (p *parser) expect(kind token.Kind) token.Token {
	if !p.at(kind) {
		p.fail(p.current().Pos, "expected %v, found %v", kind, p.current())
	}
	return p.advance()
}

// atMemberName reports whether the current token can be the name of a field or of
// an entry of a map. Keywords can be used too: where such a name is expected,
// they cannot have their usual meaning.
func (p *parser) atMemberName() bool {
	return p.at(token.Ident) || p.current().Kind.IsKeyword()
}

// memberName parses the name of a field.
func (p *parser) memberName() *ast.Ident {
	if !p.atMemberName() {
		p.expect(token.Ident) // which fails
	}
	name := &ast.Ident{At: p.here()}
	name.Name = p.advance().String()
	return name
}

// here returns the position of the current token, ready to be put in a node.
func (p *parser) here() ast.At {
	return ast.At{Position: p.current().Pos}
}

// withHeader calls parse with the given value of inHeader, then restores the
// previous one.
func (p *parser) withHeader(inHeader bool, parse func()) {
	previous := p.inHeader
	p.inHeader = inHeader
	parse()
	p.inHeader = previous
}

// commaSeparated parses a list of elements up to the closing token, which it
// consumes. A comma is allowed after the last element.
func (p *parser) commaSeparated(closing token.Kind, element func()) {
	p.withHeader(false, func() {
		for !p.at(closing) {
			element()
			if p.accept(token.Comma) {
				continue
			}
			if p.at(token.Semicolon) && p.current().Text == "\n" {
				p.fail(p.current().Pos, "expected a comma before the end of the line")
			}
			if !p.at(closing) {
				p.fail(p.current().Pos, "expected a comma or %v, found %v", closing, p.current())
			}
		}
	})
	p.expect(closing)
}
