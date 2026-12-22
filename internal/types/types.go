// Package types represents the types of Loch and the relations between them,
// such as when a value of a type can be used where another one is expected.
package types

import (
	"slices"
	"strings"
)

// Kind is a class of types.
type Kind int

const (
	Incomplete Kind = iota // a declared type whose definition is being read

	Any
	Nil // the type of the value nil, before it is given a more precise one
	Bool
	Int
	Float
	Byte
	String
	Array
	Map
	Function
	Struct
	Enum
	Interface
	Optional
	Union
	Error // the types of the errors defined in std/errors
	Task
	Channel
	Mutex // the type defined in std/sync
)

// Type is a type. Depending on its kind, only some of the fields are used.
type Type struct {
	Kind Kind
	Name string // empty for type literals, such as []int

	Key     *Type // of maps
	Element *Type // of arrays, maps and channels; for ?T, it is T

	// Members contains the types that a union is made of, at least two. Unions
	// are always type literals: only an alias can give them a name.
	Members []*Type

	Fields      []Field
	Enumerators []Enumerator

	// Methods contains the types of the methods declared for this type or, for
	// interfaces, those of the methods that a type must have to implement it.
	Methods map[string]*Type

	// For functions. If Variadic is true, the last parameter accepts any number
	// of arguments of the given type.
	Parameters []*Type
	Variadic   bool

	// Results contains the types of the results of a function or, for a task, of
	// the function that it executes.
	Results []*Type

	// builtin contains the results of BuiltinMember, which is often called for
	// the same types.
	builtin map[string]*Type
}

// Field is a field of a struct.
type Field struct {
	Name     string
	Type     *Type
	Embedded bool
}

// Enumerator is one of the values of an enum.
type Enumerator struct {
	Name  string
	Value int64
}

// The predeclared types.
var (
	AnyType    = &Type{Kind: Any, Name: "any"}
	NilType    = &Type{Kind: Nil, Name: "nil"}
	BoolType   = &Type{Kind: Bool, Name: "bool"}
	IntType    = &Type{Kind: Int, Name: "int"}
	FloatType  = &Type{Kind: Float, Name: "float"}
	ByteType   = &Type{Kind: Byte, Name: "byte"}
	StringType = &Type{Kind: String, Name: "string"}
	ObjectType = MapOf(StringType, AnyType)
	ErrorType  = &Type{Kind: Interface, Name: "error", Methods: map[string]*Type{
		"message": FunctionOf(nil, StringType),
	}}
)

func ArrayOf(element *Type) *Type {
	return &Type{Kind: Array, Element: element}
}

func MapOf(key, element *Type) *Type {
	return &Type{Kind: Map, Key: key, Element: element}
}

// OptionalOf returns the type ?T. If T already includes nil, it is T itself.
func OptionalOf(t *Type) *Type {
	if t.Kind == Any || t.Kind == Nil || t.Kind == Optional {
		return t
	}
	return &Type{Kind: Optional, Element: t}
}

func FunctionOf(parameters []*Type, results ...*Type) *Type {
	return &Type{Kind: Function, Parameters: parameters, Results: results}
}

// VariadicOf is like FunctionOf, for a function whose last parameter is
// variadic.
func VariadicOf(parameters []*Type, results ...*Type) *Type {
	t := FunctionOf(parameters, results...)
	t.Variadic = true
	return t
}

// TaskOf returns the type of a task whose function has the given results.
func TaskOf(results ...*Type) *Type {
	return &Type{Kind: Task, Results: results}
}

func ChannelOf(element *Type) *Type {
	return &Type{Kind: Channel, Element: element}
}

// UnionOf returns the union of some types. The unions among them are replaced by
// their members, and the repeated types are removed: if only one is left, the
// result is that type.
func UnionOf(list ...*Type) *Type {
	var members []*Type
	for _, t := range list {
		added := []*Type{t}
		if t.Kind == Union {
			added = t.Members
		}
		for _, member := range added {
			if !contains(members, member) {
				members = append(members, member)
			}
		}
	}
	if len(members) == 1 {
		return members[0]
	}
	return &Type{Kind: Union, Members: members}
}

