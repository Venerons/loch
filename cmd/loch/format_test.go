package main

import (
	"os"
	"testing"
)

func TestFormatFiles(t *testing.T) {
	const (
		formatted   = "var a = 1\n"
		unformatted = "var   a=1"
		wrong       = "var = 1"
	)
	tests := []struct {
		name      string
		arguments []string
		status    int
		messy     string // the content of messy.loch at the end
	}{
		{"formatted", []string{"good.loch"}, 0, unformatted},
		{"rewrite", []string{"good.loch", "messy.loch"}, 0, formatted},
		{"check formatted", []string{"--check", "good.loch"}, 0, unformatted},
		{"check", []string{"--check", "messy.loch", "good.loch"}, 1, unformatted},
		{"syntax error", []string{"wrong.loch", "messy.loch"}, 2, formatted},
		{"check with a syntax error", []string{"--check", "wrong.loch", "messy.loch"}, 2, unformatted},
		{"missing file", []string{"none.loch", "messy.loch"}, 2, formatted},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			for name, content := range map[string]string{
				"good.loch": formatted, "messy.loch": unformatted, "wrong.loch": wrong,
			} {
				if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if status := formatFiles(test.arguments); status != test.status {
				t.Errorf("got status %d, want %d", status, test.status)
			}
			for name, want := range map[string]string{
				"good.loch": formatted, "messy.loch": test.messy, "wrong.loch": wrong,
			} {
				content, err := os.ReadFile(name)
				if err != nil {
					t.Fatal(err)
				}
				if string(content) != want {
					t.Errorf("%s contains %q, want %q", name, content, want)
				}
			}
		})
	}
}
