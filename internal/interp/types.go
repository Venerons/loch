package interp

import (
	"math"

	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/token"
)

// Type is the type of a run-time value, or a type that describes a set of
// values, such as an interface.
type Type struct {
	kind Kind
	name string // empty for type literals, such as []int

	key      *Type // of maps
	element  *Type // of arrays and maps; for ?T, it is T
	fields   []field
	members  []ast.EnumMember     // of enums
	methods  map[string]*Function // declared for this type
	required map[string]int       // for interfaces: the methods and their number of parameters

	// definition is the declaration of the type, until it is processed: see
	// Interpreter.complete.
	definition *ast.TypeDecl
	scope      *scope // where it was declared
}

type field struct {
	name     string
	typ      *Type
	embedded bool
}

// The predeclared types.
var (
	anyType    = &Type{kind: KindAny, name: "any"}
	nilType    = &Type{kind: KindNil, name: "nil"}
	boolType   = &Type{kind: KindBool, name: "bool"}
	intType    = &Type{kind: KindInt, name: "int"}
	floatType  = &Type{kind: KindFloat, name: "float"}
	byteType   = &Type{kind: KindByte, name: "byte"}
	stringType = &Type{kind: KindString, name: "string"}

	// Functions do not remember the types of their parameters and results.
	functionType = &Type{kind: KindFunction, name: "fn"}

	// For now the types found by the checker are not used here: all the array
	// and map literals have the most general one.
	arrayType  = &Type{kind: KindArray, element: anyType}
	objectType = &Type{kind: KindMap, key: stringType, element: anyType}

	// errorInterface is the predeclared type error.
	errorInterface = &Type{kind: KindInterface, name: "error", required: map[string]int{"message": 0}}

	// The types of types and of modules, which are not really values.
	typeType   = &Type{kind: KindType, name: "type"}
	moduleType = &Type{kind: KindModule, name: "module"}
)

// String returns the name of the type, in the syntax of Loch.
func (t *Type) String() string {
	switch {
	case t.name != "":
		return t.name
	case t.kind == KindOptional:
		return "?" + t.element.String()
	case t.kind == KindArray:
		return "[]" + t.element.String()
	case t.kind == KindMap && t.key == stringType && t.element == anyType:
		return "object"
	case t.kind == KindMap:
		return "map[" + t.key.String() + "]" + t.element.String()
	case t.kind == KindStruct:
		return "struct"
	case t.kind == KindEnum:
		return "enum"
	}
	return "interface"
}

// identical reports whether two types are the same type (SPEC.md,
// "Assignability"). Named types are the same only if they come from the same
// declaration, while type literals are compared by structure.
func identical(a, b *Type) bool {
	if a == b {
		return true
	}
	if a.name != "" || b.name != "" || a.kind != b.kind {
		return false
	}
	switch a.kind {
	case KindArray, KindOptional:
		return identical(a.element, b.element)
	case KindMap:
		return identical(a.key, b.key) && identical(a.element, b.element)
	}
	return false
}

// declareTypes declares a group of types that may refer to each other. This is
// done in steps: first all the names are declared, with types still to be
// completed, and then each type is completed.
func (in *Interpreter) declareTypes(decls []*ast.TypeDecl, s *scope) {
	for _, decl := range decls {
		in.checkNew(decl.Pos(), decl.Name, s)
		if decl.Alias {
			// An alias has no type of its own to declare: resolveNamed will
			// find what it stands for, when it is needed.
			if s.aliases == nil {
				s.aliases = make(map[string]*ast.TypeDecl)
			}
			if _, exists := s.aliases[decl.Name]; exists {
				fail(decl.Pos(), "%s is already declared in this block", decl.Name)
			}
			s.aliases[decl.Name] = decl
			delete(s.variables, decl.Name) // from a previous entry of the session
			continue
		}
		t := &Type{name: decl.Name, definition: decl, scope: s, methods: make(map[string]*Function)}
		s.declare(decl.Name, variable{value: typeValue(t), constant: true})
	}
	for _, decl := range decls {
		name := &ast.NamedType{At: decl.At, Name: decl.Name}
		in.complete(in.resolveNamed(name, s))
	}
}

