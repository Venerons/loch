package types

import "testing"

// Some declared types.
var (
	meters = &Type{Kind: Float, Name: "Meters"}
	feet   = &Type{Kind: Float, Name: "Feet"}
	small  = &Type{Kind: Byte, Name: "Small"}
	id     = &Type{Kind: String, Name: "Id"}
	color  = &Type{Kind: Enum, Name: "Color", Enumerators: []Enumerator{{Name: "Red"}}}
	point  = &Type{Kind: Struct, Name: "Point", Fields: []Field{{Name: "x", Type: FloatType}}}
	vector = &Type{Kind: Struct, Name: "Vector", Fields: []Field{{Name: "x", Type: FloatType}}}

	failure = &Type{Kind: Struct, Name: "Failure", Methods: ErrorType.Methods}
	// Its method message has no result type, so it returns any.
	untyped = &Type{Kind: Struct, Name: "Untyped", Methods: map[string]*Type{
		"message": FunctionOf(nil, AnyType),
	}}
	embedding = &Type{Kind: Struct, Name: "Embedding", Fields: []Field{
		{Name: "Failure", Type: failure, Embedded: true},
		{Name: "Point", Type: point, Embedded: true},
	}}
)

func TestString(t *testing.T) {
	tests := []struct {
		typ  *Type
		want string
	}{
		{IntType, "int"},
		{ArrayOf(OptionalOf(StringType)), "[]?string"},
		{ObjectType, "object"},
		{MapOf(IntType, ArrayOf(point)), "map[int][]Point"},
		{FunctionOf(nil), "fn()"},
		{VariadicOf([]*Type{IntType, StringType}, BoolType), "fn(int, ...string) bool"},
		{FunctionOf([]*Type{AnyType}, IntType, StringType), "fn(any) (int, string)"},
		{IteratorOf(StringType, ArrayOf(IntType)), "iter[string, []int]"},
		{OptionalOf(OptionalOf(IntType)), "?int"},
		{OptionalOf(AnyType), "any"},
		{UnionOf(IntType, StringType, IntType), "int | string"},
		{UnionOf(IntType, IntType), "int"},
		{UnionOf(UnionOf(IntType, StringType), UnionOf(StringType, BoolType)), "int | string | bool"},
		{ArrayOf(OptionalOf(UnionOf(IntType, StringType))), "[]?(int | string)"},
		{MapOf(UnionOf(IntType, StringType), UnionOf(IntType, StringType)), "map[int | string](int | string)"},
		{UnionOf(ArrayOf(IntType), StringType), "[]int | string"},
		{FunctionOf(nil, UnionOf(IntType, StringType)), "fn() int | string"},
		{UnionOf(FunctionOf(nil, IntType), FunctionOf(nil)), "(fn() int) | fn()"},
		{UnionOf(ArrayOf(OptionalOf(FunctionOf(nil, IntType))), IntType), "([]?fn() int) | int"},
	}
	for _, test := range tests {
		if got := test.typ.String(); got != test.want {
			t.Errorf("got %s, want %s", got, test.want)
		}
	}
}

