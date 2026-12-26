// Package ast defines the syntax tree of Loch programs, built by the parser and
// executed by the interpreter.
//
// Only the constructs supported so far have a node: see the implementation
// stages in CLAUDE.md.
//
// Some nodes have a field Static, which is not set by the parser but by the
// checker: it contains the static types that the interpreter needs to execute
// the node. In this way type annotations and inferred types are only examined
// once, and the interpreter sees no difference between them. The locations of the
// variables are set by the resolver instead: see Location.
package ast

import (
	"strings"

	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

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
	Frame      Frame
}

// ExportedNames returns the names declared with export, in order. It may include
// the blank identifier.
func (f *File) ExportedNames() []string {
	return f.declaredNames(true)
}

// OwnNames returns the names that the file gives to something at its top level:
// those that it declares, and those of the modules that it imports. The names
// imported with "import ." are not included, and must not hide them.
func (f *File) OwnNames() []string {
	names := f.declaredNames(false)
	for _, spec := range f.Imports {
		if spec.Name != "." {
			names = append(names, spec.Name)
		}
	}
	return names
}

func (f *File) declaredNames(onlyExported bool) []string {
	var names []string
	add := func(name string, exported bool) {
		if exported || !onlyExported {
			names = append(names, name)
		}
	}
	addVariables := func(decl *VarDecl) {
		for _, name := range decl.Names {
			add(name.Name, decl.Exported)
		}
	}
	for _, statement := range f.Statements {
		switch n := statement.(type) {
		case *VarDecl:
			addVariables(n)
		case *VarGroup:
			for _, decl := range n.Decls {
				addVariables(decl)
			}
		case *TypeDecl:
			add(n.Name, n.Exported)
		case *FunctionDecl:
			add(n.Name, n.Exported)
		}
	}
	return names
}

// Import is the import of a module. Name is the name given to the module, or "."
// if its exported names are imported directly.
type Import struct {
	At
	Name string
	Path string
}

// IsStandard reports whether the module is part of the standard library, and
// not a file.
func (i *Import) IsStandard() bool {
	return strings.HasPrefix(i.Path, "std/")
}

// Expr is an expression. The marker method expr prevents other nodes from being
// used as expressions by mistake; the same goes for Stmt and Type.
type Expr interface {
	Node
	expr()
}

