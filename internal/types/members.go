package types

import (
	"maps"
	"slices"
)

// Member is a field or method of a type.
type Member struct {
	Type    *Type // for methods, a function type
	IsField bool
}

// own returns a member declared by the type itself, not considering embedded
// fields.
func (t *Type) own(name string) *Member {
	if method, ok := t.Methods[name]; ok {
		return &Member{Type: method}
	}
	if field := t.Field(name); field != nil {
		return &Member{Type: field.Type, IsField: true}
	}
	return nil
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

func (t *Type) HasEnumerator(name string) bool {
	return slices.Contains(t.Enumerators, name)
}

// Member returns the field or method with the given name, or nil. It may be
// promoted from an embedded field.
//
// The search proceeds by levels: first the type itself, then the types embedded
// in it, then those embedded in them, and so on, so that the nearest member is
// found first.
func (t *Type) Member(name string) *Member {
	level := []*Type{t}
	visited := map[*Type]bool{t: true}
	for len(level) > 0 {
		var next []*Type
		for _, candidate := range level {
			if member := candidate.own(name); member != nil {
				return member
			}
			for _, field := range candidate.Fields {
				if field.Embedded && !visited[field.Type] {
					visited[field.Type] = true
					next = append(next, field.Type)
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
// interface.
func MissingMethod(t, interfaceType *Type) string {
	for _, name := range slices.Sorted(maps.Keys(interfaceType.Methods)) {
		member := t.Member(name)
		if member == nil || member.IsField || !Identical(member.Type, interfaceType.Methods[name]) {
			return name
		}
	}
	return ""
}

// BuiltinMember returns the type of a member that all the strings, arrays or
// maps have, or nil if there is none with the given name.
func (t *Type) BuiltinMember(name string) *Type {
	switch t.Kind {
	case String:
		if name == "length" {
			return IntType
		}
	case Array:
		switch name {
		case "length":
			return IntType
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
	}
	return nil
}
