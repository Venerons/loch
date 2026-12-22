package types

import (
	"slices"
)

// Generic is a declaration with type parameters: a type, an alias or a function.
//
// There is only one copy of its definition, written in terms of the parameters,
// which are types of kind Parameter. Giving a type to each parameter results in
// an Instance, which knows how to replace the parameters: see Instance.Actual.
type Generic struct {
	Name       string
	Parameters []*Type
	// Type is the declared type, the type that an alias stands for, or the type
	// of the function.
	Type *Type

	isType  bool // it declares a new type
	defined bool // for a new type: see Define
	// instances contains the instances created so far, by the text of their
	// arguments. Different types can have the same text, hence the lists.
	instances map[string][]*Instance
}

// Instance is a generic type or function with the types given to its parameters.
// Two instances with the same arguments are the same object, so that types can
// still be compared by comparing pointers.
type Instance struct {
	Generic   *Generic
	Arguments []*Type
	Type      *Type // the type of the generic, with the arguments

	// These contain the results of Actual and ActualInstance.
	types     map[*Type]*Type
	instances map[*Instance]*Instance
}

// The predeclared constraints. They are not types: they can only be used as the
// constraint of a type parameter.
var (
	Comparable = &Type{Kind: Constraint, Name: "comparable"}
	Hashable   = &Type{Kind: Constraint, Name: "hashable"}
	Ordered    = &Type{Kind: Constraint, Name: "ordered"}
	Number     = &Type{Kind: Constraint, Name: "number"}
)

// NewGenericType creates the generic declaration of a new type. The type is its
// own instance in which each parameter stands for itself: this is what
// Stack[T] means inside the declaration of Stack. It must then be completed: see
// Define.
func NewGenericType(name string, parameters []*Type) *Generic {
	g := &Generic{Name: name, Parameters: parameters, isType: true}
	g.Type = g.Instantiate(parameters).Type
	return g
}

// Instantiate returns the instance with the given arguments, one for each
// parameter.
func (g *Generic) Instantiate(arguments []*Type) *Instance {
	text := join(arguments)
	for _, instance := range g.instances[text] {
		if slices.EqualFunc(instance.Arguments, arguments, Identical) {
			return instance
		}
	}
	instance := &Instance{
		Generic: g, Arguments: arguments,
		types: make(map[*Type]*Type), instances: make(map[*Instance]*Instance),
	}
	if g.instances == nil {
		g.instances = make(map[string][]*Instance)
	}
	g.instances[text] = append(g.instances[text], instance)
	if !g.isType {
		instance.Type = instance.Actual(g.Type)
		return instance
	}
	instance.Type = &Type{Name: g.Name + "[" + text + "]", Instance: instance}
	if g.defined {
		instance.define()
	}
	return instance
}

// Define must be called when the structure of a new type is known. The instances
// created before, by types that refer to each other, are completed. It returns
// false if this is not possible, because the instances would never end.
func (g *Generic) Define() bool {
	if g.growsForever() {
		return false
	}
	g.defined = true
	var created []*Instance
	for _, list := range g.instances {
		created = append(created, list...)
	}
	for _, instance := range created {
		instance.define()
	}
	return true
}

// define gives to an instance of a new type the structure of the generic type,
// with the arguments. The methods are not included: see Type.method.
func (i *Instance) define() {
	if source := i.Generic.Type; i.Type != source {
		name := i.Type.Name
		*i.Type, _ = source.replaceParts(i.Actual)
		i.Type.Name, i.Type.Instance = name, i
	}
}

// Actual returns a type in which the parameters of the generic have been
// replaced by the arguments. If there are none, it is the same type.
func (i *Instance) Actual(t *Type) *Type {
	if t == nil {
		return nil
	}
	actual, ok := i.types[t]
	if !ok {
		actual = i.replace(t)
		i.types[t] = actual
	}
	return actual
}

func (i *Instance) replace(t *Type) *Type {
	switch {
	case t.Kind == Parameter:
		if index := slices.Index(i.Generic.Parameters, t); index >= 0 {
			return i.Arguments[index]
		}
		return t
	case t.Instance != nil:
		return i.ActualInstance(t.Instance).Type
	case t.Name != "":
		return t // a declared type cannot mention the parameters
	}
	result, changed := t.replaceParts(i.Actual)
	switch {
	case !changed:
		return t
	case t.Kind == Optional:
		return OptionalOf(result.Element) // ?T is T, if the argument is optional
	case t.Kind == Union:
		return unionOfArguments(result.Members)
	}
	return &result
}

// ActualInstance is like Actual, for the arguments of another instance.
func (i *Instance) ActualInstance(other *Instance) *Instance {
	actual, ok := i.instances[other]
	if !ok {
		var arguments []*Type
		for _, argument := range other.Arguments {
			arguments = append(arguments, i.Actual(argument))
		}
		actual = other.Generic.Instantiate(arguments)
		i.instances[other] = actual
	}
	return actual
}

// unionOfArguments returns the union of the actual types of the members of a
// union. A program cannot write a union with any or with an optional type, but
// they can take the place of T in T | string.
func unionOfArguments(members []*Type) *Type {
	null := false
	var list []*Type
	for _, member := range members {
		if member.Kind == Any {
			return member
		}
		if member.Kind == Optional {
			null = true
			member = member.Element
		}
		list = append(list, member)
	}
	union := UnionOf(list...)
	if null {
		return OptionalOf(union)
	}
	return union
}

