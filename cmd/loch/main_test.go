package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/venerons/loch"
)

func TestVersion(t *testing.T) {
	file, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	output, status := runCommand(t, t.TempDir(), file, "", "version")
	if status != 0 || !strings.HasPrefix(output, "loch ") || strings.Count(output, "\n") != 1 {
		t.Errorf("version: status %d, output %q", status, output)
	}
	output, status = runCommand(t, t.TempDir(), file, "", "version", "--licenses")
	if status != 0 {
		t.Errorf("version --licenses: status %d", status)
	}
	for _, part := range []string{"Apache License", "END OF TERMS AND CONDITIONS", "The Go Authors", "THIS SOFTWARE IS PROVIDED"} {
		if !strings.Contains(output, part) {
			t.Errorf("the licenses do not contain %q", part)
		}
	}
}

// The license of Go in the repository must be that of the Go in use, which will be
// in the executables.
func TestGoLicense(t *testing.T) {
	root, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		t.Fatal(err)
	}
	current, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(root)), "LICENSE"))
	if err != nil {
		t.Skip("this installation of Go does not contain its license")
	}
	if loch.GoLicense != string(current) {
		t.Error("licenses/go.txt is not the license of this version of Go: copy it again")
	}
}
