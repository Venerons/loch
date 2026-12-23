package parser

import (
	"github.com/venerons/loch/internal/token"
)

// Role tells apart the uses of a token that have the same form but a different
// meaning. For instance, the parentheses in "f(a, b)" contain arguments, while
// in "fn f() (int, string)" they contain the types of the results. The syntax
// tree does not keep this information, which only matters to who has to write
// the program, that is, to the package format.
type Role int

const (
	// Annotation is the role of the first token of a type that follows a name
	// or the parameters of a function: the "[" of "x []int", but not that of
	// "x[0]".
	Annotation Role = iota + 1
	// Literal is the role of the "{" of a map or struct literal.
	Literal
	// Function is the role of the "fn" of a function literal or of a method. In
	// a function type, "fn" has no role.
	Function
	// LiteralBody is the role of the "{" of the body of a function literal.
	LiteralBody
	// Conditional is the role of the "if" of an if expression.
	Conditional
	// Branch is the role of the "{" of the branches of an if expression.
	Branch
)

// Roles parses a source file, given its tokens, and returns the roles of those
// that have one, by index. The error is the same that Parse would return.
func Roles(file string, tokens []token.Token) (map[int]Role, error) {
	p := &parser{tokens: tokens, roles: make(map[int]Role)}
	if _, err := parseTokens(file, p); err != nil {
		return nil, err
	}
	return p.roles, nil
}

// mark gives a role to the current token. The parser may go back and read some
// tokens again, as in typeArgument: what it has marked in the meantime is still
// right, because a type is never mistaken for one of the other roles.
func (p *parser) mark(role Role) {
	if p.roles != nil {
		p.roles[p.index] = role
	}
}
