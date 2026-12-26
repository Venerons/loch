package checker

import (
	"fmt"
	"maps"
	"slices"

	"github.com/venerons/loch/internal/ast"
	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

// definition is the declaration of a type, and the scope that contains it.
type definition struct {
	decl  *ast.TypeDecl
	scope *scope
}

// declareAll declares the types, methods and functions of a module, which are
// visible everywhere in it, also before their declaration.
func (c *Checker) declareAll(statements []ast.Stmt) {
	s := c.module.scope
	var decls []*ast.TypeDecl
	for _, statement := range statements {
		if decl, ok := statement.(*ast.TypeDecl); ok {
			decls = append(decls, decl)
		}
	}
	for _, t := range c.declareTypes(decls, s) {
		c.module.declared[t] = true
	}

	for _, statement := range statements {
		switch n := statement.(type) {
		case *ast.FunctionDecl:
			c.declareFunction(n, s)
		case *ast.MethodDecl:
			c.declareMethod(n, s)
		}
	}
}

func (c *Checker) declareFunction(n *ast.FunctionDecl, s *scope) {
	sym := &symbol{kind: constantSymbol}
	inner := s
	if len(n.TypeParameters) > 0 {
		sym.generic = &types.Generic{Name: n.Name}
		sym.generic.Parameters, inner = c.typeParameters(n.TypeParameters, s)
		c.constraints(n.TypeParameters, sym.generic.Parameters, inner)
	}
	sym.typ = c.functionType(n.Function, nil, inner)
	if n.Generic = sym.generic; n.Generic != nil {
		n.Generic.Type = sym.typ
	}
	if n.Function.Body == nil {
		// The name of the file is the path of the module.
		sym.native = &ast.NativeFunction{Module: n.Pos().File, Name: n.Name, Static: sym.typ}
	}
	c.declare(n.Pos(), n.Name, sym, s)
	c.checkBody(n.Function, c.functionScope(n.Function, sym.typ, inner))
}

// declareTypes declares a group of types that may refer to each other, and
// returns the new ones. This is done in steps: first all the names are declared,
// with types still to be completed, and then each type is completed.
func (c *Checker) declareTypes(decls []*ast.TypeDecl, s *scope) (declared []*types.Type) {
	var positions []token.Position // of the new types
	for _, decl := range decls {
		if decl.Alias {
			c.declare(decl.Pos(), decl.Name, &symbol{kind: typeSymbol, alias: decl}, s)
			continue
		}
		sym := &symbol{kind: typeSymbol, typ: &types.Type{Name: decl.Name}}
		inner := s
		if len(decl.TypeParameters) > 0 {
			var parameters []*types.Type
			parameters, inner = c.typeParameters(decl.TypeParameters, s)
			sym.generic = types.NewGenericType(decl.Name, parameters)
			sym.typ = sym.generic.Type
		}
		c.definitions[sym.typ] = definition{decl, inner}
		c.declare(decl.Pos(), decl.Name, sym, s)
		declared = append(declared, sym.typ)
		positions = append(positions, decl.Pos())
	}

	for _, decl := range decls {
		if decl.Alias {
			c.resolveAlias(s.symbols[decl.Name], s)
		}
	}
	for _, t := range declared {
		c.complete(t)
	}
	for i, t := range declared {
		if containsItself(t) {
			c.fail(positions[i], "the type %v contains itself: use an optional type for the field", t)
		}
	}
	return declared
}

// complete gives to a declared type the structure written in its declaration.
func (c *Checker) complete(t *types.Type) {
	if t.Instance != nil {
		// All the instances of a generic type are completed together.
		t = t.Instance.Generic.Type
	}
	def, ok := c.definitions[t]
	if !ok {
		return // already done, or being done
	}
	delete(c.definitions, t)

	if t.Instance != nil {
		c.constraints(def.decl.TypeParameters, t.Instance.Generic.Parameters, def.scope)
	}
	source := c.resolve(def.decl.Type, def.scope)
	c.complete(source)
	if source.Kind == types.Parameter {
		c.fail(def.decl.Pos(), "type cannot create a new type from the type parameter %v", source)
		source = types.AnyType
	}
	if source.Kind == types.Union {
		c.fail(def.decl.Pos(), "type cannot create a new type from a union: to give it a name, use alias %s = ...", def.decl.Name)
		source = types.AnyType
	}
	if source.Kind == types.Incomplete {
		c.fail(def.decl.Pos(), "the type %s is defined in terms of itself", def.decl.Name)
		source = types.AnyType
	}
	name, instance := t.Name, t.Instance
	*t = *source
	t.Name, t.Instance = name, instance
	// A new type does not have the methods of the type it is defined from,
	// unless these are part of its definition.
	if t.Kind == types.Interface || t.Kind == types.Error || t.Kind == types.Mutex {
		t.Methods = maps.Clone(source.Methods)
	} else {
		t.Methods = make(map[string]*types.Type)
	}
	if instance != nil && !instance.Generic.Define() {
		c.fail(def.decl.Pos(), "the type %v is infinite: to define each of its instances, a larger one is needed", t)
		*t = types.Type{Kind: types.Any, Name: name, Instance: instance}
		instance.Generic.Define()
	}
}

// containsItself reports whether a struct has a field of its own type, directly
// or inside another struct. It would be impossible to create one.
func containsItself(t *types.Type) bool {
	visited := make(map[*types.Type]bool)
	var reaches func(from *types.Type) bool
	reaches = func(from *types.Type) bool {
		for _, field := range from.Fields {
			if field.Type == t {
				return true
			}
			if !visited[field.Type] {
				visited[field.Type] = true
				if reaches(field.Type) {
					return true
				}
			}
		}
		return false
	}
	return reaches(t)
}

// resolve returns the type denoted by a type annotation.
func (c *Checker) resolve(typ ast.Type, s *scope) *types.Type {
	switch n := typ.(type) {
	case *ast.NamedType:
		return c.resolveNamed(n, s)
	case *ast.ArrayType:
		return types.ArrayOf(c.resolve(n.Element, s))
	case *ast.MapType:
		key := c.resolve(n.Key, s)
		c.later(func() { // the type of the key may still be incomplete
			if !key.CanBeKey() {
				c.fail(n.Key.Pos(), "%v cannot be the type of the keys of a map", key)
			}
		})
		return types.MapOf(key, c.resolve(n.Value, s))
	case *ast.OptionalType:
		return types.OptionalOf(c.resolve(n.Base, s))
	case *ast.UnionType:
		return c.resolveUnion(n, s)
	case *ast.FunctionType:
		return c.signature(n.Signature, nil, s)
	case *ast.StructType:
		t := &types.Type{Kind: types.Struct}
		for _, field := range n.Fields {
			t.Fields = append(t.Fields, types.Field{
				Name: field.Name, Type: c.resolve(field.Type, s), Embedded: field.Embedded,
			})
		}
		return t
	case *ast.InterfaceType:
		return c.resolveInterface(n, s)
	default:
		t := &types.Type{Kind: types.Enum}
		for _, member := range typ.(*ast.EnumType).Members {
			t.Enumerators = append(t.Enumerators, types.Enumerator{Name: member.Name, Value: member.Value})
		}
		return t
	}
}

func (c *Checker) resolveUnion(n *ast.UnionType, s *scope) *types.Type {
	mistakes := len(c.errors)
	var members []*types.Type
	for _, member := range n.Members {
		if isNil(member) {
			c.fail(member.Pos(), "nil cannot be a member of a union: use an optional type, as in ?(A | B)")
			continue
		}
		mistakes := len(c.errors)
		t := c.resolve(member, s)
		if len(c.errors) == mistakes { // one error is enough
			c.unionMember(member.Pos(), t)
		}
		members = append(members, t)
	}
	if len(c.errors) > mistakes {
		return types.AnyType
	}
	return types.UnionOf(members...)
}

// unionMember verifies that a type can be a member of a union.
func (c *Checker) unionMember(pos token.Position, t *types.Type) {
	c.later(func() { // the type may still be incomplete
		switch t.Kind {
		case types.Any:
			c.fail(pos, "any cannot be a member of a union, because it already includes every value")
		case types.Optional:
			c.fail(pos, "the optional type %v cannot be a member of a union: make the union optional, as in ?(A | B)", t)
		}
	})
}

// isNil reports whether a type is written as nil, which is not the name of a
// type but can appear in the cases of a type switch.
func isNil(t ast.Type) bool {
	named, ok := t.(*ast.NamedType)
	return ok && named.Module == "" && named.Name == "nil"
}

func (c *Checker) resolveInterface(n *ast.InterfaceType, s *scope) *types.Type {
	t := &types.Type{Kind: types.Interface, Methods: make(map[string]*types.Type)}
	add := func(pos token.Position, name string, method *types.Type) {
		if other, exists := t.Methods[name]; exists && !types.Identical(other, method) {
			c.fail(pos, "the method %s is declared twice, with different types", name)
		}
		t.Methods[name] = method
	}
	for _, name := range n.Embedded {
		embedded := c.resolveNamed(name, s)
		c.complete(embedded)
		if embedded.Kind != types.Interface {
			if !isMistake(embedded, name) {
				c.fail(name.Pos(), "%v is not an interface", embedded)
			}
			continue
		}
		for _, method := range slices.Sorted(maps.Keys(embedded.Methods)) {
			add(name.Pos(), method, embedded.Methods[method])
		}
	}
	for _, method := range n.Methods {
		signature := c.signature(method.Signature, nil, s)
		if types.IsMetamethod(method.Name) && !c.metamethodShape(method.Pos(), method.Name, nil, signature) {
			continue
		}
		add(method.Pos(), method.Name, signature)
	}
	return t
}

// isMistake reports whether a name has been resolved to any because of an error,
// which has already been reported.
func isMistake(t *types.Type, name *ast.NamedType) bool {
	return t == types.AnyType && name.Name != "any"
}

func (c *Checker) resolveNamed(n *ast.NamedType, s *scope) *types.Type {
	var sym *symbol
	if n.Module == "" {
		sym = c.find(n.Pos(), n.Name, s)
	} else if imported := c.find(n.Pos(), n.Module, s); imported != nil {
		if imported.kind != moduleSymbol {
			if imported.typ != types.AnyType { // see importModule
				c.fail(n.Pos(), "%s is not a module", n.Module)
			}
			return types.AnyType
		}
		sym = c.findExported(n.Pos(), imported, n.Name)
	}
	if sym == nil {
		return types.AnyType
	}
	if sym.kind != typeSymbol {
		c.fail(n.Pos(), "%s is not a type", n.Name)
		return types.AnyType
	}
	if len(n.Arguments) == 0 {
		return c.typeOf(n.Pos(), n.Name, sym, s)
	}
	var arguments []*types.Type
	for _, argument := range n.Arguments {
		arguments = append(arguments, c.resolve(argument, s))
	}
	if !c.isGenericType(sym) {
		c.fail(n.Pos(), "%s has no type parameters", n.Name)
		return types.AnyType
	}
	return c.instantiateType(n.Pos(), n.Name, sym, arguments, s)
}

// typeOf returns the type that a typeSymbol stands for, when it is used without
// type arguments.
func (c *Checker) typeOf(pos token.Position, name string, sym *symbol, s *scope) *types.Type {
	if sym == c.universe.symbols["channel"] {
		c.fail(pos, "the type of the elements is missing: use channel[T], or channel[any] for values of any type")
		return types.AnyType
	}
	if sym == c.universe.symbols["iter"] {
		c.fail(pos, "the type of the values is missing: use iter[T], or iter[K, V] for an iterator that produces pairs")
		return types.AnyType
	}
	if isConstraint(sym.typ) {
		c.fail(pos, "%s is not a type: it can only be the constraint of a type parameter", name)
		return types.AnyType
	}
	c.resolveAlias(sym, s)
	if sym.generic != nil {
		c.fail(pos, "the type arguments of %s are missing: write them in brackets, as in %s[...]", name, name)
		return types.AnyType
	}
	if sym.typ == nil {
		c.fail(pos, "the type %s is defined in terms of itself", name)
		return types.AnyType
	}
	return sym.typ
}

// resolveAlias examines the declaration of an alias, if it has not been done
// yet. If the alias refers to itself, we will be here again before its type is
// known.
func (c *Checker) resolveAlias(sym *symbol, s *scope) {
	decl := sym.alias
	if decl == nil {
		return
	}
	sym.alias = nil
	// The declaration is in the scope that contains the symbol.
	for s.symbols[decl.Name] != sym {
		s = s.parent
	}
	if len(decl.TypeParameters) == 0 {
		sym.typ = c.resolve(decl.Type, s)
		return
	}
	parameters, inner := c.typeParameters(decl.TypeParameters, s)
	sym.generic = &types.Generic{Name: decl.Name, Parameters: parameters}
	c.constraints(decl.TypeParameters, parameters, inner)
	sym.generic.Type = c.resolve(decl.Type, inner)
}

// functionType returns the type of a function, given the type required by the
// context or nil: see signature.
func (c *Checker) functionType(n *ast.FunctionLit, expected *types.Type, s *scope) *types.Type {
	t := c.signature(n.Signature, expected, s)
	if n.Yields > 0 {
		n.Iterator = c.iteratorType(n, t)
	} else if n.ReturnsValue && len(t.Results) == 0 {
		c.implicitAny(n.Pos(), "the function returns a value, but does not declare its type")
		t.Results = []*types.Type{types.AnyType}
	}
	n.Static = t
	return t
}

// iteratorType returns the type of the iterators created by an iterator function
// of type t, to which it adds the result if it is not declared.
func (c *Checker) iteratorType(n *ast.FunctionLit, t *types.Type) *types.Type {
	dynamic := types.IteratorOf(slices.Repeat([]*types.Type{types.AnyType}, n.Yields)...)
	switch {
	case len(t.Results) == 0:
		c.implicitAny(n.Pos(), "the function produces values with yield, but does not declare its type")
		t.Results = []*types.Type{dynamic}
		return dynamic
	case len(t.Results) == 1 && t.Results[0].Kind == types.Iterator:
		return t.Results[0]
	case n.Signature.Results == nil && len(t.Results) == 1 && t.Results[0].Kind == types.Any:
		return dynamic // the context accepts any result
	}
	if n.Signature.Results != nil {
		if named, ok := n.Signature.Results[0].(*ast.NamedType); ok && isMistake(t.Results[0], named) {
			return dynamic
		}
	}
	found := fmt.Sprintf("%d values", len(t.Results))
	if len(t.Results) == 1 {
		found = t.Results[0].String()
	}
	c.fail(n.Pos(), "a function that contains yield returns an iterator: its result must be iter[T] or iter[K, V], not %s", found)
	return dynamic
}

// signature returns the function type with the given parameters and results. If
// it belongs to a literal used where a function of type expected is required,
// the types that it does not specify are taken from there; otherwise, expected
// is nil.
func (c *Checker) signature(n ast.Signature, expected *types.Type, s *scope) *types.Type {
	t := &types.Type{Kind: types.Function, Variadic: n.Variadic()}
	if expected != nil && (len(expected.Parameters) != len(n.Parameters) || expected.Variadic != t.Variadic) {
		expected = nil
	}
	for i, parameter := range n.Parameters {
		switch {
		case parameter.Type != nil:
			t.Parameters = append(t.Parameters, c.resolve(parameter.Type, s))
		case expected != nil:
			t.Parameters = append(t.Parameters, expected.Parameters[i])
		default:
			c.implicitAny(parameter.Pos(), "the parameter %s has no type", parameter.Name)
			t.Parameters = append(t.Parameters, types.AnyType)
		}
	}
	for _, result := range n.Results {
		t.Results = append(t.Results, c.resolve(result, s))
	}
	if n.Results == nil && expected != nil {
		t.Results = expected.Results
	}
	return t
}

func (c *Checker) declareMethod(n *ast.MethodDecl, s *scope) {
	receiver, s := c.receiver(n, s)
	n.Static = receiver
	t := c.functionType(n.Function, metamethodType(n.Name, receiver), s)
	body := c.functionScope(n.Function, t, s)
	c.declareVariable(&ast.Ident{At: n.Receiver.At, Name: n.Receiver.Name}, receiver, body)
	c.checkBody(n.Function, body)

	switch {
	case isMistake(receiver, n.Receiver.Type.(*ast.NamedType)):
		return
	case !c.module.declared[receiver]:
		c.fail(n.Receiver.Pos(), "methods can only be declared for the types of this module, not for %v", receiver)
		return
	case receiver.Kind == types.Interface || receiver.Kind == types.Optional || receiver.Kind == types.Any:
		c.fail(n.Receiver.Pos(), "methods cannot be declared for %v", receiver)
		return
	}
	if _, exists := receiver.Methods[n.Name]; exists && !c.module.scope.redeclarable {
		c.fail(n.Pos(), "the type %v already has a method %s", receiver, n.Name)
		return
	}
	if types.IsMetamethod(n.Name) && !c.metamethod(n, receiver, t) {
		return
	}
	for _, field := range receiver.Fields {
		if field.Name == n.Name {
			c.fail(n.Pos(), "the type %v already has a field %s", receiver, n.Name)
			return
		}
	}
	receiver.Methods[n.Name] = t
}

// receiver returns the receiver type of a method, and the scope for the method.
// If the type is generic, the scope contains its type parameters.
func (c *Checker) receiver(n *ast.MethodDecl, s *scope) (*types.Type, *scope) {
	named := n.Receiver.Type.(*ast.NamedType)
	sym := s.lookup(named.Name)
	if named.Module != "" || sym == nil || sym.kind != typeSymbol || sym.generic == nil || sym.typ == nil {
		return c.resolve(named, s), s
	}
	parameters := sym.generic.Parameters
	inner := newScope(s)
	valid := len(named.Arguments) == len(parameters)
	for i, parameter := range parameters {
		if valid {
			argument, isName := named.Arguments[i].(*ast.NamedType)
			valid = isName && argument.Module == "" && argument.Name == parameter.Name
		}
		c.declare(named.Pos(), parameter.Name, &symbol{kind: typeSymbol, typ: parameter}, inner)
	}
	if !valid {
		c.fail(named.Pos(), "the receiver must have the same type parameters as in the declaration of the type: %v", sym.typ)
	}
	return sym.typ, inner
}
