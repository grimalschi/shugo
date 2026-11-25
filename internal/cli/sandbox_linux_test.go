package cli

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/landlock-lsm/go-landlock/landlock/lltest"

	"github.com/grimalschi/shugo/internal/project"
)

func TestServeSandboxPolicy(t *testing.T) {
	// Only the child gives up filesystem rights. The parent owns the fixtures.
	const rootEnv = "SHUGO_TEST_SANDBOX_ROOT"
	root := os.Getenv(rootEnv)
	if root == "" {
		lltest.RequireABI(t, 3)
		dir := t.TempDir()
		root = filepath.Join(dir, "site")
		if err := os.Mkdir(root, 0o755); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{filepath.Join(root, "page"), filepath.Join(dir, "outside")} {
			if err := os.WriteFile(name, []byte("test file"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		child := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestServeSandboxPolicy$")
		child.Env = append(os.Environ(), rootEnv+"="+root)
		if output, err := child.CombinedOutput(); err != nil {
			t.Fatalf("sandbox subprocess: %v\n%s", err, output)
		}
		return
	}

	siteFile := filepath.Join(root, "page")
	outside := filepath.Join(filepath.Dir(root), "outside")
	ready, check := make(chan struct{}), make(chan struct{})
	checked := make(chan error)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		close(ready)
		<-check
		_, err := os.ReadFile(outside)
		checked <- err
	}()
	<-ready
	c := command{project: &project.Project{Root: root}, addr: "localhost:0"}
	err := c.enterSandbox()
	close(check)
	otherThread := <-checked
	if err != nil {
		t.Fatal(err)
	}
	if !errors.Is(otherThread, fs.ErrPermission) {
		t.Errorf("existing thread reading outside the project: got %v, want permission denied", otherThread)
	}
	if _, err := os.ReadFile(siteFile); err != nil {
		t.Errorf("reading inside the project: %v", err)
	}
	if _, err := os.ReadFile(outside); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("reading outside the project: got %v, want permission denied", err)
	}
	if err := os.Truncate(siteFile, 0); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("truncating a file inside the project: got %v, want permission denied", err)
	}
	if err := os.WriteFile(filepath.Join(root, "new"), nil, 0o644); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("creating a file inside the project: got %v, want permission denied", err)
	}
}
