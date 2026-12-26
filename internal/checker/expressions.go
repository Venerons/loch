package checker

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

// base returns T for the type ?T, and the other types as they are.
func base(t *types.Type) *types.Type {
	if t.Kind == types.Optional {
		return t.Element
	}
	return t
}

// expression returns the type of an expression that must have one value.
func (c *Checker) expression(expr ast.Expr, s *scope) *types.Type {
	return c.expressionFor(expr, nil, s)
}

// expect checks an expression used where a value of the given type is required,
// and returns its type.
func (c *Checker) expect(expr ast.Expr, wanted *types.Type, s *scope) *types.Type {
	if n, ok := expr.(*ast.IfExpr); ok {
		return c.ifExpression(n, wanted, c.expect, s) // the mistakes are in its branches
	}
	t := c.expressionFor(expr, wanted, s)
	if !types.Assignable(t, wanted) {
		c.mismatch(expr.Pos(), describe(expr, t), t, wanted)
	}
	return t
}

// mismatch reports that a value cannot be used where another type is required.
func (c *Checker) mismatch(pos token.Position, value string, t, wanted *types.Type) {
	if t.Kind == types.Optional && types.Assignable(t.Element, wanted) {
		c.fail(pos, "cannot use %s as %v: it may be nil", value, wanted)
		return
	}
	accepted := func(member *types.Type) bool { return types.Assignable(member, wanted) }
	if union := base(t); union.Kind == types.Union && slices.ContainsFunc(union.Members, accepted) {
		c.fail(pos, "cannot use %s as %v: it may be %v", value, wanted, union.Unassignable(wanted))
		return
	}
	if target := base(wanted); target.Kind == types.Interface && t.Kind != types.Nil {
		c.fail(pos, "cannot use %s as %v: %s", value, wanted, whyNotImplemented(base(t), target))
		return
	}
	c.fail(pos, "cannot use %s as %v", value, wanted)
}

// whyNotImplemented explains why a type does not implement an interface.
func whyNotImplemented(t, interfaceType *types.Type) string {
	if t.Kind == types.Union { // it is enough to consider one of its members
		t = t.Unassignable(interfaceType)
	}
	name := types.MissingMethod(t, interfaceType)
	required := interfaceType.Methods[name]
	if member := t.Member(name); member != nil && !member.IsField {
		if types.Identical(member.Type, required) {
			return fmt.Sprintf("its metamethod %s is the one of an embedded field, and is not used for %v", name, t)
		}
		return fmt.Sprintf("its method %s is %v, not %v", name, member.Type, required)
	}
	return fmt.Sprintf("%v has no method %s", t, name)
}

