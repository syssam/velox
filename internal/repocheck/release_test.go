package repocheck

import (
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestReleaseRefusesV0: scripts/release.sh refuses every v0 version before
// it reads its step, as the checksum database holds another project's
// v0.1.0 to v0.3.0 of velox's module path. The step given is not one, so a
// script that let the version through would stop at its usage, exit 2,
// without touching the repository.
func TestReleaseRefusesV0(t *testing.T) {
	script := filepath.Join(repoRoot(), "scripts", "release.sh")
	for _, v := range []string{"v0.1.0", "v0.2.0", "v0.2.1", "v0.3.0", "v0.4.0", "v0.0.0-rc.1"} {
		out, err := exec.Command("bash", script, "no-such-step", v).CombinedOutput()
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 1 || !strings.Contains(string(out), "first tag is v1.0.0") {
			t.Errorf("release.sh %s: %v, %q; want exit 1 naming v1.0.0", v, err, out)
		}
	}
	// A v1 version passes the guard and reaches the step's usage.
	out, err := exec.Command("bash", script, "no-such-step", "v1.0.0").CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 2 || !strings.Contains(string(out), "usage") {
		t.Errorf("release.sh v1.0.0: %v, %q; want the usage, exit 2", err, out)
	}
}
