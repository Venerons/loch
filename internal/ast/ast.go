// Package ast defines the syntax tree of Loch programs, built by the parser and
// executed by the interpreter.
//
// Only the constructs supported so far have a node: see the implementation
// stages in CLAUDE.md.
package ast

import "github.com/venerons/loch/internal/token"

// Node is an element of the syntax tree.
type Node interface {
	// Pos returns the position to use when reporting errors about the node. It
	// is not always the beginning of the node: for a+b it is the operator.
	Pos() token.Position
}

// At is embedded in every node to give it a position.
type At struct{ Position token.Position }

func (a At) Pos() token.Position { return a.Position }

// File is the content of a source file.
type File struct {
	Name       string
	Imports    []*Import
	Statements []Stmt
	HasDefer   bool // like Block.HasDefer
}

// Import is the import of a module. Name is "." if the exported names are
// imported directly, and empty if it is not specified.
type Import struct {
	At
	Name string
	Path string
}

// Expr is an expression. The marker method expr prevents other nodes from being
// used as expressions by mistake; the same goes for Stmt and Type.
type Expr interface {
	Node
	expr()
}

type (
	// Ident is a name used as an expression.
	Ident struct {
		At
		Name string
	}

	IntLit struct {
		At
		Value int64
	}

	FloatLit struct {
		At
		Value float64
	}

	StringLit struct {
		At
		Value string
	}

	// Interpolation is a string with interpolated expressions. Texts has one
	// element more than Values: the string is Texts[0], Values[0], Texts[1],
	// Values[1], and so on, ending with a text.
	Interpolation struct {
		At
		Texts  []string
		Values []Expr
	}

	ArrayLit struct {
		At
		Elements []Expr
	}

	// MapLit is a map or object literal.
	MapLit struct {
		At
		Entries []MapEntry
	}

	// FunctionLit is a function: a literal, or the function of a FunctionDecl.
	FunctionLit struct {
		At
		Signature Signature
		Body      *Block
		// ReturnsValue reports whether the body contains a return statement
		// with values, not counting those of nested functions.
		ReturnsValue bool
	}

	// Unary is an operator applied to one operand, such as -x.
	Unary struct {
		At
		Operator token.Kind
		Operand  Expr
	}

	// Binary is an operator applied to two operands. It includes the operators
	// that may not evaluate the right operand: &&, || and ??.
	Binary struct {
		At
		Operator    token.Kind
		Left, Right Expr
	}

	// Selector is x.name.
	Selector struct {
		At
		Object Expr
		Name   string
	}

	// Index is x[key].
	Index struct {
		At
		Object Expr
		Key    Expr
	}

	// Slice is x[low:high]. Low and High are nil if omitted.
	Slice struct {
		At
		Object    Expr
		Low, High Expr
	}

	// Call is function(arguments).
	Call struct {
		At
		Function  Expr
		Arguments []Expr
		Spread    bool // the last argument is followed by "..."
	}

	// Range is low..high, or low..<high if HalfOpen. It is not a value: it only
	// appears in "for ... in" statements and in the cases of a switch.
	Range struct {
		At
		Low, High Expr
		HalfOpen  bool
	}
)

// MapEntry is an entry of a map literal. A key written as a plain name has
// already been turned into a StringLit.
type MapEntry struct {
	Key, Value Expr
}

func (*Ident) expr()         {}
func (*IntLit) expr()        {}
func (*FloatLit) expr()      {}
func (*StringLit) expr()     {}
func (*Interpolation) expr() {}
func (*ArrayLit) expr()      {}
func (*MapLit) expr()        {}
func (*FunctionLit) expr()   {}
func (*Unary) expr()         {}
func (*Binary) expr()        {}
func (*Selector) expr()      {}
func (*Index) expr()         {}
func (*Slice) expr()         {}
func (*Call) expr()          {}
func (*Range) expr()         {}

// Stmt is a statement or a declaration.
type Stmt interface {
	Node
	stmt()
}