// expressionFor returns the type of an expression. If wanted is not nil it is
// the type required by the context: literals take it if they can, since the
// type of [1, 2] or fn (x) { ... } depends on where they are used. For the
// other expressions, and if the literal has mistakes, the result may be a
// different type.
func (c *Checker) expressionFor(expr ast.Expr, wanted *types.Type, s *scope) *types.Type {
	if n, ok := expr.(*ast.IfExpr); ok {
		return c.ifExpression(n, wanted, c.expressionFor, s)
	}
	if wanted != nil {
		wanted = base(wanted)
		if wanted.Kind == types.Union {
			member, ok := c.literalMember(expr, wanted, s)
			if !ok {
				return types.AnyType
			}
			wanted = member
		}
		if t := literalType(expr, wanted); t != nil {
			return t
		}
	}
	if isLogical(expr) {
		t, _, _ := c.branches(expr, s)
		return t
	}
	switch n := expr.(type) {
	case *ast.Ident:
		sym := c.find(n.Pos(), n.Name, s)
		if sym == nil {
			return types.AnyType
		}
		if sym.kind == variableSymbol {
			return c.useVariable(n.Pos(), sym, n.Name)
		}
		return c.value(n.Pos(), n.Name, sym)
	case *ast.IntLit:
		n.Static = types.IntType
		return n.Static
	case *ast.FloatLit:
		n.Static = types.FloatType
		return n.Static
	case *ast.StringLit:
		return types.StringType
	case *ast.Interpolation:
		for _, value := range n.Values {
			c.expression(value, s)
		}
		return types.StringType
	case *ast.ArrayLit:
		n.Static = c.arrayLiteral(n, wanted, s)
		return n.Static
	case *ast.MapLit:
		n.Static = c.mapLiteral(n, wanted, s)
		return n.Static
	case *ast.FunctionLit:
		if wanted != nil && wanted.Kind != types.Function {
			wanted = nil
		}
		t := c.functionType(n, wanted, s)
		c.checkBody(n, c.functionScope(n, t, s))
		if wanted != nil && types.SameStructure(t, wanted) {
			n.Static = wanted // which may be a declared type
		}
		return n.Static
	case *ast.StructLit:
		n.Static = c.structLiteral(n, s)
		return n.Static
	case *ast.TypeAssertion:
		return c.typeAssertion(n, s)
	case *ast.Unary:
		return c.unary(n, s)
	case *ast.Binary:
		return c.binary(n, s)
	case *ast.Selector:
		return c.selector(n, s)
	case *ast.OptionalChain:
		return c.optionalChain(n, wanted, s)
	case *ast.Present:
		return n.Static
	case *ast.Index:
		if t, isFunction := c.genericFunction(n, s); isFunction {
			return t
		}
		if t, isType := c.typeName(n, s); isType {
			c.fail(n.Pos(), "%v is a type, not a value", t)
			return types.AnyType
		}
		return c.index(n, s)
	case *ast.Slice:
		object := c.presentInChain(n.Object, c.expression(n.Object, s), s)
		for _, limit := range []ast.Expr{n.Low, n.High} {
			if limit != nil {
				c.integer(limit, "an index", s)
			}
		}
		switch object.Kind {
		case types.Any, types.Array, types.String:
			return object
		}
		c.fail(n.Pos(), "cannot slice %v", object)
		return types.AnyType
	case *ast.Spawn:
		return c.spawn(n, s)
	case *ast.TypeExpr:
		c.fail(n.Pos(), "%v is a type, not a value", c.resolve(n.Type, s))
		return types.AnyType
	default:
		return c.singleResult(expr.(*ast.Call), wanted, s) // the only kind left
	}
}

// value returns the type of the value of a symbol.
func (c *Checker) value(pos token.Position, name string, sym *symbol) *types.Type {
	switch sym.kind {
	case typeSymbol:
		c.fail(pos, "%s is a type, not a value", name)
		return types.AnyType
	case moduleSymbol:
		c.fail(pos, "%s is a module, not a value", name)
		return types.AnyType
	}
	if sym.builtin == "next" {
		c.fail(pos, "next cannot be used as a value, but only called: the number of its results depends on the iterator")
		return types.AnyType
	}
	if sym.generic != nil {
		c.fail(pos, "the type arguments of %s are missing: write them in brackets, as in %s[...]", name, name)
		return types.AnyType
	}
	return sym.typ
}

// literalType returns the type taken by a numeric literal where a value of the
// given type is required. It is nil if the expression is not a numeric literal,
// or if it cannot have that type; otherwise, the type is recorded in the tree.
func literalType(expr ast.Expr, wanted *types.Type) *types.Type {
	if variants := wanted.Variants(); variants != nil {
		// The literal must be valid for all the types that a type parameter can
		// stand for. In the end, the type parameter itself is recorded.
		for _, variant := range variants {
			if literalType(expr, variant) == nil {
				return nil
			}
		}
	}
	negative := false
	if n, ok := expr.(*ast.Unary); ok && n.Operator == token.Minus {
		negative = true
		expr = n.Operand
	}
	var fits bool
	var static **types.Type
	switch n := expr.(type) {
	case *ast.IntLit:
		static = &n.Static
		value := n.Value
		if negative {
			value = -value
		}
		fits = wanted.IsNumeric() && (wanted.Kind != types.Byte || 0 <= value && value <= 255)
	case *ast.FloatLit:
		static = &n.Static
		value := n.Value
		if negative {
			value = -value
		}
		switch wanted.Kind {
		case types.Float:
			fits = true
		case types.Int:
			fits = value == math.Trunc(value) && value >= -(1<<63) && value < 1<<63
		case types.Byte:
			fits = value == math.Trunc(value) && 0 <= value && value <= 255
		}
	}
	if !fits {
		return nil
	}
	*static = wanted
	return wanted
}

