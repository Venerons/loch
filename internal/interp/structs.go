package interp

import (
	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/token"
)

// Struct is the object that struct values refer to. The fields are in the order
// in which the type declares them.
type Struct struct {
	fields    []Value
	exception *Exception // if it has been thrown: see throwValue
}

func (t *Type) fieldIndex(name string) int {
	for i, f := range t.fields {
		if f.name == name {
			return i
		}
	}
	return -1
}

// has reports whether the type itself has a field or method, not considering
// embedded fields.
func (t *Type) has(name string) bool {
	if _, ok := t.methods[name]; ok {
		return true
	}
	if _, ok := t.required[name]; ok {
		return true
	}
	return t.fieldIndex(name) >= 0 || t.kind == KindError && name == "message"
}

// promoted looks for a member in the embedded fields of a struct type, and
// returns the indexes of the fields to go through in order to reach it. The
// path is nil if there is no such member.
//
// The search proceeds by levels: first the types embedded in this one, then
// those embedded in them, and so on, so that the nearest member is found first.
func (t *Type) promoted(name string) (path []int) {
	type candidate struct {
		typ  *Type
		path []int
	}
	level := []candidate{{typ: t}}
	visited := map[*Type]bool{t: true}
	for len(level) > 0 {
		var next []candidate
		for _, c := range level {
			for i, f := range c.typ.fields {
				if !f.embedded || visited[f.typ] {
					continue
				}
				visited[f.typ] = true
				// The path is copied, because several candidates extend it.
				next = append(next, candidate{f.typ, append(append([]int(nil), c.path...), i)})
			}
		}
		for _, c := range next {
			if c.typ.has(name) {
				return c.path
			}
		}
		level = next
	}
	return nil
}

// owner returns the struct embedded in x that a promoted member belongs to.
func owner(x Value, path []int) Value {
	for _, index := range path {
		x = x.asStruct().fields[index]
	}
	return x
}

func (in *Interpreter) evaluateStruct(n *ast.StructLit, s *scope) Value {
	value := in.evaluate(n.Type, s)
	if value.kind() != KindType || value.asType().kind != KindStruct {
		fail(n.Pos(), "a struct literal must begin with the name of a struct type")
	}
	t := value.asType()

	fields := make([]Value, len(t.fields))
	given := make([]bool, len(t.fields))
	for _, f := range n.Fields {
		index := t.fieldIndex(f.Name)
		if index < 0 {
			fail(f.Pos(), "%v has no field %s", t, f.Name)
		}
		if given[index] {
			fail(f.Pos(), "the field %s is given twice", f.Name)
		}
		given[index] = true
		fields[index] = store(f.Pos(), in.evaluate(f.Value, s), t.fields[index].typ, "field "+f.Name)
	}
	for i, f := range t.fields {
		if !given[i] && f.typ.kind != KindAny {
			fail(n.Pos(), "the field %s of %v has no value", f.name, t)
		}
	}
	return structValue(t, fields)
}

// structMember returns a field or method of a struct.
func structMember(pos token.Position, x Value, name string) (value Value, found bool) {
	if index := x.typ.fieldIndex(name); index >= 0 {
		return x.asStruct().fields[index], true
	}
	if path := x.typ.promoted(name); path != nil {
		return findMember(pos, owner(x, path), name)
	}
	return nilValue, false
}

// setField executes x.name = value, where x is a struct.
func setField(pos token.Position, x Value, name string, value Value) {
	if index := x.typ.fieldIndex(name); index >= 0 {
		x.asStruct().fields[index] = store(pos, value, x.typ.fields[index].typ, "field "+name)
		return
	}
	if _, isMethod := x.typ.methods[name]; !isMethod {
		if path := x.typ.promoted(name); path != nil {
			setMember(pos, owner(x, path), name, value)
			return
		}
	}
	throw(pos, typeError, "%v has no field %s", x.typ, name)
}

// bind returns a method as a function that remembers its receiver.
func bind(method *Function, receiver Value) Value {
	bound := *method
	bound.receiver = receiver
	return functionValue(&bound)
}
