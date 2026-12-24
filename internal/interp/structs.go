package interp

import (
	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

// Struct is the object that struct values refer to. The fields are in the order
// in which the type declares them.
type Struct struct {
	fields    []Value
	exception *Exception // if it has been thrown: see throwValue
}

func fieldIndex(t *types.Type, name string) int {
	for i := range t.Fields {
		if t.Fields[i].Name == name {
			return i
		}
	}
	return -1
}

// owner returns the struct embedded in x that a promoted member belongs to.
func owner(x Value, member *types.Member) Value {
	for _, index := range member.Path {
		x = x.asStruct().fields[index]
	}
	return x
}

func (in *Interpreter) evaluateStruct(n *ast.StructLit, f *frame) Value {
	t := in.actual(n.Static)
	fields := make([]Value, len(t.Fields)) // the fields that are not given are nil
	for _, field := range n.Fields {
		index := fieldIndex(t, field.Name)
		fields[index] = store(field.Pos(), in.evaluate(field.Value, f), t.Fields[index].Type, "field %s", field.Name)
	}
	return structValue(t, fields)
}

// setField executes x.name = value, where x is a struct.
func setField(pos token.Position, x Value, name string, value Value) {
	member := x.typ.Member(name)
	if member == nil || !member.IsField {
		throw(pos, types.TypeError, "%v has no field %s", x.typ, name)
	}
	x = owner(x, member)
	index := fieldIndex(x.typ, name)
	x.asStruct().fields[index] = store(pos, value, member.Type, "field %s", name)
}

// bind returns a method as a function that remembers its receiver.
func bind(method *Function, receiver Value) Value {
	bound := *method
	bound.receiver = receiver
	if instance := receiver.typ.Instance; instance != nil {
		bound.typ, bound.instance = instance.Actual(method.typ), instance
	}
	return functionValue(&bound)
}
