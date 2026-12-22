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

func (p *parser) typ() ast.Type {
	at := p.here()
	switch t := p.current(); t.Kind {
	case token.Ident:
		return p.namedType()
	case token.LeftBracket:
		p.advance()
		p.expect(token.RightBracket)
		return &ast.ArrayType{At: at, Element: p.typ()}
	case token.Map:
		p.advance()
		p.expect(token.LeftBracket)
		key := p.typ()
		p.expect(token.RightBracket)
		return &ast.MapType{At: at, Key: key, Value: p.typ()}
	case token.Question:
		p.advance()
		return &ast.OptionalType{At: at, Base: p.typ()}
	case token.Fn:
		p.advance()
		return &ast.FunctionType{At: at, Signature: p.signature(false)}
	case token.LeftParen:
		p.advance()
		inner := p.typ()
		p.expect(token.RightParen)
		return inner
	case token.Struct, token.Interface, token.Enum:
		p.notSupported(t.Pos, t.Kind.String()+" types")
	default:
		p.fail(t.Pos, "expected a type, found %v", t)
	}
	return nil
}

func (p *parser) namedType() ast.Type {
	named := &ast.NamedType{At: p.here(), Name: p.expect(token.Ident).Text}
	if p.accept(token.Dot) {
		named.Module = named.Name
		named.Name = p.expect(token.Ident).Text
	}
	if p.accept(token.LeftBracket) {
		p.commaSeparated(token.RightBracket, func() {
			named.Arguments = append(named.Arguments, p.typ())
		})
	}
	return named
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
	case token.Comma, token.RightParen, token.Dot:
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