func contains(list []*Type, t *Type) bool {
	return slices.ContainsFunc(list, func(other *Type) bool { return Identical(t, other) })
}

// String returns the type in the syntax of Loch.
func (t *Type) String() string {
	if t.Name != "" {
		return t.Name
	}
	switch t.Kind {
	case Array:
		return "[]" + t.Element.operand()
	case Map:
		if t.IsObject() {
			return "object"
		}
		return "map[" + t.Key.String() + "]" + t.Element.operand()
	case Optional:
		return "?" + t.Element.operand()
	case Union:
		var members []string
		for _, member := range t.Members {
			text := member.String()
			if member.endsWithResult() {
				text = "(" + text + ")"
			}
			members = append(members, text)
		}
		return strings.Join(members, " | ")
	case Function:
		return "fn" + t.signature()
	case Struct:
		return "struct"
	case Enum:
		return "enum"
	case Task:
		if len(t.Results) == 0 {
			return "task"
		}
		return "task[" + join(t.Results) + "]"
	case Channel:
		return "channel[" + t.Element.String() + "]"
	default:
		return "interface"
	}
}

// operand returns the type as it is written after another one, as in []T: a union
// needs parentheses.
func (t *Type) operand() string {
	if t.Kind == Union {
		return "(" + t.String() + ")"
	}
	return t.String()
}

// endsWithResult reports whether the last thing written in a type is the result
// of a function, as in []fn() int. Without parentheses, a "|" that follows it
// would be part of the result.
func (t *Type) endsWithResult() bool {
	switch {
	case t.Name != "":
		return false
	case t.Kind == Function:
		return len(t.Results) == 1
	case t.Kind == Array || t.Kind == Map || t.Kind == Optional:
		return t.Element.endsWithResult()
	}
	return false
}

// signature returns the parameters and results of a function type.
func (t *Type) signature() string {
	var parameters []string
	for i, parameter := range t.Parameters {
		text := parameter.String()
		if t.Variadic && i == len(t.Parameters)-1 {
			text = "..." + text
		}
		parameters = append(parameters, text)
	}
	text := "(" + strings.Join(parameters, ", ") + ")"
	switch len(t.Results) {
	case 0:
		return text
	case 1:
		return text + " " + t.Results[0].String()
	}
	return text + " (" + join(t.Results) + ")"
}

func join(list []*Type) string {
	var names []string
	for _, t := range list {
		names = append(names, t.String())
	}
	return strings.Join(names, ", ")
}

// IsObject reports whether the type is object, that is, map[string]any, or a
// type defined from it.
func (t *Type) IsObject() bool {
	return t.Kind == Map && t.Key == StringType && t.Element == AnyType
}

// IsInteger reports whether the values of the type are integers.
func (t *Type) IsInteger() bool { return t.Kind == Int || t.Kind == Byte }

func (t *Type) IsNumeric() bool { return t.IsInteger() || t.Kind == Float }

// IsPredeclaredNumber reports whether the type is int, float or byte, and not a
// type defined from them.
func (t *Type) IsPredeclaredNumber() bool {
	return t == IntType || t == FloatType || t == ByteType
}

// IsComparable reports whether the values of the type can be compared with ==.
func (t *Type) IsComparable() bool {
	if t.Kind == Optional {
		return t.Element.IsComparable()
	}
	if t.Kind == Union {
		return !slices.ContainsFunc(t.Members, func(member *Type) bool { return !member.IsComparable() })
	}
	return t.Kind != Function
}

// CanBeKey reports whether the type can be the one of the keys of a map.
func (t *Type) CanBeKey() bool {
	switch t.Kind {
	case Any, Bool, Int, Float, Byte, String, Enum, Struct, Error:
		return true
	case Union:
		return !slices.ContainsFunc(t.Members, func(member *Type) bool { return !member.CanBeKey() })
	}
	return false
}