type (
	// Ident is a name used as an expression, or the name of a new variable.
	Ident struct {
		At
		Name     string
		Location *Location // nil for the blank identifier, and for the names of types
	}

	// IntLit is an integer literal. Its type is not always int: in
	// "var x float = 1" it is float. The same goes for FloatLit.
	IntLit struct {
		At
		Value  int64
		Static *types.Type
	}

	FloatLit struct {
		At
		Value  float64
		Static *types.Type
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
		Static   *types.Type
	}

	// MapLit is a map or object literal.
	MapLit struct {
		At
		Entries []MapEntry
		Static  *types.Type
	}

	// FunctionLit is a function: a literal, or the function of a FunctionDecl.
	FunctionLit struct {
		At
		Signature Signature
		// Body is nil if the function is implemented in Go: this is only
		// possible in the standard library.
		Body *Block
		// ReturnsValue reports whether the body contains a return statement
		// with values, not counting those of nested functions.
		ReturnsValue bool
		// Yields is the number of values of the first yield statement in the
		// body, not counting those of nested functions. It is 0 if there is
		// none; otherwise, this is an iterator function.
		Yields int
		Static *types.Type
		// Iterator is the type of the iterators that an iterator function
		// creates.
		Iterator *types.Type

		Frame Frame
		// Parameters tells where to put the arguments of a call. The first one
		// is the receiver, if this is a method. Their indexes are always
		// consecutive, starting from 0, also if some of them have no name.
		Parameters []*Location
		// Captured contains the variables of the enclosing functions that this
		// one uses. The locations are relative to the function that creates it.
		Captured []*Location
	}

	// StructLit creates a struct. Type is the name of its type, which is an
	// *Ident or a *Selector, or an *Index if it has type arguments.
	StructLit struct {
		At
		Type   Expr
		Fields []FieldValue
		Static *types.Type
	}

	// TypeExpr is a type literal used as an expression, to convert a value as
	// in []int(x), or as a type argument, as in channel[[]int](). Type names used in the same way are ordinary identifiers.
	TypeExpr struct {
		At
		Type Type
	}

	// Unary is an operator applied to one operand, such as -x.
	Unary struct {
		At
		Operator token.Kind
		Operand  Expr
		Static   *types.Type // of the operand
	}

	// Binary is an operator applied to two operands. It includes the operators
	// that may not evaluate the right operand: &&, || and ??.
	Binary struct {
		At
		Operator    token.Kind
		Left, Right Expr
		Static      *types.Type // of the result, only for ??
		// Operands is the type in which the operation is performed, if both
		// operands certainly have a predeclared type: it is float for an int
		// and a float. Otherwise, and in the interactive session, it is nil.
		Operands *types.Type
	}

	// TypeTest is "value is type".
	TypeTest struct {
		At
		Value  Expr
		Type   Type
		Static *types.Type // the type
	}

	// IfExpr is an if used as an expression: its value is the one of the branch
	// chosen by the condition. Init may be nil. In a chain, Else is another
	// IfExpr.
	IfExpr struct {
		At
		Init      Stmt
		Condition Expr
		Then      Expr
		Else      Expr
		Static    *types.Type
	}

	// Selector is x.name.
	Selector struct {
		At
		Object Expr
		Name   string
		Static *types.Type // of the enum, if this is one of its enumerators
		// ObjectType is the type of x. It is nil if x is a module or a type, for
		// the calls that use uniform function call syntax, and in the interactive
		// session.
		ObjectType *types.Type

		// Uniform is set by the checker, for the function of a call. It is true
		// if x has no member with this name, so that x.name(...) is name(x, ...).
		Uniform bool
		// Location is that of the variable called name, for the function of a
		// call. It is nil if there is none.
		Location *Location
	}

	// OptionalChain is object?.rest: its value is nil if the object is nil.
	// Otherwise, it is that of Rest, which is all that follows, up to the end of
	// the chain of selectors, indexes and calls, applied to the node Present in
	// the place of the object. For example, a?.b(c).d consists of the object a and
	// of the rest Present.b(c).d, which is not evaluated at all if a is nil. In
	// a?.b?.c, the rest is another chain, with the object Present.b.
	OptionalChain struct {
		At
		Object  Expr
		Present *Present
		Rest    Expr
	}

	// Present is the value of the object of an OptionalChain, inside its rest.
	Present struct {
		At
		Object   Expr        // the same as the chain, for error messages
		Static   *types.Type // the type of the object, without nil
		Location *Location   // where the chain puts the value
	}

	// Index is x[key]. If x is a generic type or function, the key is its type
	// argument, and Others contains the ones after it.
	Index struct {
		At
		Object Expr
		Key    Expr
		Others []Expr
		// ObjectType is the type of x, if it is a value. It is nil in the
		// interactive session, like KeyType.
		ObjectType *types.Type
		// KeyType is the type of key, if x is an array or a string.
		KeyType *types.Type
		// Instance is the function denoted by the expression, if x is a generic
		// function.
		Instance *types.Instance
	}

	// Slice is x[low:high]. Low and High are nil if omitted.
	Slice struct {
		At
		Object    Expr
		Low, High Expr
	}

	// TypeAssertion is x.(type). Type is nil in the header of a type switch,
	// where the keyword "type" takes its place.
	TypeAssertion struct {
		At
		Object Expr
		Type   Type
		Static *types.Type // the required type
	}

	// Call is function(arguments), a conversion, or the creation of a channel or
	// of a mutex.
	Call struct {
		At
		Static    *types.Type // the type T of T(...), nil for the other calls
		Function  Expr
		Arguments []Expr
		Spread    bool // the last argument is followed by "..."
		// Instance is the function to call, if it is a generic function called
		// without type arguments, which the checker has inferred.
		Instance *types.Instance
		// Native is the function to call, if it is certainly one that is
		// implemented in Go, which is never the case in the interactive session. In a call x.f(...), x is its first argument if
		// Uniform is true in the selector.
		Native *NativeFunction
	}

	// NativeFunction denotes a predeclared function, or one that the standard
	// library declares without a body.
	NativeFunction struct {
		Module string // empty for the predeclared functions
		Name   string
		Static *types.Type // if it is generic, in terms of its type parameters
	}

	// Spawn is "spawn call".
	Spawn struct {
		At
		Call *Call
		// Static is the type of the task. It is nil if the function is dynamic,
		// so that its results are only known at run time.
		Static *types.Type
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

// FieldValue gives a value to a field in a struct literal.
type FieldValue struct {
	At
	Name  string
	Value Expr
}

func (*Ident) expr()         {}
func (*StructLit) expr()     {}
func (*TypeExpr) expr()      {}
func (*TypeAssertion) expr() {}
func (*IntLit) expr()        {}
func (*FloatLit) expr()      {}
func (*StringLit) expr()     {}
func (*Interpolation) expr() {}
func (*ArrayLit) expr()      {}
func (*MapLit) expr()        {}
func (*FunctionLit) expr()   {}
func (*Unary) expr()         {}
func (*Binary) expr()        {}
func (*IfExpr) expr()        {}
func (*TypeTest) expr()      {}
func (*Selector) expr()      {}
func (*OptionalChain) expr() {}
func (*Present) expr()       {}
func (*Index) expr()         {}
func (*Slice) expr()         {}
func (*Call) expr()          {}
func (*Spawn) expr()         {}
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
		Names    []*Ident
		Type     Type
		Values   []Expr
		Short    bool
		Exported bool
		Static   []*types.Type // of the variables
		// Exists tells which variables already exist in the same block, so that
		// a short declaration only assigns them.
		Exists []bool
	}

	// VarGroup is "var ( ... )".
	VarGroup struct {
		At
		Decls []*VarDecl
	}

	FunctionDecl struct {
		At
		Name           string
		TypeParameters []TypeParameter
		Generic        *types.Generic // nil if there are no type parameters
		Function       *FunctionLit
		Exported       bool
		Location       *Location
	}

	// MethodDecl is "fn (receiver) name(parameters) { ... }".
	MethodDecl struct {
		At
		Receiver Parameter // its type is a *NamedType
		Name     string
		Function *FunctionLit
		Static   *types.Type // of the receiver
	}

	// TypeDecl is "type name type", or "alias name = type".
	TypeDecl struct {
		At
		Name           string
		TypeParameters []TypeParameter
		Type           Type
		Alias          bool
		Exported       bool
	}

	// ExprStmt is an expression used as a statement. It is always a function
	// call, possibly preceded by spawn, except in the interactive session.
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
		IsStep   bool        // it is x++ or x--
		Operands *types.Type // see Binary
	}

	Block struct {
		At
		End        token.Position // of the closing brace; not set for the clauses of a switch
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

	// TypeSwitch is "switch name := value.(type)". Init may be nil, and Name may
	// be empty.
	TypeSwitch struct {
		At
		Label string
		Init  Stmt
		Name  string
		Value Expr
		Cases []*TypeCase
		// Complete is true if the cases include all the types that the value can
		// have, so that one of them is always executed.
		Complete bool
	}

	// Select is "select { cases }".
	Select struct {
		At
		Label string
		Cases []*SelectCase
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
		// Renewed contains the variables declared by Init that each iteration
		// must have for itself, because some functions capture them.
		Renewed []*Location
	}

	// ForIn is "for names in value", with one or two names.
	ForIn struct {
		At
		Label  string
		Names  []*Ident
		Value  Expr
		Body   *Block
		Static []*types.Type // of the variables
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
		Count  int // the number of results of the function, set by the resolver
	}

	// Yield produces the next value, or pair of values, of an iterator.
	Yield struct {
		At
		Values []Expr
		Count  int // the number of values that the iterator gives, set by the resolver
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
	Name   string
	Type   Type
	Body   *Block
	Static *types.Type // the type of the errors to catch

	Location *Location // of the variable, if there is one
}

// SelectCase is a clause of a select statement: "case name := channel.receive()",
// where the name may be empty, "case channel.send(value)", or default.
type SelectCase struct {
	At
	Default  bool
	Name     string
	Channel  Expr
	Value    Expr        // nil to receive
	Variable *types.Type // of the variable
	Location *Location   // of the variable, if there is one
	Body     *Block
}

// Case is a clause of a switch statement.
type Case struct {
	At
	Default bool
	Items   []Expr // empty for the default clause; may contain *Range
	Body    *Block
}

// TypeCase is a clause of a type switch.
type TypeCase struct {
	At
	Default bool
	Types   []Type // the case nil is a *NamedType with name "nil"
	Body    *Block

	Static   []*types.Type // the types to compare with
	Variable *types.Type   // the type of the variable in this clause
	Location *Location     // of the variable, if there is one
}

func (*VarDecl) stmt()      {}
func (*MethodDecl) stmt()   {}
func (*TypeDecl) stmt()     {}
func (*TypeSwitch) stmt()   {}
func (*Select) stmt()       {}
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
func (*Yield) stmt()        {}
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

	// UnionType is A | B | ...
	UnionType struct {
		At
		Members []Type
	}

	// FunctionType is fn(parameters) results.
	FunctionType struct {
		At
		Signature Signature
	}

	StructType struct {
		At
		Fields []Field
	}

	// InterfaceType lists the methods that a type must have, directly or
	// through other interfaces.
	InterfaceType struct {
		At
		Methods  []InterfaceMethod
		Embedded []*NamedType
	}

	EnumType struct {
		At
		Members []EnumMember
	}
)

// Field is a field of a struct. The name of an embedded field is the one of its
// type.
type Field struct {
	At
	Name     string
	Type     Type
	Embedded bool
}

type InterfaceMethod struct {
	At
	Name      string
	Signature Signature
}

// EnumMember is an enumerator, with the value given to it explicitly or not.
type EnumMember struct {
	At
	Name  string
	Value int64
}

func (*NamedType) typ()     {}
func (*StructType) typ()    {}
func (*InterfaceType) typ() {}
func (*EnumType) typ()      {}
func (*ArrayType) typ()     {}
func (*MapType) typ()       {}
func (*OptionalType) typ()  {}
func (*UnionType) typ()     {}
func (*FunctionType) typ()  {}

// TypeParameter is a type parameter of a generic declaration.
type TypeParameter struct {
	At
	Name       string
	Constraint Type
}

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
