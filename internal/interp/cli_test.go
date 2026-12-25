package interp

import (
	"errors"
	"strings"
	"testing"
)

// cliProgram uses everything that std/cli offers. Its commands print what they
// receive.
const cliProgram = `
import "std/cli"
import "std/errors"
import "std/os"
import "std/time"

var show = fn (args object) { println(args) }

var add = cli.Command{
  name: "add",
  aliases: ["new", "a"],
  summary: "add an item",
  description: "Add an item to the list.\nThe list is never sorted.",
  arguments: [cli.Argument{name: "title", repeated: true, summary: "the words of the title"}],
  options: [
    cli.Option{long: "due", short: "d", type: cli.Type.date, required: true, summary: "the last day"},
    cli.Option{long: "weight", short: "w", type: cli.Type.float, default: 1, summary: "the importance"},
    cli.Option{long: "dry-run", short: "n", summary: "change nothing"},
    cli.Option{long: "note", type: cli.Type.string, summary: "a comment"},
  ],
  run: show,
}
var remote = cli.Command{
  name: "remote",
  summary: "manage the copies",
  run: fn (args) { println("remote", args) },
  commands: [
    cli.Command{
      name: "copy",
      summary: "copy the list",
      arguments: [
        cli.Argument{name: "from-host"},
        cli.Argument{name: "port", type: cli.Type.int, default: 80},
        cli.Argument{name: "days", type: cli.Type.date, optional: true, repeated: true},
      ],
      run: show,
    },
  ],
}
var fails = cli.Command{
  name: "fail",
  summary: "throw an error",
  arguments: [cli.Argument{name: "kind"}],
  run: fn (args) {
    switch args.kind {
      case "usage": throw cli.UsageError{reason: "wrong kind"}
      case "failure": throw errors.new("no luck")
    }
    println([1][5])
  },
}
cli.run(cli.Command{
  name: "tool",
  summary: "A test.",
  options: [cli.Option{long: "verbose", short: "v", summary: "say more"}],
  commands: [add, remote, fails],
}, os.args())
println("end")
`