func TestAssignable(t *testing.T) {
	tests := []struct {
		from, to *Type
		want     bool
	}{
		{IntType, IntType, true},
		{ByteType, FloatType, true},
		{FloatType, IntType, false},
		{IntType, meters, false},
		{meters, FloatType, false},
		{meters, feet, false},
		{StringType, id, false},

		{NilType, OptionalOf(IntType), true},
		{NilType, IntType, false},
		{NilType, AnyType, true},
		{IntType, OptionalOf(FloatType), true},
		{OptionalOf(IntType), IntType, false},
		{OptionalOf(IntType), AnyType, true},
		{OptionalOf(ByteType), OptionalOf(FloatType), true},
		{OptionalOf(FloatType), OptionalOf(IntType), false},
		{AnyType, point, true},

		{ArrayOf(IntType), ArrayOf(IntType), true},
		{ArrayOf(IntType), ArrayOf(AnyType), false},
		{ObjectType, MapOf(StringType, AnyType), true},
		{point, vector, false},

		{failure, ErrorType, true},
		{embedding, ErrorType, true},
		{untyped, ErrorType, false},
		{OptionalOf(failure), ErrorType, false},
		{ErrorType, failure, false},

		{FunctionOf([]*Type{IntType}, IntType), FunctionOf([]*Type{IntType}, IntType), true},
		{FunctionOf([]*Type{IntType}, IntType), FunctionOf([]*Type{AnyType}, IntType), false},
		{FunctionOf([]*Type{IntType}), VariadicOf([]*Type{IntType}), false},

		{IntType, UnionOf(StringType, IntType), true},
		{ByteType, UnionOf(StringType, FloatType), true},
		{FloatType, UnionOf(StringType, IntType), false},
		{IntType, UnionOf(meters, StringType), false},
		{NilType, UnionOf(IntType, StringType), false},
		{NilType, OptionalOf(UnionOf(IntType, StringType)), true},
		{IntType, OptionalOf(UnionOf(IntType, StringType)), true},
		{OptionalOf(IntType), OptionalOf(UnionOf(IntType, StringType)), true},
		{OptionalOf(IntType), UnionOf(IntType, StringType), false},
		{UnionOf(IntType, StringType), UnionOf(StringType, IntType), true},
		{UnionOf(IntType, StringType), UnionOf(BoolType, StringType, IntType), true},
		{UnionOf(IntType, StringType), IntType, false},
		{UnionOf(IntType, ByteType), FloatType, true},
		{UnionOf(point, failure), ErrorType, false},
		{UnionOf(embedding, failure), ErrorType, true},
		{failure, UnionOf(IntType, ErrorType), true},
		{ArrayOf(UnionOf(IntType, StringType)), ArrayOf(UnionOf(StringType, IntType)), true},
		{ArrayOf(IntType), ArrayOf(UnionOf(IntType, StringType)), false},
	}
	for _, test := range tests {
		if got := Assignable(test.from, test.to); got != test.want {
			t.Errorf("from %v to %v: got %v", test.from, test.to, got)
		}
	}
}

func TestChoose(t *testing.T) {
	empty := &Type{Kind: Interface}
	tests := []struct{ union, from, want *Type }{
		{UnionOf(FloatType, IntType), IntType, IntType},
		{UnionOf(FloatType, IntType), ByteType, IntType},
		{UnionOf(FloatType, StringType), ByteType, FloatType},
		{UnionOf(ByteType, StringType), IntType, nil},
		{UnionOf(meters, StringType), IntType, nil},
		{UnionOf(FloatType, empty), IntType, IntType},
		{UnionOf(ErrorType, StringType), failure, failure},
	}
	for _, test := range tests {
		if got := test.union.Choose(test.from); got != test.want {
			t.Errorf("%v assigned to %v: got %v, want %v", test.from, test.union, got, test.want)
		}
	}
}

func TestCommon(t *testing.T) {
	tests := []struct{ a, b, want *Type }{
		{IntType, IntType, IntType},
		{ByteType, ByteType, ByteType},
		{ByteType, IntType, IntType},
		{IntType, FloatType, FloatType},
		{meters, IntType, meters},
		{meters, FloatType, meters},
		{meters, meters, meters},
		{meters, feet, nil},
		{small, ByteType, small},
		{small, IntType, nil}, // an int does not fit
		{StringType, id, id},
		{StringType, IntType, nil},
		{BoolType, BoolType, nil},
		{color, color, nil},
	}
	for _, test := range tests {
		// The order of the operands does not matter.
		if got := Common(test.a, test.b); got != test.want {
			t.Errorf("%v and %v: got %v, want %v", test.a, test.b, got, test.want)
		}
		if got := Common(test.b, test.a); got != test.want {
			t.Errorf("%v and %v: got %v, want %v", test.b, test.a, got, test.want)
		}
	}
}