type (
	// VarDecl is "var names type = values". Type and Values may be missing. A
	// short declaration "names := values" is a VarDecl with Short set.
	VarDecl struct {
		At
		Names  []*Ident
		Type   Type
		Values []Expr
		Short  bool
	}

	// VarGroup is "var ( ... )".
	VarGroup struct {
		At
		Decls []*VarDecl
	}

	FunctionDecl struct {
		At
		Name     string
		Function *FunctionLit
	}

	// ExprStmt is an expression used as a statement. It is always a function
	// call, except in the interactive session.
	ExprStmt struct {
		At
		Expr Expr
	}

	// Assignment is "targets = values".
	Assignment struct {
		At
		Targets []Expr
		Values  []Expr
	}

	// Update is "target op= value". The statements x++ and x-- are represented
	// as x += 1 and x -= 1.
	Update struct {
		At
		Operator token.Kind // the binary operator, such as token.Plus for +=
		Target   Expr
		Value    Expr
	}

	Block struct {
		At
		Statements []Stmt
		// HasDefer reports whether some of the statements, not counting those
		// of nested blocks, are defer statements.
		HasDefer bool
	}

	// If is an if statement. Init may be nil; Else is nil, a *Block or an *If.
	If struct {
		At
		Init      Stmt
		Condition Expr
		Then      *Block
		Else      Stmt
	}

	// Switch is an expression switch. Init and Value may be nil.
	Switch struct {
		At
		Label string
		Init  Stmt
		Value Expr
		Cases []*Case
	}

	// For is a loop with an optional condition: "for { }", "for condition { }"
	// or "for init; condition; post { }". All three parts may be nil.
	For struct {
		At
		Label     string
		Init      Stmt
		Condition Expr
		Post      Stmt
		Body      *Block
	}

	// ForIn is "for names in value", with one or two names.
	ForIn struct {
		At
		Label string
		Names []*Ident
		Value Expr
		Body  *Block
	}

	// Break ends the statement with the given label, or the innermost one if
	// the label is empty.
	Break struct {
		At
		Label string
	}

	// Continue is like Break, but starts the next iteration of a loop.
	Continue struct {
		At
		Label string
	}

	Return struct {
		At
		Values []Expr
	}

	Throw struct {
		At
		Value Expr
	}

	Try struct {
		At
		Body    *Block
		Catches []*Catch
	}

	// Defer schedules a call for when the enclosing block ends.
	Defer struct {
		At
		Call *Call
	}
)

// Catch is a clause of a try statement. Name and Type may be missing.
type Catch struct {
	At
	Name string
	Type Type
	Body *Block
}

// Case is a clause of a switch statement.
type Case struct {
	At
	Default bool
	Items   []Expr // empty for the default clause; may contain *Range
	Body    *Block
}

func (*VarDecl) stmt()      {}
func (*VarGroup) stmt()     {}
func (*FunctionDecl) stmt() {}
func (*ExprStmt) stmt()     {}
func (*Assignment) stmt()   {}
func (*Update) stmt()       {}
func (*Block) stmt()        {}
func (*If) stmt()           {}
func (*Switch) stmt()       {}
func (*For) stmt()          {}
func (*ForIn) stmt()        {}
func (*Break) stmt()        {}
func (*Continue) stmt()     {}
func (*Return) stmt()       {}
func (*Throw) stmt()        {}
func (*Try) stmt()          {}
func (*Defer) stmt()        {}

// Type is a type annotation.
type Type interface {
	Node
	typ()
}

type (
	// NamedType is a type name, such as int, geometry.Point or iter[int].
	NamedType struct {
		At
		Module    string // empty if the name is not qualified
		Name      string
		Arguments []Type
	}

	// ArrayType is []Element.
	ArrayType struct {
		At
		Element Type
	}

	// MapType is map[Key]Value.
	MapType struct {
		At
		Key, Value Type
	}

	// OptionalType is ?Base.
	OptionalType struct {
		At
		Base Type
	}

	// FunctionType is fn(parameters) results.
	FunctionType struct {
		At
		Signature Signature
	}
)

func (*NamedType) typ()    {}
func (*ArrayType) typ()    {}
func (*MapType) typ()      {}
func (*OptionalType) typ() {}
func (*FunctionType) typ() {}

// Signature describes the parameters and results of a function.
type Signature struct {
	Parameters []Parameter
	Results    []Type
}

// Variadic reports whether the function accepts any number of arguments for its
// last parameter.
func (s Signature) Variadic() bool {
	return len(s.Parameters) > 0 && s.Parameters[len(s.Parameters)-1].Variadic
}

// Parameter is a function parameter. Name is empty in function types that only
// list the types; Type is nil if there is no annotation.
type Parameter struct {
	At
	Name     string
	Type     Type
	Variadic bool
}
