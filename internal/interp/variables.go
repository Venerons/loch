package interp

import (
	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/types"
)

// setter gives a value to a variable.
type setter func(f *frame, value Value)

// declaration returns a function that creates a variable with a value, which
// must already conform to its type. The location is nil for the blank
// identifier, which is ignored.
func declaration(location *ast.Location) setter {
	if location == nil {
		return func(*frame, Value) {}
	}
	index, static := location.Index, location.Static
	switch location.Kind {
	case ast.Local:
		return func(f *frame, value Value) { f.locals[index] = value }
	case ast.Cell:
		return func(f *frame, value Value) { f.cells[index] = &value }
	default: // the other kinds are not declared by the function
		return func(f *frame, value Value) {
			f.function.module.variables[index] = &variable{value: value, typ: static}
		}
	}
}

// translateTarget returns a function that assigns a value to a variable that
// already exists.
func (in *Interpreter) translateTarget(name *ast.Ident) setter {
	location := name.Location
	if name.Name == "_" {
		return declaration(nil)
	}
	index, static := location.Index, location.Static
	switch location.Kind {
	case ast.Local:
		return func(f *frame, value Value) { f.locals[index] = storeInVariable(name, value, f.actual(static)) }
	case ast.Cell:
		return func(f *frame, value Value) { *f.cells[index] = storeInVariable(name, value, f.actual(static)) }
	case ast.Captured:
		return func(f *frame, value Value) {
			*f.function.captured[index] = storeInVariable(name, value, f.actual(static))
		}
	}
	return func(f *frame, value Value) {
		v := f.function.module.variables[index]
		if v == nil {
			failUndeclared(name.Pos(), name.Name)
		}
		v.value = storeInVariable(name, value, v.typ)
	}
}

// storeInVariable is like store, for the variable with the given name.
func storeInVariable(name *ast.Ident, value Value, t *types.Type) Value {
	if value.typ == t { // the most common case
		return value
	}
	result, ok := conform(value, t)
	if !ok {
		throwNotStorable(name.Pos(), value, t, "the variable "+name.Name)
	}
	return result
}

func (in *Interpreter) translateVariables(n *ast.VarDecl) executor {
	setters := make([]setter, len(n.Names))
	for i, name := range n.Names {
		setters[i] = in.translateVariable(n, i, name)
	}
	switch {
	case n.Values == nil:
		return func(f *frame) outcome {
			for _, set := range setters {
				set(f, nilValue)
			}
			return outcome{}
		}
	case len(n.Names) == 1:
		set, value := setters[0], in.translateValue(n.Values[0], n.Pos())
		return func(f *frame) outcome { set(f, value(f)); return outcome{} }
	}
	values := in.translateExactly(len(n.Names), n.Pos(), n.Values)
	return func(f *frame) outcome {
		for i, value := range values(f) {
			setters[i](f, value)
		}
		return outcome{}
	}
}

// translateVariable returns a function that executes the declaration of one of
// the variables of a statement, given its initial value.
func (in *Interpreter) translateVariable(n *ast.VarDecl, i int, name *ast.Ident) setter {
	declare, static := declaration(name.Location), n.Static[i]
	if n.Values == nil {
		return declare
	}
	create := func(f *frame, value Value) { declare(f, storeInVariable(name, value, f.actual(static))) }
	if !n.Exists[i] {
		return create
	}
	// A short declaration may include variables that already exist, which are
	// simply assigned.
	assign := in.translateTarget(name)
	if name.Location.Kind != ast.Global {
		return assign
	}
	// This is an entry of the interactive session, where the declaration of the
	// variable may have failed, or the name may be a predeclared one.
	index := name.Location.Index
	return func(f *frame, value Value) {
		if v := f.function.module.variables[index]; v != nil && !v.predeclared {
			assign(f, value)
		} else {
			create(f, value)
		}
	}
}

func (in *Interpreter) declareFunction(n *ast.FunctionDecl, f *frame) {
	declare := declaration(n.Location)
	if n.Function.Body == nil {
		function := &Function{name: n.Name, typ: n.Function.Static, generic: n.Generic, native: in.libraryFunction(n.Pos(), n.Name, n.Function.Static)}
		declare(f, functionValue(function))
		return
	}
	// The variable must exist before the function, which captures it if it
	// calls itself.
	declare(f, nilValue)
	function := in.newFunction(n.Name, n.Function, f)
	function.generic = n.Generic
	function.declared = n.Location != nil && n.Location.Kind == ast.Global
	if v := in.variable(n.Location, f); v != nil { // nil for the blank identifier
		*v = functionValue(function)
	}
}

// place is something that can be assigned to: a variable, a field of a struct,
// an element of an array or an entry of a map.
//
// The expressions it is made of, such as a and i in a[i], must be evaluated only
// once, even if the place is both read and assigned. For this reason, operands
// evaluates them, and the other two functions receive their values. If they are
// less than two, the missing ones are nil.
type place struct {
	operands func(f *frame) (object, key Value)
	get      func(f *frame, object, key Value) Value
	set      func(f *frame, object, key, value Value)
}

