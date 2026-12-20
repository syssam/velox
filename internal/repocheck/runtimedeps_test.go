package repocheck

import (
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// heavyRuntimeDeps are packages that the runtime, which every program
// using velox links, must not import: each adds hundreds of kilobytes to a
// service binary, which bench/scale's size threshold then fails on. A
// regular expression belongs to the generator or a test.
var heavyRuntimeDeps = []string{"regexp", "text/template", "html/template", "go/parser", "go/types"}

// TestRuntimeDeps: the root package and the packages it imports import none
// of heavyRuntimeDeps.
func TestRuntimeDeps(t *testing.T) {
	cmd := exec.Command("go", "list", "-deps", ".")
	cmd.Dir = repoRoot()
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list -deps: %v", err)
	}
	deps := strings.Fields(string(out))
	for _, p := range heavyRuntimeDeps {
		if slices.Contains(deps, p) {
			t.Errorf("the runtime imports %s; see heavyRuntimeDeps", p)
		}
	}
}
