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
		{OptionalOf(OptionalOf(IntType)), "?int"},
		{OptionalOf(AnyType), "any"},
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
	}
	for _, test := range tests {
		if got := Assignable(test.from, test.to); got != test.want {
			t.Errorf("from %v to %v: got %v", test.from, test.to, got)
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
