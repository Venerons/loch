package parser

import (
	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/token"
)

// atType reports whether the current token can begin a type.
func (p *parser) atType() bool {
	switch p.current().Kind {
	case token.Ident, token.LeftBracket, token.Map, token.Fn, token.Question, token.LeftParen,
		token.Struct, token.Interface, token.Enum:
		return true
	}
	return false
}

// typ parses a type, which may be a union. Where only one of its members can
// appear, as after the brackets of an array type, use unionTerm.
func (p *parser) typ() ast.Type {
	at := p.here()
	first := p.unionTerm()
	if !p.at(token.Pipe) {
		return first
	}
	union := &ast.UnionType{At: at, Members: []ast.Type{first}}
	for p.accept(token.Pipe) {
		union.Members = append(union.Members, p.unionTerm())
	}
	return union
}

func (p *parser) unionTerm() ast.Type {
	at := p.here()
	switch t := p.current(); t.Kind {
	case token.Ident:
		return p.namedType()
	case token.LeftBracket:
		p.advance()
		p.expect(token.RightBracket)
		return &ast.ArrayType{At: at, Element: p.unionTerm()}
	case token.Map:
		p.advance()
		p.expect(token.LeftBracket)
		key := p.typ()
		p.expect(token.RightBracket)
		return &ast.MapType{At: at, Key: key, Value: p.unionTerm()}
	case token.Question:
		p.advance()
		return &ast.OptionalType{At: at, Base: p.unionTerm()}
	case token.Fn:
		p.advance()
		return &ast.FunctionType{At: at, Signature: p.signature(false)}
	case token.LeftParen:
		p.advance()
		inner := p.typ()
		p.expect(token.RightParen)
		return inner
	case token.Struct:
		return p.structType()
	case token.Interface:
		return p.interfaceType()
	case token.Enum:
		return p.enumType()
	default:
		p.fail(t.Pos, "expected a type, found %v", t)
	}
	return nil
}

func (p *parser) namedType() *ast.NamedType {
	named := &ast.NamedType{At: p.here(), Name: p.expect(token.Ident).Text}
	if p.accept(token.Dot) {
		named.Module = named.Name
		named.Name = p.expect(token.Ident).Text
	}
	if p.accept(token.LeftBracket) {
		p.commaSeparated(token.RightBracket, func() {
			named.Arguments = append(named.Arguments, p.typ())
		})
		if named.Arguments == nil {
			p.fail(named.Pos(), "the type %s is followed by empty brackets: an array type is written []%s", named.Name, named.Name)
		}
	}
	return named
}

// typeParameters parses the type parameters of a generic declaration, as in
// [K hashable, V any]. In [T, U any], both have the same constraint.
func (p *parser) typeParameters() []ast.TypeParameter {
	start := p.expect(token.LeftBracket).Pos
	if p.blockDepth > 0 {
		p.fail(start, "generic types and functions can only be declared at the top level of a module")
	}
	var list []ast.TypeParameter
	p.commaSeparated(token.RightBracket, func() {
		parameter := ast.TypeParameter{At: p.here(), Name: p.expect(token.Ident).Text}
		for _, other := range list {
			if other.Name == parameter.Name {
				p.fail(parameter.Pos(), "there are two type parameters named %s", other.Name)
			}
		}
		if p.atType() {
			p.mark(Annotation)
			parameter.Constraint = p.typ()
		}
		list = append(list, parameter)
	})
	if len(list) == 0 {
		p.fail(start, "expected a type parameter between the brackets")
	}
	last := list[len(list)-1]
	if last.Constraint == nil {
		p.fail(last.Pos(), "the type parameter %s has no constraint: to accept all types, write %s any", last.Name, last.Name)
	}
	for i := len(list) - 2; i >= 0; i-- {
		if list[i].Constraint == nil {
			list[i].Constraint = list[i+1].Constraint
		}
	}
	return list
}

// signature parses parameters and results. In function declarations and
// literals parameters are named; in function types names may be omitted.
func (p *parser) signature(named bool) ast.Signature {
	var signature ast.Signature
	p.expect(token.LeftParen)
	p.commaSeparated(token.RightParen, func() {
		if signature.Variadic() {
			p.fail(p.current().Pos, "only the last parameter can be variadic")
		}
		parameter := p.parameter(named)
		for _, other := range signature.Parameters {
			if other.Name == parameter.Name && other.Name != "" && other.Name != "_" {
				p.fail(parameter.Pos(), "there are two parameters named %s", other.Name)
			}
		}
		signature.Parameters = append(signature.Parameters, parameter)
	})
	p.completeParameters(signature.Parameters, named)

	if p.atType() {
		p.mark(Annotation)
	}
	if p.at(token.LeftParen) {
		p.advance()
		p.commaSeparated(token.RightParen, func() {
			signature.Results = append(signature.Results, p.typ())
		})
	} else if p.atType() {
		signature.Results = []ast.Type{p.typ()}
	}
	return signature
}

// parameter parses "[ name ] [ ... ] [ type ]".
func (p *parser) parameter(named bool) ast.Parameter {
	parameter := ast.Parameter{At: p.here()}
	if named || p.atParameterName() {
		parameter.Name = p.expect(token.Ident).Text
	}
	parameter.Variadic = p.accept(token.Ellipsis)
	if p.atType() {
		if parameter.Name != "" && !parameter.Variadic {
			p.mark(Annotation)
		}
		parameter.Type = p.typ()
	}
	return parameter
}

