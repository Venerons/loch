package interp

import (
	"encoding/json"
	"io"
	"math/rand/v2"
	"reflect"
	"testing"
	"unicode/utf8"

	"github.com/venerons/loch/internal/token"
	"github.com/venerons/loch/internal/types"
)

// TestJSON compares the module std/json with the package encoding/json of Go,
// on texts with random mistakes.
func TestJSON(t *testing.T) {
	texts := []string{
		`{"a": [1, -2.5e+3, 0.1E-2, true], "b": {"c": null, "": false}, "a": "x"}`,
		`[ [ ], { }, "\u00e8\ud83d\ude00\n\\\"\/", "è😀", 0, -0, 12e0 ]`,
		"\t[1,\r\n 2 ]\n",
		`"\ud83d\u0041 \ude00 \ud83d"`,
	}
	const characters = `{}[]",:\ue+-.019 truefalsn` + "\n\x01è"
	random := rand.New(rand.NewPCG(1, 2)) // always the same sequence
	in := New(io.Discard)
	functions := in.jsonFunctions()
	call := func(name string, argument Value) (result Value, thrown *Exception) {
		thrown = in.attempt(func() { result = functions[name](token.Position{}, []Value{argument})[0] })
		return result, thrown
	}

	valid := 0
	for range 50_000 {
		text := []byte(texts[random.IntN(len(texts))])
		for range random.IntN(3) {
			i := random.IntN(len(text))
			c := characters[random.IntN(len(characters))]
			switch random.IntN(3) {
			case 0:
				text[i] = c
			case 1:
				text = append(text[:i], text[i+1:]...)
			case 2:
				text = append(text[:i], append([]byte{c}, text[i:]...)...)
			}
		}
		if !utf8.Valid(text) { // Go accepts it
			continue
		}

		var want any
		err := json.Unmarshal(text, &want)
		got, thrown := call("decode", stringValue(string(text)))
		if (err == nil) != (thrown == nil) {
			t.Fatalf("%q: valid for only one of the two: Go says %v", text, err)
		}
		if err != nil {
			continue
		}
		valid++
		if !reflect.DeepEqual(goValue(got), want) {
			t.Fatalf("%q: got %v, want %v", text, goValue(got), want)
		}
		// Go must read the same value from what has been encoded.
		for _, name := range []string{"encode", "encode_pretty"} {
			encoded, _ := call(name, got)
			var again any
			if err := json.Unmarshal([]byte(encoded.asString()), &again); err != nil || !reflect.DeepEqual(again, want) {
				t.Fatalf("%q: %s has written %q", text, name, encoded.asString())
			}
		}
	}
	if valid < 1000 {
		t.Errorf("only %d valid texts", valid)
	}
}

// goValue converts a value to what the package encoding/json would return.
func goValue(v Value) any {
	switch v.kind() {
	case types.Bool:
		return v.asBool()
	case types.Int, types.Float:
		return v.asFloat()
	case types.String:
		return v.asString()
	case types.Array:
		list := []any{}
		for _, element := range v.asArray().elements {
			list = append(list, goValue(element))
		}
		return list
	case types.Map:
		object := map[string]any{}
		for entry := v.asMap().first(); entry != nil; entry = v.asMap().after(entry) {
			object[entry.key.asString()] = goValue(entry.value)
		}
		return object
	}
	return nil
}