// numericLiteral is like literalType, but the required type can also be a union.
func (c *Checker) numericLiteral(expr ast.Expr, wanted *types.Type) *types.Type {
	if wanted.Kind == types.Union {
		number := expr
		if n, ok := expr.(*ast.Unary); ok {
			number = n.Operand
		}
		switch number.(type) {
		case *ast.IntLit, *ast.FloatLit:
		default:
			return nil
		}
		member, ok := c.literalMember(expr, wanted, nil)
		if !ok {
			return types.AnyType
		}
		wanted = member
	}
	return literalType(expr, wanted)
}

// describe returns the description of an expression for error messages: its
// text, if it is short, and its type.
func describe(expr ast.Expr, t *types.Type) string {
	text := source(expr)
	if text == "" || text == t.String() {
		return t.String()
	}
	return fmt.Sprintf("%s (%v)", text, t)
}

// source returns the text of simple expressions, and an empty string for the
// others.
func source(expr ast.Expr) string {
	switch n := expr.(type) {
	case *ast.Ident:
		return n.Name
	case *ast.IntLit:
		return strconv.FormatInt(n.Value, 10)
	case *ast.FloatLit:
		return types.FormatFloat(n.Value)
	case *ast.StringLit:
		if len(n.Value) <= 20 {
			return strconv.Quote(n.Value)
		}
	case *ast.Unary:
		if operand := source(n.Operand); operand != "" {
			return n.Operator.String() + operand
		}
	case *ast.Selector:
		if object := source(n.Object); object != "" {
			return strings.TrimSuffix(object, ".") + "." + n.Name
		}
	case *ast.OptionalChain:
		return source(n.Rest)
	case *ast.Present:
		if object := source(n.Object); object != "" {
			return object + "?."
		}
	case *ast.Index:
		object, key := source(n.Object), source(n.Key)
		if object != "" && key != "" {
			return object + "[" + key + "]"
		}
	}
	return ""
}

func (c *Checker) arrayLiteral(n *ast.ArrayLit, wanted *types.Type, s *scope) *types.Type {
	if wanted != nil && wanted.Kind == types.Array {
		for _, element := range n.Elements {
			c.expect(element, wanted.Element, s)
		}
		return wanted
	}
	// Without a type required by the context, it depends on the elements.
	var common *types.Type
	for i, element := range n.Elements {
		t := c.expression(element, s)
		switch {
		case i == 0:
			common = t
		case !types.Identical(t, common):
			common = types.AnyType
		}
	}
	if common == nil || common.Kind == types.Nil {
		common = types.AnyType
	}
	return types.ArrayOf(common)
}

func (c *Checker) mapLiteral(n *ast.MapLit, wanted *types.Type, s *scope) *types.Type {
	if wanted != nil && wanted.Kind == types.Map {
		for _, entry := range n.Entries {
			c.expect(entry.Key, wanted.Key, s)
			c.expect(entry.Value, wanted.Element, s)
		}
		return wanted
	}
	for _, entry := range n.Entries {
		if key := c.expression(entry.Key, s); !types.Assignable(key, types.StringType) {
			c.fail(entry.Key.Pos(), "the keys of an object must be strings, not %v: for other keys, "+
				"the literal must be used where a map type is required", key)
		}
		c.expression(entry.Value, s)
	}
	return types.ObjectType
}

