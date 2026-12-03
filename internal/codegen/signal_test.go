//go:build unix

package codegen

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"
)

// hostExit is the exit code of TestLoadSignalChild, a host program that
// handles the signal itself.
const hostExit = 3

// TestLoadSignalChild is the process TestLoadSignalRemovesTempDir signals:
// a host that handles SIGINT and SIGTERM with signal.NotifyContext, as
// velox-gen does, and loads the schema package of the module
// VELOX_LOAD_SIGNAL_DIR names under that context.
func TestLoadSignalChild(t *testing.T) {
	dir := os.Getenv("VELOX_LOAD_SIGNAL_DIR")
	if dir == "" {
		t.Skip("run by TestLoadSignalRemovesTempDir")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	_, err := Load(ctx, dir, "./schema", offline())
	if ctx.Err() != nil && err != nil {
		os.Exit(hostExit)
	}
	t.Fatalf("Load returned %v; the signal should have stopped it", err)
}

// A SIGTERM or SIGINT while a host loads the schema, as ci-local's
// fail-fast sends, cancels the host's ctx: Load stops, removes its
// .velox-gen- directory and returns, and the host decides how to exit.
// Load installs no handler of its own, which would end the host. The
// schema's init holds the load until the test releases it.
func TestLoadSignalRemovesTempDir(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGINT} {
		t.Run(sig.String(), func(t *testing.T) {
			ready, release := filepath.Join(t.TempDir(), "ready"), filepath.Join(t.TempDir(), "release")
			dir := module(t, map[string]string{
				"schema/user.go": userSchema,
				"schema/hold.go": "package schema\n\nimport (\n\t\"os\"\n\t\"time\"\n)\n\nfunc init() {\n" +
					"\t_ = os.WriteFile(" + strconv.Quote(ready) + ", nil, 0o644)\n" +
					"\tfor range 1200 {\n\t\tif _, err := os.Stat(" + strconv.Quote(release) + "); err == nil {\n\t\t\treturn\n\t\t}\n" +
					"\t\ttime.Sleep(50 * time.Millisecond)\n\t}\n}\n",
			})
			// The loader program, which the signal does not reach, ends.
			t.Cleanup(func() { _ = os.WriteFile(release, nil, 0o644) })
			cmd := exec.Command(os.Args[0], "-test.run", "^TestLoadSignalChild$", "-test.count=1")
			cmd.Env = append(os.Environ(), "VELOX_LOAD_SIGNAL_DIR="+dir)
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(3 * time.Minute)
			for {
				if _, err := os.Stat(ready); err == nil {
					break
				}
				if time.Now().After(deadline) {
					_ = cmd.Process.Kill()
					t.Fatal("the schema's init never ran")
				}
				time.Sleep(50 * time.Millisecond)
			}
			if left, _ := filepath.Glob(filepath.Join(dir, ".velox-gen-*")); len(left) != 1 {
				t.Fatalf("while loading: %v, want one directory", left)
			}
			if err := cmd.Process.Signal(sig); err != nil {
				t.Fatal(err)
			}
			err := cmd.Wait()
			ee, ok := errors.AsType[*exec.ExitError](err)
			if !ok {
				t.Fatalf("the child exited with %v", err)
			}
			if ee.ExitCode() != hostExit {
				t.Errorf("the child ended with %v, want the host's exit code %d", err, hostExit)
			}
			if left, _ := filepath.Glob(filepath.Join(dir, ".velox-gen-*")); len(left) != 0 {
				t.Errorf("left %v", left)
			}
		})
	}
}
