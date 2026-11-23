package cli

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/grimalschi/shugo/internal/project"
)

// A file that changes again within one tick of the clock of the file system
// keeps its time of change, and its size too if one character replaces
// another. Its content tells the change.
func TestLookSeesAChangeWithinATick(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "src", "pages", "index.svelte")
	write := func(content string, at time.Time) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	write("<p>a</p>", now)
	p, err := project.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	c := &command{project: p}
	look := func(last snapshot) (snapshot, bool) {
		t.Helper()
		seen, same, err := c.look(last)
		if err != nil {
			t.Fatal(err)
		}
		return seen, same
	}

	first, same := look(nil)
	if same {
		t.Error("files are the same as none")
	}
	if second, same := look(first); !same || second[path].sum == nil {
		t.Errorf("nothing changed: %v, the hash of a file that just changed: %v", same, second[path].sum)
	}
	write("<p>b</p>", now)
	if _, same := look(first); same {
		t.Error("a change within one tick is not seen")
	}

	// A file that changed long ago is seen by its size and its time of
	// change alone.
	write("<p>c</p>", now.Add(-time.Hour))
	old, _ := look(first)
	if old[path].sum != nil {
		t.Errorf("an old file is hashed")
	}
	if _, same := look(old); !same {
		t.Error("an old file that has not changed is seen to change")
	}
	write("<p>d</p>", now.Add(-time.Minute))
	if _, same := look(old); same {
		t.Error("a change of an old file is not seen")
	}
}