func (c *Checker) structLiteral(n *ast.StructLit, s *scope) *types.Type {
	t, isType := c.typeName(n.Type, s)
	if !isType || t.Kind != types.Struct {
		errors := len(c.errors)
		if !isType {
			c.expression(n.Type, s) // to report undefined names
		}
		isMistake := isType && t.Kind == types.Any && source(n.Type) != "any"
		if len(c.errors) == errors && !isMistake {
			c.fail(n.Pos(), "a struct literal must begin with the name of a struct type")
		}
		for _, field := range n.Fields {
			c.expression(field.Value, s)
		}
		return types.AnyType
	}

	given := make(map[string]bool)
	for _, f := range n.Fields {
		if given[f.Name] {
			c.fail(f.Pos(), "the field %s is given twice", f.Name)
		}
		given[f.Name] = true
		if field := t.Field(f.Name); field != nil {
			c.expect(f.Value, field.Type, s)
		} else {
			c.fail(f.Pos(), "%v has no field %s", t, f.Name)
			c.expression(f.Value, s)
		}
	}
	for _, field := range t.Fields {
		if !given[field.Name] && !types.Assignable(types.NilType, field.Type) {
			c.fail(n.Pos(), "the field %s of %v has no value", field.Name, t)
		}
	}
	return t
}

// functionScope returns the scope for the body of a function of type t, with
// its parameters.
func (c *Checker) functionScope(n *ast.FunctionLit, t *types.Type, s *scope) *scope {
	body := newScope(s)
	body.function = &function{
		results: t.Results,
		untyped: n.Signature.Results == nil && len(t.Results) == 1 && t.Results[0] == types.AnyType,
		order:   c.order,
	}
	if n.Yields > 0 {
		body.function.results, body.function.untyped = nil, false
		body.function.yields = n.Iterator.Results
	}
	for i, parameter := range n.Signature.Parameters {
		typ := t.Parameters[i]
		if parameter.Variadic {
			typ = types.ArrayOf(typ)
		}
		c.declareVariable(&ast.Ident{At: parameter.At, Name: parameter.Name}, typ, body)
	}
	return body
}

// checkBody checks the body of a function, in the given scope. It does so later,
// because a function can use the module variables declared after it.
func (c *Checker) checkBody(n *ast.FunctionLit, body *scope) {
	if n.Body == nil { // it is implemented in Go
		return
	}
	// The variables without a value when the function is created could still be
	// without a value when it is called.
	unassigned := c.flow.unassigned
	c.later(func() {
		c.flow = flow{unassigned: unassigned}
		c.targets = nil
		c.statements(n.Body.Statements, body)

		// An untyped function that returns a value somewhere returns nil if it
		// reaches the end.
		mustReturn := len(body.function.results) > 0 && !(body.function.untyped && n.ReturnsValue)
		if mustReturn && !c.flow.unreachable {
			c.fail(n.Body.End, "missing return: the function can end without returning a value")
		}
	})
}

// hasDynamicType reports whether the values of a type can have different types
// at run time, so that it makes sense to ask which one it is.
func hasDynamicType(t *types.Type) bool {
	t = base(t)
	switch t.Kind {
	case types.Any, types.Interface, types.Union, types.Parameter:
		return true
	}
	return false
}

// possibleType verifies that a value whose static type is the first one can
// actually be of type t.
func (c *Checker) possibleType(pos token.Position, value, t *types.Type) {
	value, t = base(value), base(t)
	switch {
	case canBe(value, t):
	case value.Kind == types.Interface && t.Kind != types.Union:
		c.fail(pos, "a value of type %v cannot be %v: %s", value, t, whyNotImplemented(t, value))
	default:
		c.fail(pos, "a value of type %v cannot be %v", value, t)
	}
}

// canBe reports whether a value whose static type is the first one can actually
// be of type t. Neither type is optional.
func canBe(value, t *types.Type) bool {
	value, t = bound(value), bound(t)
	switch {
	case value.Kind == types.Any || t.Kind == types.Any:
		return true
	case value.Kind == types.Union:
		return slices.ContainsFunc(value.Members, func(member *types.Type) bool { return canBe(member, t) })
	case t.Kind == types.Union:
		return slices.ContainsFunc(t.Members, func(member *types.Type) bool { return canBe(value, member) })
	case value.Kind == types.Interface && t.Kind == types.Interface:
		return true // the same value can implement both
	case value.Kind == types.Interface:
		return types.MissingMethod(t, value) == ""
	case t.Kind == types.Interface:
		return types.MissingMethod(value, t) == ""
	}
	return types.Identical(value, t)
}

