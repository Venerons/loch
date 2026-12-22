package types

import (
	"strings"

	"github.com/venerons/loch/internal/token"
)

// operators contains the metamethods used by the arithmetic operators.
var operators = map[token.Kind]string{
	token.Plus: "__add", token.Minus: "__sub", token.Star: "__mul", token.Slash: "__div", token.Percent: "__mod",
}

// OperatorMetamethod returns the name of the metamethod used by a binary
// arithmetic operator. It is empty if there is none.
func OperatorMetamethod(operator token.Kind) string { return operators[operator] }

// IsMetamethod reports whether the name of a method is reserved for metamethods.
func IsMetamethod(name string) bool { return strings.HasPrefix(name, "__") }

// Metamethod returns the type of a metamethod that the operations on the values
// of the type can use, or nil. The ones of embedded types are not considered.
func (t *Type) Metamethod(name string) *Type {
	if t.Kind == Parameter {
		if t.Constraint.Kind != Interface {
			return nil
		}
		t = t.Constraint
	}
	return t.method(name)
}

// EqualityMetamethod returns the name of the metamethod that compares two values
// of the type with ==. It is empty if there is none.
func (t *Type) EqualityMetamethod() string {
	for _, name := range []string{"__eq", "__compare"} {
		if t.Metamethod(name) != nil {
			return name
		}
	}
	return ""
}

// comparesItself reports whether a metamethod can compare two values of the type.
// This is always true for the type that declares it, but an interface can
// require a method that compares its values with those of another type.
func (t *Type) comparesItself(name string) bool {
	method := t.Metamethod(name)
	return method != nil && Assignable(t, method.Parameters[0])
}