// Identical reports whether two types are the same type. Named types are the
// same only if they come from the same declaration, while type literals are
// compared by structure. The order of the members of a union is not important.
func Identical(a, b *Type) bool {
	if a == b {
		return true
	}
	if a.Name != "" || b.Name != "" || a.Kind != b.Kind {
		return false
	}
	switch a.Kind {
	case Array, Optional, Channel:
		return Identical(a.Element, b.Element)
	case Map:
		return Identical(a.Key, b.Key) && Identical(a.Element, b.Element)
	case Function:
		return a.Variadic == b.Variadic &&
			slices.EqualFunc(a.Parameters, b.Parameters, Identical) &&
			slices.EqualFunc(a.Results, b.Results, Identical)
	case Task:
		return slices.EqualFunc(a.Results, b.Results, Identical)
	case Struct:
		return slices.EqualFunc(a.Fields, b.Fields, func(x, y Field) bool {
			return x.Name == y.Name && x.Embedded == y.Embedded && Identical(x.Type, y.Type)
		})
	case Union:
		return len(a.Members) == len(b.Members) &&
			!slices.ContainsFunc(a.Members, func(member *Type) bool { return !contains(b.Members, member) })
	case Interface:
		return len(a.Methods) == len(b.Methods) && MissingMethod(a, b) == ""
	}
	return false
}

// Assignable reports whether a value of type from can be used where a value of
// type to is expected (SPEC.md, "Assignability"). Literals, which can take
// several types, are not considered here.
func Assignable(from, to *Type) bool {
	switch {
	case Identical(from, to), to.Kind == Any, from.Kind == Any:
		return true
	case from.Kind == Nil:
		return to.Kind == Optional
	case from.Kind == Optional:
		return to.Kind == Optional && Assignable(from.Element, to.Element)
	case from.Kind == Union:
		return from.Unassignable(to) == nil
	case to.Kind == Optional:
		return Assignable(from, to.Element)
	case to.Kind == Interface:
		return MissingMethod(from, to) == ""
	case to.Kind == Union:
		return slices.ContainsFunc(to.Members, func(member *Type) bool { return Assignable(from, member) })
	case from.IsPredeclaredNumber() && to.IsPredeclaredNumber():
		return numericRank(from) <= numericRank(to)
	}
	return false
}

// Unassignable returns the first member of a union that is not assignable to the type
// to, or nil if they all are.
func (t *Type) Unassignable(to *Type) *Type {
	for _, member := range t.Members {
		if !Assignable(member, to) {
			return member
		}
	}
	return nil
}

// Choose returns the type that a value of type from has after it is assigned to
// a union, or nil if it is not assignable. The type changes only for the numbers
// that must be converted to a member: the narrowest one that accepts them.
func (t *Type) Choose(from *Type) *Type {
	var narrowest *Type
	for _, member := range t.Members {
		switch {
		case !Assignable(from, member):
		case !member.IsNumeric() || member == from:
			return from
		case narrowest == nil || numericRank(member) < numericRank(narrowest):
			narrowest = member
		}
	}
	return narrowest
}

// numericRank orders the numeric types from the narrowest to the widest.
func numericRank(t *Type) int {
	switch t.Kind {
	case Byte:
		return 1
	case Int:
		return 2
	default:
		return 3
	}
}

// Common returns the type in which an operation between two numbers or two
// strings is performed, or nil if the types cannot be mixed.
//
// Predeclared numeric types are converted to the wider of the two. A declared
// type, such as "type Meters float", only mixes with itself and with the
// predeclared types that fit in it: adding an int to a Meters gives a Meters.
func Common(a, b *Type) *Type {
	switch {
	case a.Kind == String && b.Kind == String:
		if a == b || b == StringType {
			return a
		}
		if a == StringType {
			return b
		}
		return nil
	case !a.IsNumeric() || !b.IsNumeric():
		return nil
	case a == b:
		return a
	}
	narrow, wide := a, b
	if numericRank(a) > numericRank(b) || a.Kind == b.Kind && b.IsPredeclaredNumber() {
		narrow, wide = b, a
	}
	if !narrow.IsPredeclaredNumber() {
		return nil
	}
	return wide
}
