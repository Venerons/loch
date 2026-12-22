package interp

import "testing"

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
