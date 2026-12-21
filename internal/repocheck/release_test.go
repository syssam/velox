package repocheck

import (
	"errors"
	"os"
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

// TestReleaseFailedStepLeavesTreeClean: when the contrib step fails part way,
// release.sh puts contrib and examples back as they were. It runs on a clone
// with a local tag that no proxy holds, so the first tidy fails. A failed
// subshell under set -e exits without running the ERR trap, which left the
// first module's go.mod edited.
func TestReleaseFailedStepLeavesTreeClean(t *testing.T) {
	if testing.Short() {
		t.Skip("clones the repository")
	}
	dir := filepath.Join(t.TempDir(), "velox")
	git := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	if out, err := exec.Command("git", "clone", "-q", "--local", repoRoot(), dir).CombinedOutput(); err != nil {
		t.Fatalf("git clone: %v\n%s", err, out)
	}
	// The clone holds the committed script; the one under test is the tree's.
	script, err := os.ReadFile(filepath.Join(repoRoot(), "scripts", "release.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "scripts", "release.sh"), script, 0o755); err != nil {
		t.Fatal(err)
	}
	id := []string{"-c", "user.name=t", "-c", "user.email=t@t"}
	git(append(id, "commit", "-q", "--allow-empty", "-am", "the tree's release.sh")...)
	// A version no release has, so the clone holds no such tag already.
	const version = "v1.0.1-releasetest.0"
	git(append(id, "tag", version)...)
	cmd := exec.Command("bash", filepath.Join(dir, "scripts", "release.sh"), "contrib", version)
	cmd.Env = append(os.Environ(), "GOPROXY=off", "GOFLAGS=-mod=mod", "GOWORK=off")
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("release.sh contrib %s succeeded with no proxy:\n%s", version, out)
	}
	if st := git("status", "--porcelain"); st != "" {
		t.Errorf("release.sh failed and left the tree changed:\n%s\noutput:\n%s", st, out)
	}
}