func (in *Interpreter) translatePlace(target ast.Expr) place {
	pos := target.Pos()
	switch n := target.(type) {
	case *ast.Selector:
		object, name := in.translate(n.Object), n.Name
		if field := directField(n); field != nil {
			where := "field " + name
			return place{
				operands: func(f *frame) (Value, Value) { return object(f), nilValue },
				get:      func(_ *frame, object, _ Value) Value { value, _ := field(object); return *value },
				set: func(_ *frame, object, _, value Value) {
					old, t := field(object)
					*old = store(pos, value, t, where)
				},
			}
		}
		return place{
			operands: func(f *frame) (Value, Value) { return object(f), nilValue },
			get:      func(_ *frame, object, _ Value) Value { return in.member(pos, object, name) },
			set:      func(_ *frame, object, _, value Value) { in.setMember(pos, object, name, value) },
		}
	case *ast.Index:
		object, key := in.translate(n.Object), in.translate(n.Key)
		return place{
			operands: func(f *frame) (Value, Value) { x := object(f); return x, key(f) },
			get:      func(_ *frame, object, key Value) Value { return in.getIndex(pos, object, key) },
			set:      func(_ *frame, object, key, value Value) { in.setIndex(pos, object, key, value) },
		}
	default:
		name := target.(*ast.Ident) // the parser accepts nothing else
		get, set := in.translate(name), in.translateTarget(name)
		return place{
			operands: func(*frame) (Value, Value) { return nilValue, nilValue },
			get:      func(f *frame, _, _ Value) Value { return get(f) },
			set:      func(f *frame, _, _, value Value) { set(f, value) },
		}
	}
}

func (in *Interpreter) translateAssignment(n *ast.Assignment) executor {
	if len(n.Targets) == 1 {
		value := in.translateValue(n.Values[0], n.Pos())
		if name, ok := n.Targets[0].(*ast.Ident); ok {
			set := in.translateTarget(name)
			return func(f *frame) outcome { set(f, value(f)); return outcome{} }
		}
		if target, ok := n.Targets[0].(*ast.Index); ok {
			if index := in.directIndex(target); index != nil {
				return in.translateElementAssignment(target, index, value)
			}
		}
		target := in.translatePlace(n.Targets[0])
		return func(f *frame) outcome {
			object, key := target.operands(f)
			target.set(f, object, key, value(f))
			return outcome{}
		}
	}

	targets := make([]place, len(n.Targets))
	for i, target := range n.Targets {
		targets[i] = in.translatePlace(target)
	}
	values := in.translateExactly(len(targets), n.Pos(), n.Values)
	return func(f *frame) outcome {
		// All the values are evaluated before any assignment, so that
		// "a, b = b, a" exchanges the variables.
		operands := make([][2]Value, len(targets))
		for i := range targets {
			operands[i][0], operands[i][1] = targets[i].operands(f)
		}
		for i, value := range values(f) {
			targets[i].set(f, operands[i][0], operands[i][1], value)
		}
		return outcome{}
	}
}

// translateElementAssignment translates the assignment of a value to an element
// of an array, whose index is direct.
func (in *Interpreter) translateElementAssignment(target *ast.Index, index direct[int64], value evaluator) executor {
	pos, object := target.Pos(), in.translate(target.Object)
	return func(f *frame) outcome {
		x := object(f)
		i := index(f)
		v := value(f)
		// The length is read after the evaluation of the value, which may
		// change it.
		array := x.asArray()
		position := checkRange(pos, i, array.length())
		array.set(position, store(pos, v, x.typ.Element, "the array"))
		return outcome{}
	}
}

func (in *Interpreter) translateUpdate(n *ast.Update) executor {
	name, isName := n.Target.(*ast.Ident)
	if isName && n.Operands != nil {
		// This is the same as "name = name op value".
		operation := &ast.Binary{At: n.At, Operator: n.Operator, Left: name, Right: n.Value, Operands: n.Operands}
		if index, isLocal := localVariable(name); isLocal && n.Operands == types.IntType && name.Location.Static == types.IntType {
			// The most common case, as in i++: the result needs no conversion.
			value := in.directInteger(operation)
			return func(f *frame) outcome { f.locals[index] = intValue(value(f)); return outcome{} }
		}
		set, value := in.translateTarget(name), in.translateBinary(operation)
		return func(f *frame) outcome { set(f, value(f)); return outcome{} }
	}
	if update := in.directFieldUpdate(n); update != nil {
		return update
	}
	if update := in.directElementUpdate(n); update != nil {
		return update
	}
	pos, operator, isStep := n.Pos(), n.Operator, n.IsStep
	value := in.translate(n.Value)
	// update computes the new value of the target.
	update := func(f *frame, current Value) Value {
		v := value(f)
		if isStep && !current.isNumber() { // no metamethod can be used
			throwNotApplicable(pos, operator, current, v)
		}
		return in.binaryOperation(pos, operator, current, v)
	}
	if isName {
		get, set := in.translate(name), in.translateTarget(name)
		return func(f *frame) outcome { set(f, update(f, get(f))); return outcome{} }
	}
	target := in.translatePlace(n.Target)
	return func(f *frame) outcome {
		object, key := target.operands(f)
		target.set(f, object, key, update(f, target.get(f, object, key)))
		return outcome{}
	}
}