// replaceParts returns a copy of a type in which the types it is made of have
// been replaced by the results of a function, and tells whether any of them is
// different.
func (t *Type) replaceParts(replacement func(*Type) *Type) (result Type, changed bool) {
	replace := func(part *Type) *Type {
		if part == nil {
			return nil
		}
		other := replacement(part)
		changed = changed || other != part
		return other
	}
	replaceAll := func(list []*Type) []*Type {
		var others []*Type
		for _, part := range list {
			others = append(others, replace(part))
		}
		return others
	}

	result = *t
	result.builtin = nil
	result.Key, result.Element = replace(t.Key), replace(t.Element)
	result.Members = replaceAll(t.Members)
	result.Parameters, result.Results = replaceAll(t.Parameters), replaceAll(t.Results)
	result.Fields = slices.Clone(t.Fields)
	for i := range result.Fields {
		result.Fields[i].Type = replace(result.Fields[i].Type)
	}
	result.Methods = nil
	if t.Kind == Interface {
		result.Methods = make(map[string]*Type)
		for name, method := range t.Methods {
			result.Methods[name] = replace(method)
		}
	}
	return result, changed
}

// HasParameters reports whether a type mentions type parameters in its
// structure.
func (t *Type) HasParameters() bool {
	if t.Kind == Parameter {
		return true
	}
	if t.Instance != nil {
		return slices.ContainsFunc(t.Instance.Arguments, (*Type).HasParameters)
	}
	return t.structureHasParameters()
}

// structureHasParameters is like HasParameters, but for a new type it considers
// its definition: declared types should not mention any parameter.
func (t *Type) structureHasParameters() bool {
	found := false
	t.replaceParts(func(part *Type) *Type {
		found = found || part.Kind == Parameter || (part.Name == "" || part.Instance != nil) && part.HasParameters()
		return part
	})
	return found
}

// growsForever reports whether completing the instances of a new type would
// never end, as with
//
//	type Node[T any] struct { next ?Node[[]T] }
//
// where Node[int] requires Node[[]int], which requires Node[[][]int], and so on.
//
// Consider which parameters end up in which others: here, T is used to form the
// argument of T itself. Following these links from a generic type to the next,
// if we can return to the same parameter, and at least one of the steps has made
// the type larger, then the process never ends.
func (g *Generic) growsForever() bool {
	type link struct {
		from, to *Type
		grows    bool
	}
	var links []link
	visited := map[*Generic]bool{g: true}
	queue := []*Generic{g}

	// visit examines a type used in the definition of a generic type.
	var visit func(t *Type) *Type
	visit = func(t *Type) *Type {
		if t.Instance == nil {
			if t.Name == "" {
				t.replaceParts(visit)
			}
			return t
		}
		other := t.Instance.Generic
		if !visited[other] {
			visited[other] = true
			queue = append(queue, other)
		}
		for i, argument := range t.Instance.Arguments {
			for _, parameter := range argument.Mentioned() {
				links = append(links, link{parameter, other.Parameters[i], argument != parameter})
			}
			visit(argument)
		}
		return t
	}
	for len(queue) > 0 {
		definition := queue[0].Type
		queue = queue[1:]
		definition.replaceParts(visit)
	}

	reaches := func(from, to *Type) bool {
		reached := []*Type{from}
		for i := 0; i < len(reached); i++ {
			for _, l := range links {
				if l.from == reached[i] && !slices.Contains(reached, l.to) {
					reached = append(reached, l.to)
				}
			}
		}
		return slices.Contains(reached, to)
	}
	return slices.ContainsFunc(links, func(l link) bool { return l.grows && reaches(l.to, l.from) })
}

// Mentioned returns the type parameters that appear in a type, once for each time
// they do.
func (t *Type) Mentioned() []*Type {
	var list []*Type
	var visit func(t *Type) *Type
	visit = func(t *Type) *Type {
		switch {
		case t.Kind == Parameter:
			list = append(list, t)
		case t.Instance != nil:
			for _, argument := range t.Instance.Arguments {
				visit(argument)
			}
		case t.Name == "":
			t.replaceParts(visit)
		}
		return t
	}
	visit(t)
	return list
}

// Variants returns the types that a type parameter can stand for, or nil if they
// cannot be listed. For the constraint number, the types declared from the
// predeclared ones are not included, but they allow the same operations.
func (t *Type) Variants() []*Type {
	switch {
	case t.Kind != Parameter:
		return nil
	case t.Constraint.Kind == Union:
		return t.Constraint.Members
	case t.Constraint == Number:
		return []*Type{IntType, FloatType, ByteType}
	}
	return nil
}

// everyVariant reports whether a type parameter can only stand for types that
// satisfy a condition.
func (t *Type) everyVariant(condition func(*Type) bool) bool {
	variants := t.Variants()
	return variants != nil && !slices.ContainsFunc(variants, func(v *Type) bool { return !condition(v) })
}

// Satisfies reports whether a type can be given to a parameter with the given
// constraint. The type any always can: the operations on its values are checked
// at run time.
func (t *Type) Satisfies(constraint *Type) bool {
	switch {
	case t.Kind == Any || constraint.Kind == Any:
		return true
	case constraint == Comparable:
		return t.IsComparable()
	case constraint == Hashable:
		return t.CanBeKey()
	case constraint == Ordered:
		return t.IsOrdered()
	case constraint == Number:
		return t.IsNumeric()
	case constraint.Kind == Interface:
		return t.Kind != Optional && Assignable(t, constraint)
	case constraint.Kind == Union && t.Kind == Parameter:
		return t.Constraint.Kind == Union && t.everyVariant(func(v *Type) bool { return contains(constraint.Members, v) })
	case constraint.Kind == Union:
		return contains(constraint.Members, t)
	}
	return false
}
