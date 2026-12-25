package interp

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

// cliFunctions returns the functions of std/cli. They are declared, and
// described, in the file cli.loch of the package stdlib.
//
// The description of a program is first copied from the Loch structs to the Go
// ones below, and verified entirely: in this way a mistake is found the first
// time that the program is executed, whatever its arguments are.
func (in *Interpreter) cliFunctions() map[string]nativeFunction {
	return map[string]nativeFunction{
		"read": func(pos token.Position, arguments []Value) []Value {
			resultType := in.resultType()
			d := cliDescription{in: in, pos: pos, parseDate: arguments[2]}
			program := d.command(arguments[0], nil)

			r := cliReader{in: in, pos: pos, parseDate: arguments[2], command: program}
			run, args, mistake := r.read(stringsOf(arguments[1]))
			fields := make([]Value, len(resultType.Fields))
			set := func(name string, value Value) { fields[fieldIndex(resultType, name)] = value }
			set("name", stringValue(r.command.path()))
			set("help", stringValue(in.cliHelp(pos, r.command)))
			set("run", run)
			set("args", mapValue(types.ObjectType, args))
			if mistake != nil {
				set("mistake", stringValue(mistake.Error()))
			}
			return []Value{structValue(resultType, fields)}
		},
	}
}

// cliCommand is a Command of std/cli.
type cliCommand struct {
	parent *cliCommand // the command that contains it, or nil for the program

	name, summary, description string
	aliases                    []string
	arguments                  []*cliParameter
	options                    []*cliParameter
	commands                   []*cliCommand
	run                        Value // a function or nil
}

// cliParameter is an Argument or an Option of std/cli, which have much in common.
type cliParameter struct {
	name     string
	short    string // only for options; it can be empty
	isOption bool
	kind     cliType
	required bool
	repeated bool  // only for arguments
	standard Value // the field default; nil if there is none
	summary  string
}

// cliType is the type of an argument or option. The values, except the first, are
// those of the enum Type of std/cli.
type cliType int

const (
	cliFlag cliType = iota - 1
	cliString
	cliInt
	cliFloat
	cliDate
)

// key returns the name of the entry with the value of the parameter: that of
// --dry-run is dry_run, which can be used as in args.dry_run.
func (p *cliParameter) key() string { return strings.ReplaceAll(p.name, "-", "_") }

// String returns the name of the parameter as the instructions show it.
func (p *cliParameter) String() string {
	if p.isOption {
		return "--" + p.name
	}
	return strings.ToUpper(p.name)
}

// path returns the name of the command after those that contain it, such as
// "todo add".
func (c *cliCommand) path() string {
	if c.parent == nil {
		return c.name
	}
	return c.parent.path() + " " + c.name
}

// inherited returns the options of the commands that contain c, which it accepts
// too.
func (c *cliCommand) inherited() []*cliParameter {
	if c.parent == nil {
		return nil
	}
	return slices.Concat(c.parent.inherited(), c.parent.options)
}

// cliTypeOf returns the Loch type of the values of a cliType. That of the dates is
// declared by std/time, and is the result of its function parse_date.
func cliTypeOf(t cliType, parseDate Value) *types.Type {
	switch t {
	case cliFlag:
		return types.BoolType
	case cliInt:
		return types.IntType
	case cliFloat:
		return types.FloatType
	case cliDate:
		return parseDate.typ.Results[0]
	}
	return types.StringType
}

// cliDescription reads and verifies the description of a program.
type cliDescription struct {
	in        *Interpreter
	pos       token.Position
	parseDate Value

	reading []*Struct // the commands that contain the one being read
}

func (d *cliDescription) fail(format string, arguments ...any) {
	throw(d.pos, types.ArgumentError, format, arguments...)
}

// fieldOf returns the value of a field of a struct.
func fieldOf(v Value, name string) Value {
	return v.asStruct().fields[fieldIndex(v.typ, name)]
}

// The following functions also accept nil, for the fields that can be omitted.

func stringOf(v Value) string {
	if v.isNil() {
		return ""
	}
	return v.asString()
}

func listOf(v Value) []Value {
	if v.isNil() {
		return nil
	}
	return v.asArray().elements
}

func stringsOf(v Value) []string {
	var list []string
	for _, element := range listOf(v) {
		list = append(list, element.asString())
	}
	return list
}

