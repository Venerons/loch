package interp

import (
	"io"
	"strings"

	"github.com/venerons/loch/internal/token"
)

// newUniverse creates the scope of the predeclared names, which encloses the
// scopes of all modules.
func (in *Interpreter) newUniverse() *scope {
	universe := newScope(nil)
	constant := func(name string, value Value) {
		universe.declare(name, variable{value: value, constant: true})
	}
	constant("nil", nilValue)
	constant("true", boolValue(true))
	constant("false", boolValue(false))

	// printer creates a function that prints its arguments followed by end.
	printer := func(name, end string) {
		constant(name, functionValue(&Function{
			name:       name,
			parameters: 1,
			variadic:   true,
			native: func(_ token.Position, arguments []Value) []Value {
				var words []string
				for _, argument := range arguments {
					words = append(words, toString(argument))
				}
				io.WriteString(in.output, strings.Join(words, " ")+end)
				return nil
			},
		}))
	}
	printer("print", "")
	printer("println", "\n")
	return universe
}