// complete gives to a declared type the structure written in its declaration.
func (in *Interpreter) complete(t *Type) {
	decl := t.definition
	if decl == nil {
		return // already done
	}
	t.definition = nil

	source := in.resolve(decl.Type, t.scope)
	in.complete(source)
	if source.kind == kindIncomplete {
		fail(decl.Pos(), "the type %s is defined in terms of itself", decl.Name)
	}
	t.kind = source.kind
	t.key, t.element = source.key, source.element
	t.fields, t.members, t.required = source.fields, source.members, source.required
}

// resolve returns the type denoted by a type annotation.
func (in *Interpreter) resolve(typ ast.Type, s *scope) *Type {
	switch n := typ.(type) {
	case *ast.NamedType:
		return in.resolveNamed(n, s)
	case *ast.ArrayType:
		return &Type{kind: KindArray, element: in.resolve(n.Element, s)}
	case *ast.MapType:
		return &Type{kind: KindMap, key: in.resolve(n.Key, s), element: in.resolve(n.Value, s)}
	case *ast.OptionalType:
		return &Type{kind: KindOptional, element: in.resolve(n.Base, s)}
	case *ast.FunctionType:
		return functionType
	case *ast.StructType:
		t := &Type{kind: KindStruct}
		for _, f := range n.Fields {
			t.fields = append(t.fields, field{name: f.Name, typ: in.resolve(f.Type, s), embedded: f.Embedded})
		}
		return t
	case *ast.InterfaceType:
		t := &Type{kind: KindInterface, required: make(map[string]int)}
		for _, embedded := range n.Embedded {
			other := in.resolveNamed(embedded, s)
			in.complete(other)
			if other.kind != KindInterface {
				fail(embedded.Pos(), "%v is not an interface", other)
			}
			for name, parameters := range other.required {
				t.required[name] = parameters
			}
		}
		for _, method := range n.Methods {
			t.required[method.Name] = len(method.Signature.Parameters)
		}
		return t
	default:
		return &Type{kind: KindEnum, members: typ.(*ast.EnumType).Members}
	}
}

func (in *Interpreter) resolveNamed(n *ast.NamedType, s *scope) *Type {
	if n.Module == "" {
		in.resolveAlias(n.Name, s)
	}
	isFuture := n.Name == "iter" || n.Name == "task" || n.Name == "channel"
	if len(n.Arguments) > 0 || isFuture && s.lookup(n.Name) == nil {
		fail(n.Pos(), "not implemented yet: the type %s", n.Name)
	}

	var expr ast.Expr = &ast.Ident{At: n.At, Name: n.Name}
	if n.Module != "" {
		expr = &ast.Selector{At: n.At, Object: &ast.Ident{At: n.At, Name: n.Module}, Name: n.Name}
	}
	value := in.evaluate(expr, s)
	if value.kind() != KindType {
		fail(n.Pos(), "%s is not a type", n.Name)
	}
	return value.asType()
}

// resolveAlias declares the type that an alias stands for, if the name is the
// one of an alias not resolved yet.
func (in *Interpreter) resolveAlias(name string, s *scope) {
	for ; s != nil && !s.declares(name); s = s.parent {
		if decl, ok := s.aliases[name]; ok {
			// If the alias refers to itself, the second time it will be
			// undefined.
			delete(s.aliases, name)
			t := in.resolve(decl.Type, s)
			s.declare(name, variable{value: typeValue(t), constant: true})
			return
		}
	}
}