// TestCLI verifies how the programs that use std/cli read their arguments.
func TestCLI(t *testing.T) {
	program := parseProgram(t, cliProgram)
	if mistakes := check(program, true); len(mistakes) > 0 {
		t.Fatal(mistakes)
	}
	run := func(arguments ...string) (output string, err error) {
		var text strings.Builder
		in := New(&text)
		in.Arguments = arguments
		err = in.Run(program)
		return text.String(), err
	}

	const nothing = `due: 2027-01-31, weight: 1, dry_run: false, note: nil, verbose: false`
	correct := []struct{ arguments, output string }{
		{"add x -d 2027-01-31", `{title: ["x"], ` + nothing + `}`},
		{"new --due=2027-01-31 x y", `{title: ["x", "y"], ` + nothing + `}`},
		{"a -d=2027-01-31 x", `{title: ["x"], ` + nothing + `}`},
		{"add x -nvd 2027-01-31 -w 2.5 --note=", `{title: ["x"], due: 2027-01-31, weight: 2.5, dry_run: true, note: "", verbose: true}`},
		{"-v add x --note a=b --weight -1 --due 2027-01-31 --dry-run", `{title: ["x"], due: 2027-01-31, weight: -1, dry_run: true, note: "a=b", verbose: true}`},
		{"add --note=--x --due 2027-01-31 -5 - -- -n --help --", `{title: ["-5", "-", "-n", "--help", "--"], due: 2027-01-31, weight: 1, dry_run: false, note: "--x", verbose: false}`},
		{"remote", `remote {verbose: false}`},
		{"remote -v", `remote {verbose: true}`},
		{"remote copy ada", `{from_host: "ada", port: 80, days: [], verbose: false}`},
		{"-v remote copy ada 8080 2027-01-31 2027-02-01", `{from_host: "ada", port: 8080, days: [2027-01-31, 2027-02-01], verbose: true}`},
	}
	for _, test := range correct {
		output, err := run(strings.Fields(test.arguments)...)
		if err != nil || output != test.output+"\nend\n" {
			t.Errorf("tool %s: got error %v and output\n%s\nwant\n%s", test.arguments, err, output, test.output)
		}
	}

	// The instructions follow the message.
	mistakes := []struct{ arguments, output string }{
		{"", "tool: no command given"},
		{"-v", "tool: no command given"},
		{"sing", "tool: unknown command sing"},
		{"-- -v", "tool: unknown command -v"},
		{"--due 2027-01-31 add x", "tool: unknown option --due"},
		{"add", "tool add: the argument TITLE is missing"},
		{"add x", "tool add: --due is required"},
		{"add x -x", "tool add: unknown option -x"},
		{"add x -nx", "tool add: unknown option -x"},
		{"add x -è", "tool add: unknown option -è"},
		{"add x --d 2027-01-31", "tool add: unknown option --d"},
		{"add x --due", "tool add: --due requires a value: YYYY-MM-DD"},
		{"add x -d --dry-run", "tool add: -d requires a value: YYYY-MM-DD"},
		{"add x -dn 2027-01-31", "tool add: -d requires a value, so it must be the last one in -dn"},
		{"add x -d 2027-02-30", "tool add: --due: cannot convert \"2027-02-30\" to a date: this day does not exist"},
		{"add x -w much", "tool add: --weight: cannot convert \"much\" to float"},
		{"add x --note a --note b", "tool add: --note is given twice"},
		{"add x -nn", "tool add: --dry-run is given twice"},
		{"-v add x -v", "tool add: --verbose is given twice"},
		{"add x --dry-run=true", "tool add: --dry-run does not accept a value"},
		{"add x -vn=true", "tool add: -n does not accept a value"},
		{"remote paste", "tool remote: unknown command paste"},
		{"remote copy", "tool remote copy: the argument FROM-HOST is missing"},
		{"remote copy ada http", "tool remote copy: PORT: cannot convert \"http\" to int"},
		{"remote copy ada 1 today", "tool remote copy: DAYS: cannot convert \"today\" to a date: it must be written as 2027-01-31"},
		{"fail a b", "tool fail: unexpected argument b"},
		{"fail usage", "tool fail: wrong kind"},
	}
	for _, test := range mistakes {
		output, err := run(strings.Fields(test.arguments)...)
		var exit *Exit
		if !errors.As(err, &exit) || exit.Status != 2 || !strings.HasPrefix(output, test.output+"\n\n") || !strings.Contains(output, "\nUsage: tool") {
			t.Errorf("tool %s: got error %v and output\n%s\nwant\n%s", test.arguments, err, output, test.output)
		}
	}

	output, err := run("fail", "failure")
	var exit *Exit
	if !errors.As(err, &exit) || exit.Status != 1 || output != "tool fail: no luck\n" {
		t.Errorf("got error %v and output\n%s", err, output)
	}
	// The mistakes of the program are not caught.
	output, err = run("fail", "index")
	var exception *Exception
	if !errors.As(err, &exception) || !strings.HasPrefix(exception.Description(), "IndexError: ") || output != "" {
		t.Errorf("got error %v and output\n%s", err, output)
	}

	instructions := []struct{ arguments, output string }{
		{"--help", `A test.

Usage: tool COMMAND [OPTIONS]

Commands:
  add      add an item
  remote   manage the copies
  fail     throw an error

Options:
  -v, --verbose   say more
  -h, --help      show these instructions
`},
		{"add -nh", `Add an item to the list.
The list is never sorted.

Usage: tool add TITLE... --due YYYY-MM-DD [OPTIONS]
Aliases: new, a

Arguments:
  TITLE...   the words of the title

Options:
  -d, --due YYYY-MM-DD   the last day (required)
  -w, --weight NUMBER    the importance (default: 1)
  -n, --dry-run          change nothing
      --note TEXT        a comment
  -h, --help             show these instructions

Common options:
  -v, --verbose   say more
`},
		{"remote --help", `manage the copies

Usage: tool remote [COMMAND] [OPTIONS]

Commands:
  copy   copy the list

Options:
  -h, --help   show these instructions

Common options:
  -v, --verbose   say more
`},
		{"remote copy x -h", `copy the list

Usage: tool remote copy FROM-HOST [PORT] [DAYS...] [OPTIONS]

Arguments:
  [PORT]   (default: 80)

Options:
  -h, --help   show these instructions

Common options:
  -v, --verbose   say more
`},
	}
	for _, test := range instructions {
		if output, err := run(strings.Fields(test.arguments)...); err != nil || output != test.output+"end\n" {
			t.Errorf("tool %s: got error %v and output\n%s\nwant\n%s", test.arguments, err, output, test.output)
		}
	}
}
