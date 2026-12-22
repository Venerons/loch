package types

import "testing"

// parameter returns a type parameter for the tests.
func parameter(name string, constraint *Type) *Type {
	return &Type{Kind: Parameter, Name: name, Constraint: constraint}
}

func TestInstantiate(t *testing.T) {
	k, v := parameter("K", Hashable), parameter("V", AnyType)
	pair := NewGenericType("Pair", []*Type{k, v})

	// This instance is created before the structure of the type is known.
	early := pair.Instantiate([]*Type{StringType, ArrayOf(IntType)}).Type
	pair.Type.Kind = Struct
	pair.Type.Fields = []Field{
		{Name: "entries", Type: MapOf(k, v)},
		{Name: "next", Type: OptionalOf(pair.Type)},
	}
	if !pair.Define() {
		t.Fatal("Pair cannot be defined")
	}
	if got := early.String(); got != "Pair[string, []int]" {
		t.Errorf("wrong name: %s", got)
	}
	if got := early.Fields[0].Type.String(); got != "map[string][]int" {
		t.Errorf("wrong type of the field entries: %s", got)
	}
	if early.Fields[1].Type.Element != early {
		t.Errorf("the field next is not an optional %v", early)
	}

	// The same arguments always give the same type.
	if again := pair.Instantiate([]*Type{StringType, ArrayOf(IntType)}).Type; again != early {
		t.Errorf("two types for %v", early)
	}
	// Different types can have the same name, if they come from two modules.
	other := &Type{Kind: Struct, Name: "Point"}
	if pair.Instantiate([]*Type{point, IntType}).Type == pair.Instantiate([]*Type{other, IntType}).Type {
		t.Error("the same type for the arguments Point of two modules")
	}
}

func TestActual(t *testing.T) {
	p := parameter("T", AnyType)
	list := NewGenericType("List", []*Type{p})
	list.Type.Kind, list.Type.Element = Array, p
	list.Define()

	tests := []struct {
		typ, argument *Type
		want          string
	}{
		{p, IntType, "int"},
		{StringType, IntType, "string"},
		{ArrayOf(OptionalOf(p)), IntType, "[]?int"},
		{FunctionOf([]*Type{p}, TaskOf(p)), IntType, "fn(int) task[int]"},
		{MapOf(StringType, ChannelOf(p)), meters, "map[string]channel[Meters]"},
		{list.Type, IntType, "List[int]"},
		{ArrayOf(list.Instantiate([]*Type{ArrayOf(p)}).Type), IntType, "[]List[[]int]"},
		{OptionalOf(p), OptionalOf(IntType), "?int"},
		{OptionalOf(p), AnyType, "any"},
		{UnionOf(p, StringType), IntType, "int | string"},
		{UnionOf(p, StringType), StringType, "string"},
		{UnionOf(p, StringType), AnyType, "any"},
		{UnionOf(p, StringType), OptionalOf(IntType), "?(int | string)"},
	}
	for _, test := range tests {
		function := &Generic{Name: "f", Parameters: []*Type{p}, Type: FunctionOf(nil)}
		if got := function.Instantiate([]*Type{test.argument}).Actual(test.typ).String(); got != test.want {
			t.Errorf("%v with T = %v: got %s, want %s", test.typ, test.argument, got, test.want)
		}
	}
}

// TestDeepTypes creates types with thousands of levels, as a function that calls
// itself with a larger type does. It takes a long time if each of them requires
// copying the text of all the previous ones more than once.
func TestDeepTypes(t *testing.T) {
	p := parameter("T", AnyType)
	function := &Generic{Name: "f", Parameters: []*Type{p}, Type: FunctionOf([]*Type{p})}
	argument := IntType
	for range 3000 {
		argument = function.Instantiate([]*Type{argument}).Actual(ArrayOf(p))
	}
	if got := len(argument.String()); got != 3000*len("[]")+len("int") {
		t.Errorf("wrong length of the name: %d", got)
	}
}

func TestSatisfies(t *testing.T) {
	number := UnionOf(IntType, FloatType)
	tests := []struct {
		typ, constraint *Type
		want            bool
	}{
		{FunctionOf(nil), AnyType, true},
		{FunctionOf(nil), Comparable, false},
		{ArrayOf(IntType), Comparable, true},
		{ArrayOf(IntType), Hashable, false},
		{point, Hashable, true},
		{point, Ordered, false},
		{color, Ordered, true},
		{id, Ordered, true},
		{BoolType, Ordered, false},
		{StringType, Number, false},
		{meters, Number, true},
		{OptionalOf(IntType), Number, false},
		{failure, ErrorType, true},
		{OptionalOf(failure), ErrorType, false},
		{point, ErrorType, false},
		{IntType, number, true},
		{ByteType, number, false},
		{meters, number, false},
		{AnyType, Number, true},
		{AnyType, ErrorType, true},

		{parameter("T", Number), Ordered, true},
		{parameter("T", Ordered), Number, false},
		{parameter("T", Ordered), Hashable, false},
		{parameter("T", Number), Hashable, true},
		{parameter("T", Comparable), Hashable, false},
		{parameter("T", AnyType), Comparable, false},
		{parameter("T", number), Number, true},
		{parameter("T", number), UnionOf(FloatType, StringType, IntType), true},
		{parameter("T", Number), number, false}, // it could be Meters
		{parameter("T", ErrorType), ErrorType, true},
	}
	for _, test := range tests {
		if got := test.typ.Satisfies(test.constraint); got != test.want {
			t.Errorf("%v (%v) satisfies %v: got %v", test.typ, test.typ.Constraint, test.constraint, got)
		}
	}
}

func TestGrowsForever(t *testing.T) {
	tests := []struct {
		name  string
		field func(self *Generic, p *Type) *Type
		want  bool
	}{
		{"T", func(_ *Generic, p *Type) *Type { return p }, false},
		{"?Node[T]", func(self *Generic, p *Type) *Type { return OptionalOf(self.Type) }, false},
		{"?Node[int]", func(self *Generic, p *Type) *Type {
			return OptionalOf(self.Instantiate([]*Type{IntType}).Type)
		}, false},
		{"?Node[[]T]", func(self *Generic, p *Type) *Type {
			return OptionalOf(self.Instantiate([]*Type{ArrayOf(p)}).Type)
		}, true},
		{"[]Node[Node[T]]", func(self *Generic, p *Type) *Type {
			return ArrayOf(self.Instantiate([]*Type{self.Type}).Type)
		}, true},
	}
	for _, test := range tests {
		p := parameter("T", AnyType)
		node := NewGenericType("Node", []*Type{p})
		node.Type.Kind = Struct
		node.Type.Fields = []Field{{Name: "x", Type: test.field(node, p)}}
		if defined := node.Define(); defined == test.want {
			t.Errorf("Node[T] with a field %s: Define returned %v", test.name, defined)
		}
	}
}
