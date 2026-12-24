package types

import (
	"maps"
	"slices"
)

// Member is a field or method of a type.
type Member struct {
	Type    *Type // for methods, a function type
	IsField bool
	// Path contains the positions of the embedded fields to go through in order
	// to reach the member. It is empty if the member is not promoted.
	Path []int
}

// own returns a member declared by the type itself, not considering embedded
// fields.
func (t *Type) own(name string) *Member {
	if t.Kind == Parameter && t.Constraint.Kind == Interface {
		return t.Constraint.own(name)
	}
	if method := t.method(name); method != nil {
		return &Member{Type: method}
	}
	if field := t.Field(name); field != nil {
		return &Member{Type: field.Type, IsField: true}
	}
	return nil
}

// method returns the type of a method declared for the type, or nil.
//
// The methods of a generic type can mention other instances of the same type, as
// in "fn (l List[T]) chunks(size int) List[List[T]]". If they were all given to
// an instance when it is created, this would never end: their types are computed
// when they are needed.
func (t *Type) method(name string) *Type {
	if t.Instance != nil && t.Kind != Interface {
		return t.Instance.Actual(t.Instance.Generic.Type.Methods[name])
	}
	return t.Methods[name]
}

// Field returns the field with the given name of a struct type, not considering
// embedded fields. It is nil if there is none.
func (t *Type) Field(name string) *Field {
	for i := range t.Fields {
		if t.Fields[i].Name == name {
			return &t.Fields[i]
		}
	}
	return nil
}

// Enumerator returns the enumerator with the given name of an enum type, or nil.
func (t *Type) Enumerator(name string) *Enumerator {
	for i := range t.Enumerators {
		if t.Enumerators[i].Name == name {
			return &t.Enumerators[i]
		}
	}
	return nil
}

// Member returns the field or method with the given name, or nil. It may be
// promoted from an embedded field.
//
// The search proceeds by levels: first the type itself, then the types embedded
// in it, then those embedded in them, and so on, so that the nearest member is
// found first.
func (t *Type) Member(name string) *Member {
	if member := t.own(name); member != nil {
		return member // the most common case
	}
	type candidate struct {
		typ  *Type
		path []int
	}
	level := []candidate{{typ: t}}
	visited := map[*Type]bool{t: true}
	for len(level) > 0 {
		var next []candidate
		for _, c := range level {
			if member := c.typ.own(name); member != nil {
				member.Path = c.path
				return member
			}
			for i, field := range c.typ.Fields {
				if field.Embedded && !visited[field.Type] {
					visited[field.Type] = true
					// The path is cloned, because several fields extend it.
					next = append(next, candidate{field.Type, append(slices.Clone(c.path), i)})
				}
			}
		}
		level = next
	}
	return nil
}

// MissingMethod returns the name of the first method, in alphabetical order,
// that a type should have to implement an interface but does not have, or has
// with other parameters or results. It is empty if the type implements the
// interface. The metamethods of embedded types do not count, since the operations
// do not use them.
func MissingMethod(t, interfaceType *Type) string {
	for _, name := range slices.Sorted(maps.Keys(interfaceType.Methods)) {
		member := t.Member(name)
		if member == nil || member.IsField || !Identical(member.Type, interfaceType.Methods[name]) ||
			IsMetamethod(name) && len(member.Path) > 0 {
			return name
		}
	}
	return ""
}

// BuiltinMember returns the type of a member that all the strings, arrays,
// maps, tasks, channels or iterators have, or nil if there is none with the given name.
func (t *Type) BuiltinMember(name string) *Type {
	if member, ok := t.builtin[name]; ok {
		return member
	}
	member := t.newBuiltinMember(name)
	if member != nil {
		if t.builtin == nil {
			t.builtin = make(map[string]*Type)
		}
		t.builtin[name] = member
	}
	return member
}

func (t *Type) newBuiltinMember(name string) *Type {
	switch t.Kind {
	case String:
		if name == "length" {
			return IntType
		}
	case Array:
		switch name {
		case "length":
			return IntType
		case "get":
			return FunctionOf([]*Type{IntType}, OptionalOf(t.Element))
		case "push":
			return VariadicOf([]*Type{t.Element})
		case "pop":
			return FunctionOf(nil, t.Element)
		case "insert":
			return FunctionOf([]*Type{IntType, t.Element})
		case "remove":
			return FunctionOf([]*Type{IntType}, t.Element)
		case "clear":
			return FunctionOf(nil)
		}
	case Map:
		switch name {
		case "length":
			return IntType
		case "get":
			return FunctionOf([]*Type{t.Key}, OptionalOf(t.Element))
		case "set":
			return FunctionOf([]*Type{t.Key, t.Element})
		case "has":
			return FunctionOf([]*Type{t.Key}, BoolType)
		case "delete":
			return FunctionOf([]*Type{t.Key})
		case "keys":
			return FunctionOf(nil, ArrayOf(t.Key))
		case "values":
			return FunctionOf(nil, ArrayOf(t.Element))
		case "clear":
			return FunctionOf(nil)
		}
	case Task:
		if name == "wait" {
			// There can be at most one argument, the timeout, but a function
			// type cannot say it: whoever calls the method must verify it.
			return VariadicOf([]*Type{FloatType}, t.Results...)
		}
	case Iterator:
		if name == "close" {
			return FunctionOf(nil)
		}
	case Channel:
		switch name {
		case "send":
			return FunctionOf([]*Type{t.Element})
		case "receive":
			return FunctionOf(nil, OptionalOf(t.Element))
		case "close":
			return FunctionOf(nil)
		}
	}
	return nil
}
