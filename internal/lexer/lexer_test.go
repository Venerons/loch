package lexer

import (
	"slices"
	"strings"
	"testing"

	"github.com/venerons/loch/internal/token"
)

// describe writes tokens in a compact form: the text of identifiers and
// numbers, 'quoted' strings, and the symbol of everything else. Semicolons
// inserted automatically are written as "\n".
func describe(tokens []token.Token) string {
	var words []string
	for _, t := range tokens {
		switch t.Kind {
		case token.EOF:
			continue
		case token.Ident, token.Int, token.Float:
			words = append(words, t.Text)
		case token.String:
			words = append(words, "'"+t.Text+"'")
		case token.StringHead:
			words = append(words, "'"+t.Text+"${")
		case token.StringMiddle:
			words = append(words, "}"+t.Text+"${")
		case token.StringTail:
			words = append(words, "}"+t.Text+"'")
		case token.Semicolon:
			if t.Text == "\n" {
				words = append(words, `\n`)
			} else {
				words = append(words, ";")
			}
		default:
			words = append(words, t.Kind.String())
		}
	}
	return strings.Join(words, " ")
}

func TestTokenize(t *testing.T) {
	tests := []struct{ name, source, want string }{
		{"empty", "", ""},
		{"byte order mark", "\uFEFFx", `x \n`},
		{"identifiers", "a _x9 αβ breaker", `a _x9 αβ breaker \n`},
		{"longest operator", "a<<=b..<c...d??e?f", `a <<= b ..< c ... d ?? e ? f \n`},
		{"no arrow operator", "a<-b", `a < - b \n`},

		{"semicolon after value", "x\n1\n)\n}\nreturn\n", `x \n 1 \n ) \n } \n return \n`},
		{"no semicolon after operator", "a +\n b\n", `a + b \n`},
		{"no semicolon on empty lines", "\n\nx\n\n\n", `x \n`},
		{"explicit semicolon", "x; y", `x ; y \n`},
		{"selector in the next line", "x\n  .y()\n.z\n", `x . y ( ) . z \n`},
		{"optional selector", "x?.y ?? z?.[0]", `x ?. y ?? z ?. [ 0 ] \n`},
		{"optional selector in the next line", "x\n  ?.y\n// c\n?.[0]\n?.if", `x ?. y ?. [ 0 ] ?. if \n`},
		{"selector after comments", "x // c\n\n// d\n/* e\n*/ .y", `x . y \n`},
		{"type assertion in the next line", "x\n.(int)", `x . ( int ) \n`},
		{"keyword in the next line", "x\n.type", `x . type \n`},
		{"selector after a semicolon", "x;\n.y", `x ; . y \n`},
		{"number in the next line", "x\n.5", `x \n .5 \n`},
		{"range in the next line", "x\n..y", `x \n .. y \n`},
		{"import in the next line", "\"a\"\n. \"b\"", `'a' \n . 'b' \n`},
		{"space after the period", "x\n. /* c */\ny", `x . y \n`},
		{"comment before newline", "x // c\ny", `x \n y \n`},
		{"comment over lines", "x /* a\nb */ y", `x \n y \n`},
		{"comment on one line", "x /* a */ y", `x y \n`},
		{"nested comment", "/* a /* b */ c */ x", `x \n`},

		{"integers", "42 1_000 0b1010 0o600 0xBad_Face 0x_f 0", `42 1_000 0b1010 0o600 0xBad_Face 0x_f 0 \n`},
		{"floats", "0. 72.40 6.67e-11 1E6 .25 1_000.5", `0. 72.40 6.67e-11 1E6 .25 1_000.5 \n`},
		{"range is not a float", "0..10 1..<n", `0 .. 10 1 ..< n \n`},

		{"escapes", `"a\tb\"\\\$\x41\u65e5\U00008a9e"`, "'a\tb\"\\$A日語'" + ` \n`},
		{"single byte escape", `"\xff"`, "'\xff'" + ` \n`},
		{"raw string", "`a\\n\r\nb`", "'a\\n\nb'" + ` \n`},
		{"dollar alone", `"$5 $"`, `'$5 $' \n`},

		{"interpolation", `"a ${x} b ${y} c"`, `'a ${ x } b ${ y } c' \n`},
		{"interpolation without text", `"${x}"`, `'${ x }' \n`},
		{"braces in interpolation", `"${ {a: 1} }"`, `'${ { a : 1 } }' \n`},
		{"nested interpolation", `"${f("<${x}>")}!"`, `'${ f ( '<${ x }>' ) }!' \n`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			tokens, err := Tokenize("test.loch", test.source)
			if err != nil {
				t.Fatal(err)
			}
			if got := describe(tokens); got != test.want {
				t.Errorf("got  %s\nwant %s", got, test.want)
			}
		})
	}
}

func TestErrors(t *testing.T) {
	tests := []struct{ source, want string }{
		{"x\n  @", "test.loch:2:3: unexpected character '@'"},
		{"0600", "1:1: invalid number 0600"},
		{"42_", "1:4: _ must separate successive digits"},
		{"1__0", "1:3: _ must separate successive digits"},
		{"0b12", "1:4: invalid digit '2' in binary literal"},
		{"0x", "hexadecimal literal has no digits"},
		{"1e", "exponent has no digits"},
		{`"abc`, "1:1: string not closed"},
		{"\"abc\n\"", "1:1: string not closed"},
		{"`abc", "string not closed"},
		{"/* /* */", "1:1: comment not closed"},
		{`"é\q"`, "1:3: unknown escape sequence"},
		{`"\x4"`, `escape sequence \x needs 2 hexadecimal digits`},
		{`"\ud800"`, "invalid Unicode code point U+D800"},
		{`"\UFFFFFFFF"`, "invalid Unicode code point"},
		{"\"${x\n}\"", "newline in string interpolation"},
		{"\"${1 +\n2}\"", "newline in string interpolation"},
		{`"${1 +`, "string interpolation not closed"},
		{"a \xff", "invalid UTF-8"},
	}
	for _, test := range tests {
		_, err := Tokenize("test.loch", test.source)
		if err == nil {
			t.Errorf("%q: no error, want %q", test.source, test.want)
		} else if !strings.Contains(err.Error(), test.want) {
			t.Errorf("%q: got error %q, want %q", test.source, err, test.want)
		}
	}
}

// TestScan verifies that the offsets of tokens and comments delimit their text
// in the source.
func TestScan(t *testing.T) {
	source := "x = \"a${ `b` }\\n\" // c\n/* d\n/* e */ */ 0x1F"
	tokens, comments, err := Scan("test.loch", source)
	if err != nil {
		t.Fatal(err)
	}
	check := func(list []token.Token, want []string) {
		t.Helper()
		var got []string
		for _, item := range list {
			got = append(got, source[item.Start:item.End])
		}
		if !slices.Equal(got, want) {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	// The empty texts are those of the automatic semicolons and of the end.
	check(tokens, []string{"x", "=", "\"a${", "`b`", "}\\n\"", "", "0x1F", "", ""})
	check(comments, []string{"// c", "/* d\n/* e */ */"})

	// The comments before a line that continues the previous one are read twice,
	// but recorded once.
	source = "x // a\n// b\n.y"
	tokens, comments, err = Scan("test.loch", source)
	if err != nil {
		t.Fatal(err)
	}
	check(tokens, []string{"x", ".", "y", "", ""})
	check(comments, []string{"// a", "// b"})
}
