package checker

import (
	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

func (c *Checker) statements(list []ast.Stmt, s *scope) {
	for _, statement := range list {
		c.statement(statement, s)
	}
}

func (c *Checker) statement(statement ast.Stmt, s *scope) {
	switch n := statement.(type) {
	case *ast.VarDecl:
		c.declareVariables(n, s)
	case *ast.VarGroup:
		for _, declaration := range n.Decls {
			c.declareVariables(declaration, s)
		}
	case *ast.FunctionDecl:
		// Those at the top level have already been declared by declareAll.
		if !s.isModule {
			c.declareFunction(n, s)
		}
	case *ast.TypeDecl:
		if !s.isModule {
			c.declareTypes([]*ast.TypeDecl{n}, s)
		}
	case *ast.ExprStmt:
		if call, isCall := n.Expr.(*ast.Call); isCall {
			c.call(call, s)
		} else {
			c.expression(n.Expr, s) // in the interactive session
		}
	case *ast.Assignment:
		var targets []*types.Type
		for _, target := range n.Targets {
			targets = append(targets, c.target(target, s))
		}
		c.assign(n.Pos(), targets, n.Values, s)
	case *ast.Update:
		c.update(n, s)
	case *ast.Block:
		c.statements(n.Statements, newScope(s))
	case *ast.If:
		s = newScope(s) // for the variables declared by Init
		if n.Init != nil {
			c.statement(n.Init, s)
		}
		c.condition(n.Condition, s)
		c.statement(n.Then, s)
		if n.Else != nil {
			c.statement(n.Else, s)
		}
	case *ast.Switch:
		c.switchStatement(n, s)
	case *ast.TypeSwitch:
		c.typeSwitch(n, s)
	case *ast.For:
		s = newScope(s)
		if n.Init != nil {
			c.statement(n.Init, s)
		}
		if n.Condition != nil {
			c.condition(n.Condition, s)
		}
		if n.Post != nil {
			c.statement(n.Post, s)
		}
		c.statement(n.Body, s)
	case *ast.ForIn:
		c.forIn(n, s)
	case *ast.Return:
		c.returnStatement(n, s)
	case *ast.Throw:
		t := c.expression(n.Value, s)
		if !assignable(t, types.ErrorType) {
			c.fail(n.Pos(), "cannot throw %s: it is not an error (%s)",
				describe(n.Value, t), whyNotImplemented(loosen(t), types.ErrorType))
		}
	case *ast.Try:
		c.try(n, s)
	case *ast.Defer:
		c.call(n.Call, s)
	}
}

func (c *Checker) declareVariables(n *ast.VarDecl, s *scope) {
	// The types that the values must have; nil means any type.
	wanted := make([]*types.Type, len(n.Names))
	// A short declaration may include variables that already exist, if at least
	// one is new: those are simply assigned.
	exists := make([]bool, len(n.Names))
	anyNew := false
	for i, name := range n.Names {
		if n.Short && s.symbols[name.Name] != nil {
			exists[i] = true
			wanted[i] = c.target(name, s)
			continue
		}
		anyNew = anyNew || name.Name != "_"
	}
	if n.Short && !anyNew {
		c.fail(n.Pos(), "no new variables on the left of :=")
	}
	if n.Type != nil {
		t := c.resolve(n.Type, s)
		for i := range wanted {
			wanted[i] = t
		}
	}

	var values []*types.Type
	if n.Values != nil {
		values = c.assign(n.Pos(), wanted, n.Values, s)
	}
	// The variables are declared at the end: in "var x = x", the second x is a
	// different variable.
	for i, name := range n.Names {
		t := wanted[i]
		if t == nil {
			t = types.AnyType // also if the initial value is nil
			if values != nil && values[i] != types.NilType {
				t = values[i]
			}
		}
		if !exists[i] {
			c.declareVariable(name, t, s)
		}
	}
}

// assign checks a list of values given to variables, or to something similar,
// of the given types. If one of these is nil, any value is accepted. It returns
// the types of the values.
func (c *Checker) assign(pos token.Position, wanted []*types.Type, values []ast.Expr, s *scope) []*types.Type {
	if len(values) == len(wanted) {
		result := make([]*types.Type, len(values))
		for i, value := range values {
			if wanted[i] == nil {
				result[i] = c.expression(value, s)
			} else {
				result[i] = c.expect(value, wanted[i], s)
			}
		}
		return result
	}

	// The parser has already counted the values, so there is only one: either a
	// call that returns several results, or a type assertion.
	result := make([]*types.Type, len(wanted))
	for i := range result {
		result[i] = types.AnyType
	}
	switch n := values[0].(type) {
	case *ast.TypeAssertion:
		result = []*types.Type{types.OptionalOf(c.typeAssertion(n, s)), types.BoolType}
	case *ast.Call:
		returned := c.call(n, s)
		switch {
		case returned.unknown:
			// The interpreter will count them.
		case len(returned.types) == 0:
			c.fail(n.Pos(), "the function does not return a value")
		case len(returned.types) != len(wanted):
			c.fail(pos, "the function returns %d values, but %d expected", len(returned.types), len(wanted))
		default:
			result = returned.types
		}
	}
	for i, t := range result {
		if wanted[i] != nil && !assignable(t, wanted[i]) {
			c.mismatch(values[0].Pos(), t.String(), t, wanted[i])
		}
	}
	return result
}

// target returns the type of the values that can be assigned to an expression,
// or nil if any value can.
func (c *Checker) target(expr ast.Expr, s *scope) *types.Type {
	switch n := expr.(type) {
	case *ast.Selector:
		return c.memberTarget(n, s)
	case *ast.Index:
		object := loosen(c.expression(n.Object, s))
		c.key(n, object, s)
		switch object.Kind {
		case types.Array, types.Map:
			return object.Element
		case types.String:
			c.fail(n.Pos(), "strings cannot be modified")
		}
		return types.AnyType
	default:
		name := expr.(*ast.Ident) // the parser accepts nothing else
		if name.Name == "_" {
			return nil
		}
		sym := c.find(name.Pos(), name.Name, s)
		switch {
		case sym == nil:
			return types.AnyType
		case sym.imported:
			c.fail(name.Pos(), "cannot assign to %s: it belongs to another module", name.Name)
		case sym.kind != variableSymbol:
			c.fail(name.Pos(), "cannot assign to %s: it is not a variable", name.Name)
		default:
			return sym.typ
		}
		return types.AnyType
	}
}

// memberTarget is target for x.name.
func (c *Checker) memberTarget(n *ast.Selector, s *scope) *types.Type {
	if sym := c.moduleMember(n, s); sym != nil {
		c.fail(n.Pos(), "cannot assign to %s: it belongs to another module", n.Name)
		return types.AnyType
	}
	object := loosen(c.expression(n.Object, s))
	member := object.Member(n.Name)
	switch {
	case object.Kind == types.Any:
	case member != nil && member.IsField:
		return member.Type
	case object.Kind == types.Nil:
		c.fail(n.Pos(), "cannot assign to %s: the value is nil", n.Name)
	case member != nil:
		c.fail(n.Pos(), "cannot assign to %s: it is a method of %v", n.Name, object)
	case object.BuiltinMember(n.Name) != nil && object.IsObject():
		c.fail(n.Pos(), "cannot assign to the built-in member %s: use [%q] for the entry", n.Name, n.Name)
	case object.BuiltinMember(n.Name) != nil:
		c.fail(n.Pos(), "cannot assign to the built-in member %s", n.Name)
	case object.IsObject():
	case object.Kind == types.Struct:
		c.fail(n.Pos(), "%v has no field %s", object, n.Name)
	default:
		c.noMember(n, object)
	}
	return types.AnyType
}

// update checks "target op= value".
func (c *Checker) update(n *ast.Update, s *scope) {
	target := c.target(n.Target, s)
	if target == nil {
		c.fail(n.Target.Pos(), "_ cannot be used as a value")
		c.expression(n.Value, s)
		return
	}
	// A numeric literal takes the type of the target if it can: otherwise, b++
	// would not be possible if b is a byte, since byte + int is an int.
	value := types.AnyType
	if literal := literalType(n.Value, loosen(target)); literal != nil {
		value = literal
	} else {
		value = c.expression(n.Value, s)
	}
	result := c.operation(n.Pos(), n.Operator, target, value)
	if !assignable(result, target) {
		c.fail(n.Pos(), "cannot use %v as %v", result, target)
	}
}

// condition checks an expression that must be a bool.
func (c *Checker) condition(expr ast.Expr, s *scope) {
	if t := loosen(c.expression(expr, s)); t.Kind != types.Bool && t.Kind != types.Any {
		c.fail(expr.Pos(), "a condition must be a bool, not %v", t)
	}
}

func (c *Checker) switchStatement(n *ast.Switch, s *scope) {
	s = newScope(s)
	if n.Init != nil {
		c.statement(n.Init, s)
	}
	var value *types.Type
	if n.Value != nil {
		value = c.expression(n.Value, s)
	}
	for _, clause := range n.Cases {
		for _, item := range clause.Items {
			r, isRange := item.(*ast.Range)
			switch {
			case isRange:
				c.rangeExpression(r, s)
				if value == nil {
					c.fail(r.Pos(), "a condition must be a bool, not a range")
				} else if t := loosen(value); !t.IsNumeric() && t.Kind != types.Any {
					c.fail(r.Pos(), "a range contains integers, and cannot match %v", value)
				}
			case value == nil:
				c.condition(item, s)
			default:
				c.comparison(item.Pos(), token.Equal, value, c.expression(item, s))
			}
		}
		c.statement(clause.Body, s)
	}
}

func (c *Checker) typeSwitch(n *ast.TypeSwitch, s *scope) {
	s = newScope(s)
	if n.Init != nil {
		c.statement(n.Init, s)
	}
	value := c.expression(n.Value, s)
	if !hasDynamicType(value) {
		c.fail(n.Value.Pos(), "a type switch requires a value of type any or of an interface type, not %v", value)
		value = types.AnyType
	}
	for _, clause := range n.Cases {
		variable := value
		for _, typ := range clause.Types {
			t := types.NilType
			if named, ok := typ.(*ast.NamedType); !ok || named.Module != "" || named.Name != "nil" {
				t = c.resolve(typ, s)
				c.possibleType(typ.Pos(), value, t)
			}
			if len(clause.Types) == 1 && t != types.NilType {
				variable = t
			}
		}
		body := newScope(s)
		if n.Name != "" {
			c.declareVariable(&ast.Ident{At: n.At, Name: n.Name}, variable, body)
		}
		c.statement(clause.Body, body)
	}
}

// rangeExpression checks the limits of a range.
func (c *Checker) rangeExpression(n *ast.Range, s *scope) {
	c.integer(n.Low, "the start of a range", s)
	c.integer(n.High, "the end of a range", s)
}

func (c *Checker) forIn(n *ast.ForIn, s *scope) {
	// A loop with one variable takes the value called single, one with two
	// variables takes the pair.
	single, first, second := types.AnyType, types.AnyType, types.AnyType
	if r, isRange := n.Value.(*ast.Range); isRange {
		c.rangeExpression(r, s)
		single = types.IntType
	} else {
		switch t := loosen(c.expression(n.Value, s)); t.Kind {
		case types.Any:
		case types.Array:
			single, first, second = t.Element, types.IntType, t.Element
		case types.String:
			single, first, second = types.StringType, types.IntType, types.StringType
		case types.Map:
			single, first, second = t.Key, t.Key, t.Element
		default:
			c.fail(n.Value.Pos(), "cannot iterate over %v", t)
		}
	}

	s = newScope(s)
	if len(n.Names) == 1 {
		c.declareVariable(n.Names[0], single, s)
	} else {
		c.declareVariable(n.Names[0], first, s)
		c.declareVariable(n.Names[1], second, s)
	}
	c.statement(n.Body, s)
}

func (c *Checker) returnStatement(n *ast.Return, s *scope) {
	function := s.currentFunction()
	_, isCall := onlyCall(n.Values)
	switch {
	case len(n.Values) == 0 && (function.untyped || len(function.results) == 0):
		// An untyped function that also returns values returns nil here.
	case len(n.Values) == 0:
		c.fail(n.Pos(), "the function must return %d values", len(function.results))
	case function.untyped && len(n.Values) > 1:
		c.fail(n.Pos(), "a function that returns several values must declare their types")
	case !isCall && len(n.Values) != len(function.results):
		c.fail(n.Pos(), "the function returns %d values, but %d expected", len(n.Values), len(function.results))
	default:
		c.assign(n.Pos(), function.results, n.Values, s)
	}
}

func (c *Checker) try(n *ast.Try, s *scope) {
	c.statement(n.Body, s)
	for _, clause := range n.Catches {
		t := types.ErrorType
		if clause.Type != nil {
			t = c.resolve(clause.Type, s)
			if t.Kind != types.Interface && !types.Assignable(t, types.ErrorType) {
				c.fail(clause.Type.Pos(), "%v is not a type of error", t)
				t = types.AnyType
			}
		}
		body := newScope(s)
		if clause.Name != "" {
			c.declareVariable(&ast.Ident{At: clause.At, Name: clause.Name}, t, body)
		}
		c.statement(clause.Body, body)
	}
}