// bound returns what is known about the values of a type parameter, in the form
// of another type: its constraint, or any. It returns the other types as they
// are.
func bound(t *types.Type) *types.Type {
	switch {
	case t.Kind != types.Parameter:
		return t
	case t.Constraint.Kind == types.Union || t.Constraint.Kind == types.Interface:
		return t.Constraint
	}
	return types.AnyType
}

// optionalChain returns the type of object?.rest.
func (c *Checker) optionalChain(n *ast.OptionalChain, wanted *types.Type, s *scope) *types.Type {
	if t := c.presentObject(n, s); !canBeNil(t) {
		return c.expressionFor(n.Rest, wanted, s)
	}
	return types.OptionalOf(c.expressionFor(n.Rest, wanted, s))
}

// presentObject returns the type of the object of a chain, and records the one that
// it has in the rest, where it cannot be nil.
func (c *Checker) presentObject(n *ast.OptionalChain, s *scope) *types.Type {
	t := c.expression(n.Object, s)
	n.Present.Static = t
	switch t.Kind {
	case types.Optional:
		n.Present.Static = t.Element
	case types.Nil:
		n.Present.Static = types.AnyType // the rest is never evaluated
	}
	return t
}

// chainStatement checks an expression that contains "?." and is used as a
// statement: if it ends with a call, the function can return any number of values.
func (c *Checker) chainStatement(n *ast.OptionalChain, s *scope) {
	c.presentObject(n, s)
	switch rest := n.Rest.(type) {
	case *ast.OptionalChain:
		c.chainStatement(rest, s)
	case *ast.Call:
		c.call(rest, s)
	default:
		c.expression(rest, s) // in the interactive session
	}
}

func canBeNil(t *types.Type) bool {
	return t.Kind == types.Optional || t.Kind == types.Any || t.Kind == types.Nil
}

func (c *Checker) typeAssertion(n *ast.TypeAssertion, s *scope) *types.Type {
	value, t := c.expression(n.Object, s), c.resolve(n.Type, s)
	n.Static = t
	if !hasDynamicType(value) {
		c.fail(n.Pos(), "a type assertion requires a value of type any, or of an interface or union type, not %v", value)
		return t
	}
	c.possibleType(n.Pos(), value, t)
	return t
}

func (c *Checker) index(n *ast.Index, s *scope) *types.Type {
	object := c.presentInChain(n.Object, c.expression(n.Object, s), s)
	n.ObjectType = c.certain(object)
	c.key(n, object, "__index", s)
	switch object.Kind {
	case types.String:
		return types.ByteType
	case types.Array:
		return object.Element
	case types.Map:
		return types.OptionalOf(object.Element)
	}
	if m := object.Metamethod("__index"); m != nil {
		return m.Results[0]
	}
	return types.AnyType
}

// key checks the key of x[key], given the type of x and the metamethod used if it
// is not one of the types that can always be indexed.
func (c *Checker) key(n *ast.Index, object *types.Type, metamethod string, s *scope) {
	if len(n.Others) > 0 {
		c.fail(n.Pos(), "only one value is expected between the brackets")
	}
	switch object.Kind {
	case types.String, types.Array:
		n.KeyType = c.certain(c.integer(n.Key, "an index", s))
	case types.Map:
		c.expect(n.Key, object.Key, s)
	default:
		if m := object.Metamethod(metamethod); m != nil {
			c.expect(n.Key, m.Parameters[0], s)
			return
		}
		switch {
		case object.Kind == types.Any:
		case metamethod == "__setindex" && object.Metamethod("__index") != nil:
			c.fail(n.Pos(), "cannot assign to an element of %v: it has no metamethod __setindex", object)
		default:
			c.fail(n.Pos(), "cannot index %v", object)
		}
		c.expression(n.Key, s)
	}
}

// integer checks an expression that must be an integer, and returns its type.
// What it is used for appears in the error message.
func (c *Checker) integer(expr ast.Expr, what string, s *scope) *types.Type {
	t := c.present(expr, c.expression(expr, s), s)
	if !t.IsInteger() && t.Kind != types.Any {
		c.fail(expr.Pos(), "%s must be an int, not %v", what, t)
	}
	return t
}
