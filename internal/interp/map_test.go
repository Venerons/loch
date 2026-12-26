package interp

import (
	"testing"

	"github.com/venerons/loch/internal/types"
)

// keysOf returns the integer keys of a map, in order.
func keysOf(m *Map) []int64 {
	var keys []int64
	for entry := m.first(); entry != nil; entry = m.after(entry) {
		keys = append(keys, entry.key.asInt())
	}
	return keys
}

func TestMapIterationWithDeletions(t *testing.T) {
	m := newMap()
	for i := range 5 {
		m.set(intValue(int64(i)), nilValue)
	}

	// Stop on entry 2, then delete it together with its neighbors: the
	// iteration must go on from entry 4.
	entry := m.after(m.after(m.first()))
	for _, key := range []int64{2, 1, 3} {
		m.delete(intValue(key))
	}
	if next := m.after(entry); next == nil || next.key.asInt() != 4 {
		t.Fatalf("got %v after the deleted entry, want 4", next)
	}
	if keys := keysOf(m); len(keys) != 2 || keys[0] != 0 || keys[1] != 4 {
		t.Errorf("got keys %v, want [0 4]", keys)
	}

	// Entries added after emptying the map must still be reached.
	m.clear()
	m.set(intValue(9), nilValue)
	if next := m.after(entry); next == nil || next.key.asInt() != 9 {
		t.Errorf("got %v after clearing the map, want 9", next)
	}
	if m.length() != 1 {
		t.Errorf("got length %d, want 1", m.length())
	}
}

// TestMapKeys verifies that keys of different types that are equal are the same
// key, and that the others are not confused, since they are in separate Go maps.
func TestMapKeys(t *testing.T) {
	name := &types.Type{Kind: types.String, Name: "Name"}
	m := newMap()
	m.delete(intValue(1)) // nothing happens in an empty map
	for i, key := range []Value{
		intValue(1), floatValue(1), byteValue(1), // the same key
		stringValue("1"), {typ: name, ref: "1"}, // the same key
		floatValue(1.5), boolValue(true), boolValue(false),
		intValue(0), floatValue(0),
	} {
		m.set(key, intValue(int64(i)))
	}
	if m.length() != 6 {
		t.Errorf("got length %d, want 6", m.length())
	}
	for _, test := range []struct {
		key  Value
		want int64
	}{
		{floatValue(1), 2}, {stringValue("1"), 4}, {floatValue(1.5), 5}, {boolValue(true), 6}, {boolValue(false), 7}, {byteValue(0), 9},
	} {
		if value, found := m.get(test.key); !found || value.asInt() != test.want {
			t.Errorf("got %d, %v for the key %v, want %d", value.asInt(), found, test.key, test.want)
		}
		m.delete(test.key)
	}
	if m.length() != 0 || m.first() != nil {
		t.Errorf("got length %d after deleting all the keys", m.length())
	}
}