func (in *Interpreter) declareMethod(n *ast.MethodDecl, s *scope) {
	t := in.resolve(n.Receiver.Type, s)
	switch {
	case t.scope != s:
		fail(n.Receiver.Pos(), "methods can only be declared for the types of this module, not for %v", t)
	case t.kind == KindInterface || t.kind == KindOptional || t.kind == KindAny:
		fail(n.Receiver.Pos(), "methods cannot be declared for %v", t)
	}
	if _, exists := t.methods[n.Name]; exists && !s.redeclarable {
		fail(n.Pos(), "the type %v already has a method %s", t, n.Name)
	}
	for _, f := range t.fields {
		if f.name == n.Name {
			fail(n.Pos(), "the type %v already has a field %s", t, n.Name)
		}
	}
	method := newFunction(t.name+"."+n.Name, n.Function, s)
	method.receiverName = n.Receiver.Name
	t.methods[n.Name] = method
}

// methodParameters returns the number of parameters of a method, and whether
// the type has it.
func methodParameters(t *Type, name string) (count int, found bool) {
	if method, ok := t.methods[name]; ok {
		return method.parameters, true
	}
	if count, ok := t.required[name]; ok {
		return count, true
	}
	if t.kind == KindError && name == "message" {
		return 0, true
	}
	if t.fieldIndex(name) >= 0 {
		return 0, false // the field hides any promoted method
	}
	if path := t.promoted(name); len(path) > 0 {
		for _, index := range path {
			t = t.fields[index].typ
		}
		return methodParameters(t, name)
	}
	return 0, false
}

// implements reports whether the values of a type have all the methods of an
// interface. For now, only the names and the number of parameters are compared.
func implements(t, interfaceType *Type) bool {
	for name, parameters := range interfaceType.required {
		if count, found := methodParameters(t, name); !found || count != parameters {
			return false
		}
	}
	return true
}

// hasType reports whether a value is of the given type, without converting it.
func hasType(v Value, t *Type) bool {
	switch t.kind {
	case KindAny:
		return true
	case KindNil:
		return v.isNil()
	case KindOptional:
		return v.isNil() || hasType(v, t.element)
	}
	if v.isNil() {
		return false
	}
	if t.kind == KindInterface {
		return implements(v.typ, t)
	}
	return identical(v.typ, t)
}

// assignable verifies that a value can be stored where a type is required, such
// as in the field of a struct. It returns the value to store, which may have
// been converted to a wider numeric type.
//
// For now, the interpreter does not know what the checker has found out:
// whether the value comes from a literal, and the types of functions and of
// array and map literals. In these cases the value is accepted.
func assignable(v Value, t *Type) (result Value, ok bool) {
	if hasType(v, t) {
		return v, true
	}
	switch t.kind {
	case KindOptional:
		return assignable(v, t.element)
	case KindFloat, KindInt, KindByte:
		// An int that fits in a byte could come from a literal.
		fitsInByte := v.kind() == KindInt && v.asInt() >= 0 && v.asInt() <= 255
		// The same goes for a float without fractional part and an int.
		isWhole := v.kind() == KindFloat && t.kind == KindInt &&
			v.asFloat() == math.Trunc(v.asFloat()) && isInt64(v.asFloat())
		if isPredeclared(v.typ) && (numericRank(v.kind()) <= numericRank(t.kind) || fitsInByte || isWhole) {
			return convertNumber(v, t), true
		}
	case KindFunction:
		return v, v.kind() == KindFunction
	case KindArray:
		return v, v.typ != nil && identical(v.typ, arrayType)
	case KindMap:
		return v, v.typ != nil && identical(v.typ, objectType)
	}
	return v, false
}

// store returns the value to be stored where a type is required, or throws an
// error if it is not possible. The description tells where.
func store(pos token.Position, v Value, t *Type, where string) Value {
	result, ok := assignable(v, t)
	if !ok {
		throw(pos, typeError, "cannot use %s as %v in %s", v.typeName(), t, where)
	}
	return result
}

// numericRank orders the numeric types from the narrowest to the widest.
func numericRank(kind Kind) int {
	switch kind {
	case KindByte:
		return 1
	case KindInt:
		return 2
	default:
		return 3
	}
}