func TestConvertible(t *testing.T) {
	bytes := ArrayOf(ByteType)
	tests := []struct {
		from, to *Type
		want     bool
	}{
		{FloatType, ByteType, true},
		{meters, feet, true},
		{StringType, IntType, true},
		{IntType, StringType, false},
		{StringType, ByteType, false},
		{StringType, id, true},
		{StringType, bytes, true},
		{bytes, StringType, true},
		{ArrayOf(IntType), StringType, false},
		{IntType, color, true},
		{color, IntType, true},
		{StringType, color, true},
		{color, StringType, false},
		{color, FloatType, false},
		{ObjectType, point, true},
		{point, ObjectType, true},
		{point, MapOf(StringType, FloatType), false},
		{point, vector, true},
		{point, failure, false},
		{ArrayOf(StringType), ArrayOf(IntType), true},
		{ArrayOf(BoolType), ArrayOf(IntType), false},
		{ObjectType, MapOf(StringType, IntType), true},
		{MapOf(IntType, IntType), MapOf(BoolType, IntType), false},
		{AnyType, point, true},
		{NilType, IntType, false},
		{NilType, OptionalOf(IntType), true},
		{StringType, OptionalOf(IntType), true},
		{UnionOf(IntType, StringType), FloatType, true},
		{UnionOf(IntType, BoolType), FloatType, false},
		{IntType, UnionOf(IntType, StringType), true},
		{StringType, UnionOf(IntType, FloatType), false},
		{ArrayOf(UnionOf(IntType, StringType)), ArrayOf(IntType), true},
	}
	for _, test := range tests {
		if got := Convertible(test.from, test.to); got != test.want {
			t.Errorf("from %v to %v: got %v", test.from, test.to, got)
		}
	}
}

func TestMember(t *testing.T) {
	if m := embedding.Member("x"); m == nil || !m.IsField || m.Type != FloatType {
		t.Errorf("promoted field: got %v", m)
	}
	if m := embedding.Member("message"); m == nil || m.IsField {
		t.Errorf("promoted method: got %v", m)
	}
	if m := embedding.Member("y"); m != nil {
		t.Errorf("missing member: got %v", m)
	}
}

func TestMetamethods(t *testing.T) {
	version := &Type{Kind: Struct, Name: "Version"}
	version.Methods = map[string]*Type{"__compare": FunctionOf([]*Type{version}, IntType)}
	set := &Type{Kind: Struct, Name: "Set"}
	set.Methods = map[string]*Type{"__eq": FunctionOf([]*Type{set}, BoolType)}
	release := &Type{Kind: Struct, Name: "Release", Fields: []Field{{Name: "Version", Type: version, Embedded: true}}}
	comparable := &Type{Kind: Interface, Name: "Comparable", Methods: map[string]*Type{
		"__compare": FunctionOf([]*Type{version}, IntType),
	}}

	tests := []struct {
		typ                 *Type
		isOrdered, canBeKey bool
		implements          bool // the interface Comparable
	}{
		{version, true, false, true},
		{set, false, false, false},
		{point, false, true, false},
		{release, false, true, false}, // the metamethod of Version is not used
	}
	for _, test := range tests {
		if got := test.typ.IsOrdered(); got != test.isOrdered {
			t.Errorf("%v is ordered: got %v", test.typ, got)
		}
		if got := test.typ.CanBeKey(); got != test.canBeKey {
			t.Errorf("%v can be a key: got %v", test.typ, got)
		}
		if got := Assignable(test.typ, comparable); got != test.implements {
			t.Errorf("%v implements Comparable: got %v", test.typ, got)
		}
	}
	if release.Member("__compare") == nil {
		t.Error("the metamethod of Version cannot be called on a Release")
	}
}