func (d *cliDescription) command(v Value, parent *cliCommand) *cliCommand {
	c := &cliCommand{
		parent:      parent,
		name:        fieldOf(v, "name").asString(),
		aliases:     stringsOf(fieldOf(v, "aliases")),
		summary:     fieldOf(v, "summary").asString(),
		description: stringOf(fieldOf(v, "description")),
		run:         fieldOf(v, "run"),
	}
	if slices.Contains(d.reading, v.asStruct()) {
		d.fail("the command %s contains itself", c.name)
	}
	d.reading = append(d.reading, v.asStruct())
	defer func() { d.reading = d.reading[:len(d.reading)-1] }()

	for _, argument := range listOf(fieldOf(v, "arguments")) {
		c.arguments = append(c.arguments, d.argument(argument))
	}
	for _, option := range listOf(fieldOf(v, "options")) {
		c.options = append(c.options, d.option(option))
	}
	d.checkParameters(c)

	names := make(map[string]bool)
	for _, command := range listOf(fieldOf(v, "commands")) {
		child := d.command(command, c)
		for _, name := range append([]string{child.name}, child.aliases...) {
			d.checkName(name)
			if names[name] {
				d.fail("%s has two commands with the name %s", c.path(), name)
			}
			names[name] = true
		}
		c.commands = append(c.commands, child)
	}
	switch {
	case len(c.commands) > 0 && len(c.arguments) > 0:
		d.fail("%s cannot have both arguments and commands", c.path())
	case len(c.commands) == 0 && c.run.isNil():
		d.fail("%s must have a function to run, or some commands", c.path())
	}
	return c
}

func (d *cliDescription) argument(v Value) *cliParameter {
	p := &cliParameter{
		name:     fieldOf(v, "name").asString(),
		repeated: fieldOf(v, "repeated").asBool(), // false for nil
		standard: fieldOf(v, "default"),
		summary:  stringOf(fieldOf(v, "summary")),
	}
	if t := fieldOf(v, "type"); !t.isNil() {
		p.kind = cliType(t.asInt())
	}
	p.required = !fieldOf(v, "optional").asBool() && p.standard.isNil()
	d.checkName(p.name)
	if p.repeated && !p.standard.isNil() {
		d.fail("the argument %v can be repeated, so it cannot have a default value", p)
	}
	d.checkDefault(p)
	return p
}

func (d *cliDescription) option(v Value) *cliParameter {
	p := &cliParameter{
		name:     fieldOf(v, "long").asString(),
		short:    stringOf(fieldOf(v, "short")),
		isOption: true,
		kind:     cliFlag,
		required: fieldOf(v, "required").asBool(),
		standard: fieldOf(v, "default"),
		summary:  fieldOf(v, "summary").asString(),
	}
	if t := fieldOf(v, "type"); !t.isNil() {
		p.kind = cliType(t.asInt())
	}
	d.checkName(p.name)
	if !fieldOf(v, "short").isNil() && !shortPattern.MatchString(p.short) {
		d.fail("the short name of %v must be a letter, not %q", p, p.short)
	}
	switch {
	case p.kind == cliFlag && (p.required || !p.standard.isNil()):
		d.fail("%v has no type, so it is a flag: it cannot be required or have a default value", p)
	case p.required && !p.standard.isNil():
		d.fail("%v is required, so its default value would never be used", p)
	}
	d.checkDefault(p)
	return p
}