// atParameterName reports whether the current token is the name of a parameter
// of a function type, and not the beginning of its type. It is a name if a
// type follows it. The one difficult case is a bracket: "a []int" is a name
// and a type, while "iter[int]" is a type.
func (p *parser) atParameterName() bool {
	if !p.at(token.Ident) {
		return false
	}
	switch p.peek(1).Kind {
	case token.Comma, token.RightParen, token.Dot, token.Pipe:
		return false
	case token.LeftBracket:
		return p.peek(2).Kind == token.RightBracket
	}
	return true
}

// completeParameters gives a type to the parameters that share the one of a
// following parameter, as a does in "a, b int".
func (p *parser) completeParameters(parameters []ast.Parameter, named bool) {
	// In a function type, "fn(int, string)" has been read as two types. But if
	// some parameter has a name, all of them do: in "fn(a, b int)", a is a name.
	if !named {
		for _, parameter := range parameters {
			named = named || parameter.Name != ""
		}
		if !named {
			return
		}
		for i := range parameters {
			if parameters[i].Name != "" {
				continue
			}
			name, ok := parameters[i].Type.(*ast.NamedType)
			if !ok || name.Module != "" || len(name.Arguments) > 0 {
				p.fail(parameters[i].Pos(), "either all the parameters have a name, or none")
			}
			parameters[i].Name, parameters[i].Type = name.Name, nil
		}
	}

	for i := len(parameters) - 2; i >= 0; i-- {
		if parameters[i].Type == nil && !parameters[i+1].Variadic {
			parameters[i].Type = parameters[i+1].Type
		}
	}
}

// declarations parses the content of a struct or interface type: elements
// within braces, each followed by a semicolon.
func (p *parser) declarations(element func()) {
	p.expect(token.LeftBrace)
	for !p.at(token.RightBrace) {
		element()
		if !p.at(token.RightBrace) {
			p.expect(token.Semicolon)
		}
	}
	p.expect(token.RightBrace)
}

func (p *parser) structType() ast.Type {
	structure := &ast.StructType{At: p.here()}
	add := func(field ast.Field) {
		for _, other := range structure.Fields {
			if other.Name == field.Name {
				p.fail(field.Pos(), "there are two fields named %s", field.Name)
			}
		}
		structure.Fields = append(structure.Fields, field)
	}
	p.expect(token.Struct)
	p.declarations(func() {
		if p.atEmbeddedField() {
			at := p.here()
			typ := p.namedType()
			add(ast.Field{At: at, Name: typ.Name, Type: typ, Embedded: true})
			return
		}
		names := []*ast.Ident{p.memberName()}
		for p.accept(token.Comma) {
			names = append(names, p.memberName())
		}
		p.mark(Annotation)
		typ := p.typ()
		for _, name := range names {
			add(ast.Field{At: name.At, Name: name.Name, Type: typ})
		}
	})
	return structure
}

// atEmbeddedField reports whether the current field consists of just a type,
// such as Animal, geometry.Point or Stack[int].
func (p *parser) atEmbeddedField() bool {
	switch p.peek(1).Kind {
	case token.Semicolon, token.RightBrace, token.Dot:
		return true
	case token.LeftBracket: // Stack[int], but not "items []int"
		return p.peek(2).Kind != token.RightBracket
	}
	return false
}

func (p *parser) interfaceType() ast.Type {
	typ := &ast.InterfaceType{At: p.here()}
	p.expect(token.Interface)
	p.declarations(func() {
		if p.peek(1).Kind != token.LeftParen {
			typ.Embedded = append(typ.Embedded, p.namedType())
			return
		}
		method := ast.InterfaceMethod{At: p.here(), Name: p.expect(token.Ident).Text}
		for _, other := range typ.Methods {
			if other.Name == method.Name {
				p.fail(method.Pos(), "there are two methods named %s", method.Name)
			}
		}
		method.Signature = p.signature(false)
		typ.Methods = append(typ.Methods, method)
	})
	return typ
}

func (p *parser) enumType() ast.Type {
	enum := &ast.EnumType{At: p.here()}
	p.expect(token.Enum)
	p.expect(token.LeftBrace)
	next := int64(0) // the value of an enumerator that does not specify it
	p.commaSeparated(token.RightBrace, func() {
		member := ast.EnumMember{At: p.here(), Name: p.expect(token.Ident).Text, Value: next}
		if p.accept(token.Assign) {
			member.Value = p.enumValue()
		}
		for _, other := range enum.Members {
			if other.Name == member.Name {
				p.fail(member.Pos(), "there are two enumerators named %s", member.Name)
			}
			if other.Value >= member.Value {
				p.fail(member.Pos(), "the values of an enum must be increasing")
			}
		}
		enum.Members = append(enum.Members, member)
		next = member.Value + 1
	})
	if len(enum.Members) == 0 {
		p.fail(enum.Pos(), "an enum must have at least one enumerator")
	}
	return enum
}

// enumValue parses the value of an enumerator, an integer literal with an
// optional minus sign.
func (p *parser) enumValue() int64 {
	at := p.here()
	expr := p.unary()
	if minus, ok := expr.(*ast.Unary); ok && minus.Operator == token.Minus {
		if literal, ok := minus.Operand.(*ast.IntLit); ok {
			return -literal.Value
		}
	}
	literal, ok := expr.(*ast.IntLit)
	if !ok {
		p.fail(at.Position, "the value of an enumerator must be an integer literal")
	}
	return literal.Value
}