var (
	namePattern  = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*$`)
	shortPattern = regexp.MustCompile(`^[A-Za-z]$`)
)

func (d *cliDescription) checkName(name string) {
	if !namePattern.MatchString(name) {
		d.fail("%q cannot be a name: it must begin with a letter, followed by letters, digits, - and _", name)
	}
}

// checkDefault verifies the type of a default value, converting it if necessary:
// that of a float can be written as 1.
func (d *cliDescription) checkDefault(p *cliParameter) {
	if p.standard.isNil() {
		return
	}
	t := cliTypeOf(p.kind, d.parseDate)
	value, ok := conform(p.standard, t)
	if !ok {
		d.fail("the default value of %v must be of type %v, not %s", p, t, p.standard.typeName())
	}
	p.standard = value
}

// checkParameters verifies the arguments and options of a command together with
// those that it inherits, because all their values are in the same object.
func (d *cliDescription) checkParameters(c *cliCommand) {
	for i, argument := range c.arguments {
		if i == 0 {
			continue
		}
		previous := c.arguments[i-1]
		if previous.repeated {
			d.fail("%s: no argument can follow %v, which can be repeated", c.path(), previous)
		}
		if argument.required && !previous.required {
			d.fail("%s: the argument %v must be optional, because %v is", c.path(), argument, previous)
		}
	}
	used := map[string]bool{"help": true}
	usedShort := map[string]bool{"h": true}
	for _, p := range slices.Concat(c.inherited(), c.options, c.arguments) {
		if used[p.key()] {
			d.fail("%s: the name of %v is already used", c.path(), p)
		}
		if p.short != "" && usedShort[p.short] {
			d.fail("%s: the short name of %v, -%s, is already used", c.path(), p, p.short)
		}
		used[p.key()], usedShort[p.short] = true, true
	}
}

// cliReader reads the arguments given to a program.
type cliReader struct {
	in        *Interpreter
	pos       token.Position
	parseDate Value

	command *cliCommand             // the last one found so far
	values  map[*cliParameter]Value // of the options found so far
}

// read returns the function to execute, which is nil if the user asked for the
// instructions, and the object to give it. The error is a mistake of the user.
func (r *cliReader) read(args []string) (run Value, object *Map, mistake error) {
	object = newMap()
	r.values = make(map[*cliParameter]Value)
	var words []string // the values of the arguments
	onlyWords := false // after --
	for len(args) > 0 {
		word := args[0]
		args = args[1:]
		switch {
		case !onlyWords && word == "--":
			onlyWords = true
		case !onlyWords && isOption(word):
			rest, help, err := r.options(word, args)
			if err != nil || help {
				return nilValue, object, err
			}
			args = rest
		case len(r.command.commands) > 0:
			index := slices.IndexFunc(r.command.commands, func(c *cliCommand) bool {
				return c.name == word || slices.Contains(c.aliases, word)
			})
			if index < 0 {
				return nilValue, object, fmt.Errorf("unknown command %s", word)
			}
			r.command = r.command.commands[index]
		default:
			words = append(words, word)
		}
	}
	if r.command.run.isNil() {
		return nilValue, object, fmt.Errorf("no command given")
	}
	if err := r.arguments(words, object); err != nil {
		return nilValue, object, err
	}
	for _, option := range slices.Concat(r.command.options, r.command.inherited()) {
		value, found := r.values[option]
		switch {
		case found:
		case option.required:
			return nilValue, object, fmt.Errorf("%v is required", option)
		case option.kind == cliFlag:
			value = boolValue(false)
		default:
			value = option.standard
		}
		object.set(stringValue(option.key()), value)
	}
	return r.command.run, object, nil
}

// isOption reports whether a word is one or more options. Negative numbers are
// not.
func isOption(word string) bool {
	return len(word) > 1 && word[0] == '-' && !strings.Contains("0123456789.", word[1:2])
}

// options reads a word with an option, such as --due=2027-01-31, or with several
// short ones, such as -nv. The value of the last one can be in the next word. It
// returns the words that remain, and whether one of the options is --help.
func (r *cliReader) options(word string, next []string) (rest []string, help bool, err error) {
	word, value, hasValue := strings.Cut(word, "=")
	names := []string{word}
	if !strings.HasPrefix(word, "--") {
		names = nil
		for _, letter := range word[1:] {
			names = append(names, "-"+string(letter))
		}
	}
	for i, name := range names {
		if name == "--help" || name == "-h" {
			return next, true, nil
		}
		option := r.find(name)
		isLast := i == len(names)-1
		switch {
		case option == nil:
			return nil, false, fmt.Errorf("unknown option %s", name)
		case !r.values[option].isNil():
			return nil, false, fmt.Errorf("%v is given twice", option)
		case option.kind == cliFlag:
			if hasValue && isLast {
				return nil, false, fmt.Errorf("%s does not accept a value", name)
			}
			r.values[option] = boolValue(true)
			continue
		case !isLast:
			return nil, false, fmt.Errorf("%s requires a value, so it must be the last one in %s", name, word)
		case !hasValue:
			if len(next) == 0 || isOption(next[0]) {
				return nil, false, fmt.Errorf("%s requires a value: %s", name, option.placeholder())
			}
			value, next = next[0], next[1:]
		}
		if r.values[option], err = r.convert(option, value); err != nil {
			return nil, false, err
		}
	}
	return next, false, nil
}

// find returns the option with the given name, such as --due or -d, among those
// that the current command accepts, or nil.
func (r *cliReader) find(name string) *cliParameter {
	for _, option := range slices.Concat(r.command.options, r.command.inherited()) {
		if name == "--"+option.name || option.short != "" && name == "-"+option.short {
			return option
		}
	}
	return nil
}

// arguments gives some words to the arguments of the command.
func (r *cliReader) arguments(words []string, object *Map) error {
	for _, argument := range r.command.arguments {
		if len(words) == 0 && argument.required {
			return fmt.Errorf("the argument %v is missing", argument)
		}
		value := argument.standard
		if argument.repeated {
			var elements []Value
			for _, word := range words {
				element, err := r.convert(argument, word)
				if err != nil {
					return err
				}
				elements = append(elements, element)
			}
			value = arrayValue(types.ArrayOf(cliTypeOf(argument.kind, r.parseDate)), elements)
			words = nil
		} else if len(words) > 0 {
			var err error
			if value, err = r.convert(argument, words[0]); err != nil {
				return err
			}
			words = words[1:]
		}
		object.set(stringValue(argument.key()), value)
	}
	if len(words) > 0 {
		return fmt.Errorf("unexpected argument %s", words[0])
	}
	return nil
}

// convert converts the value of an argument or option to its type, like the
// conversions of Loch and the function parse_date.
func (r *cliReader) convert(p *cliParameter, text string) (value Value, err error) {
	thrown := r.in.attempt(func() {
		if p.kind == cliDate {
			value = r.in.callback(r.pos, r.parseDate, stringValue(text))
		} else {
			value = convert(r.pos, stringValue(text), cliTypeOf(p.kind, r.parseDate))
		}
	})
	if thrown != nil {
		return nilValue, fmt.Errorf("%v: %s", p, r.in.errorMessage(r.pos, thrown.value))
	}
	return value, nil
}

// placeholder describes the values of an option in the instructions.
func (p *cliParameter) placeholder() string {
	switch p.kind {
	case cliFlag:
		return ""
	case cliInt, cliFloat:
		return "NUMBER"
	case cliDate:
		return "YYYY-MM-DD"
	}
	return "TEXT"
}

// usage describes how to write an argument or option, as in the first line of the
// instructions.
func (p *cliParameter) usage() string {
	if p.isOption {
		return strings.TrimRight(p.String()+" "+p.placeholder(), " ")
	}
	name := p.String()
	if p.repeated {
		name += "..."
	}
	if !p.required {
		name = "[" + name + "]"
	}
	return name
}

// cliHelp returns the instructions of a command.
func (in *Interpreter) cliHelp(pos token.Position, c *cliCommand) string {
	usage := []string{c.path()}
	var commands, arguments [][2]string // the lines of each list: a name and its description
	switch {
	case len(c.commands) == 0:
	case c.run.isNil():
		usage = append(usage, "COMMAND")
	default:
		usage = append(usage, "[COMMAND]")
	}
	for _, command := range c.commands {
		commands = append(commands, [2]string{command.name, command.summary})
	}
	for _, argument := range c.arguments {
		usage = append(usage, argument.usage())
		if summary := in.cliSummary(pos, argument); summary != "" {
			arguments = append(arguments, [2]string{argument.usage(), summary})
		}
	}
	describe := func(options []*cliParameter) (lines [][2]string) {
		for _, option := range options {
			short := "    "
			if option.short != "" {
				short = "-" + option.short + ", "
			}
			lines = append(lines, [2]string{short + option.usage(), in.cliSummary(pos, option)})
			if option.required {
				usage = append(usage, option.usage())
			}
		}
		return lines
	}
	options, common := describe(c.options), describe(c.inherited())
	options = append(options, [2]string{"-h, --help", "show these instructions"})

	var text strings.Builder
	if c.description != "" {
		text.WriteString(c.description)
	} else {
		text.WriteString(c.summary)
	}
	fmt.Fprintf(&text, "\n\nUsage: %s [OPTIONS]", strings.Join(usage, " "))
	if len(c.aliases) > 0 {
		fmt.Fprintf(&text, "\nAliases: %s", strings.Join(c.aliases, ", "))
	}
	writeCliList(&text, "Commands", commands)
	writeCliList(&text, "Arguments", arguments)
	writeCliList(&text, "Options", options)
	writeCliList(&text, "Common options", common)
	return text.String()
}

// cliSummary returns the description of an argument or option, including what the
// program does if it is not given.
func (in *Interpreter) cliSummary(pos token.Position, p *cliParameter) string {
	summary := p.summary
	switch {
	case p.isOption && p.required:
		summary += " (required)"
	case !p.standard.isNil():
		summary += " (default: " + in.toString(pos, p.standard) + ")"
	}
	return strings.TrimLeft(summary, " ")
}

// writeCliList writes a list with the descriptions in a column, unless it is empty.
func writeCliList(text *strings.Builder, title string, lines [][2]string) {
	if len(lines) == 0 {
		return
	}
	width := 0
	for _, line := range lines {
		width = max(width, utf8.RuneCountInString(line[0]))
	}
	fmt.Fprintf(text, "\n\n%s:", title)
	for _, line := range lines {
		// The width of %-*s is a number of characters, not of bytes.
		fmt.Fprintf(text, "\n%s", strings.TrimRight(fmt.Sprintf("  %-*s   %s", width, line[0], line[1]), " "))
	}
}
