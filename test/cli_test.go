package test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/grimalschi/shugo/internal/cli"
	"github.com/grimalschi/shugo/internal/evaluate"
)

// shugo runs the command as a user would and returns what it printed.
func shugo(t *testing.T, arguments ...string) (stdout, stderr string, status int) {
	t.Helper()
	var out, errs bytes.Buffer
	// Only the commands that run the project's code take a runtime.
	if runtime := os.Getenv("SHUGO_RUNTIME"); runtime != "" && slices.Contains([]string{"build", "update", "dev", "status"}, arguments[0]) {
		arguments = append(arguments, "-runtime", runtime)
	}
	status = cli.Main(arguments, &out, &errs)
	return out.String(), errs.String(), status
}

func TestCommands(t *testing.T) {
	s := newShop(t)
	s.store.Close() // the commands open the store themselves

	if _, errs, status := shugo(t, "serve", s.root); status != 1 || !strings.Contains(errs, "run `shugo build` first") {
		t.Errorf("serve before a build: %d %s", status, errs)
	}
	out, errs, status := shugo(t, "build", s.root)
	if status != 0 || !strings.Contains(out, "built in") || !strings.Contains(out, "5 pages, 5 shared blocks") {
		t.Fatalf("build: %d\n%s\n%s", status, out, errs)
	}

	// The report as JSON, for programs.
	s.sql(`UPDATE settings SET motto = 'New'`)
	out, errs, status = shugo(t, "update", "-json", s.root)
	var report evaluate.Report
	if err := json.Unmarshal([]byte(out), &report); status != 0 || err != nil {
		t.Fatalf("update: %d %v\n%s\n%s", status, err, out, errs)
	}
	if report.Shared.Changed != 1 || report.Pages.Changed != 0 || report.Render != 5 || report.Time["total"] <= 0 {
		t.Errorf("report: %+v", report)
	}

	// In words, an update says that the header is on every page.
	s.sql(`UPDATE settings SET motto = 'Newer'`)
	if out, _, _ := shugo(t, "update", s.root); !strings.Contains(out, "the HTML differs on 5 pages") {
		t.Errorf("update in words: %s", out)
	}

	dist := filepath.Join(s.root, "site")
	out, errs, status = shugo(t, "export", "-out", dist, s.root)
	if status != 0 || !strings.Contains(out, "5 pages") {
		t.Fatalf("export: %d\n%s\n%s", status, out, errs)
	}
	if html := s.read("site/about.html"); !strings.Contains(html, "Newer · 3 products") {
		t.Errorf("the exported page: %s", html)
	}

	for _, wrong := range [][]string{
		{"nonsense"},
		{"build", "a", "b"},
		{"build", "-nonsense"},
		{"build", "-sync"},
		{"build", "-since", "last"},
		{"build", "-table", "products"},
		{"export", "-check"},
		{"serve", "-out", "x"},
	} {
		if _, _, status := shugo(t, wrong...); status != 2 {
			t.Errorf("shugo %v: status %d", wrong, status)
		}
	}
	if _, errs, status := shugo(t, "build", t.TempDir()); status != 1 || !strings.Contains(errs, "not a Shugo project") {
		t.Errorf("a folder without pages: %d %s", status, errs)
	}
}

// A mistake is printed with the lines of the file around it.
func TestCommandShowsTheMistake(t *testing.T) {
	s := newSite(t, "-- src/pages/index.svelte --\n<main>\n  <p>café!</div>\n</main>")
	s.store.Close()
	_, errs, status := shugo(t, "build", s.root)
	want := "error: src/pages/index.svelte:2:11: `</div>` attempted to close an element that was not open https://svelte.dev/e/element_invalid_closing_tag\n     1 | <main>\n     2 |   <p>café!</div>\n       |           ^\n"
	if status != 1 || errs != want {
		t.Errorf("status %d\n got: %q\nwant: %q", status, errs, want)
	}
}

func TestUpdateRequiresAnExistingBuild(t *testing.T) {
	for _, test := range []struct {
		name  string
		table string
	}{
		{name: "plain project"},
		{name: "project with a table", table: `-- data/items.table.ts --
import { writeFileSync } from "node:fs"
export function all() {
  writeFileSync("adapter-ran", "yes")
  return [{ id: 1 }]
}
`},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := &site{t: t, root: t.TempDir()}
			s.write("-- src/pages/index.svelte --\n<p>hi</p>\n" + test.table)
			if out, errs, status := shugo(t, "update", "-json", s.root); status != 3 || out != "" || !strings.Contains(errs, "shugo build") {
				t.Fatalf("update before a build: %d\n%s\n%s", status, out, errs)
			}
			for _, name := range []string{"_build/sources.json", "_build/site.json", "_build/eval.mjs", "_build/store.db", "_build/data.db", "adapter-ran"} {
				if _, err := os.Stat(filepath.Join(s.root, name)); !os.IsNotExist(err) {
					t.Errorf("expected %s to be absent after update, got %v", name, err)
				}
			}
		})
	}
}

// An imported file is part of the compiled project. Changing it requires
// an explicit build before the new content is published.
func TestUpdateRequiresBuildAfterSourceChanges(t *testing.T) {
	s := newSite(t, `
-- data/items.json --
["a"]
-- src/lib/data.ts --
import items from "../../data/items.json"
export const getItems = (): string[] => items
-- src/pages/index.svelte --
<script>
import { getItems } from "@/lib/data"
</script>
<p>{getItems()}</p>
`)
	s.store.Close()
	if out, errs, status := shugo(t, "build", s.root); status != 0 {
		t.Fatalf("build: %s %s", out, errs)
	}
	if out, errs, status := shugo(t, "update", s.root); status != 0 || !strings.Contains(out, "nothing has changed") || strings.Contains(errs, "compiling") {
		t.Errorf("an update with nothing new: %d\n%s\n%s", status, out, errs)
	}
	s.write("-- data/items.json --\n[\"b\"]")
	if out, errs, status := shugo(t, "update", s.root); status != 3 || !strings.Contains(errs, "shugo build") {
		t.Fatalf("update: %d\n%s\n%s", status, out, errs)
	}
	exportedPage := func() string {
		t.Helper()
		if out, errs, status := shugo(t, "export", s.root); status != 0 {
			t.Fatalf("export: %d\n%s\n%s", status, out, errs)
		}
		return s.read("_build/dist/index.html")
	}
	if html := exportedPage(); html != "<p>a</p>" {
		t.Errorf("the page after a refused update: %s", html)
	}
	if out, errs, status := shugo(t, "build", s.root); status != 0 {
		t.Fatalf("build: %d\n%s\n%s", status, out, errs)
	}
	if html := exportedPage(); html != "<p>b</p>" {
		t.Errorf("the page after a build: %s", html)
	}
	// A new template is a change of the project too.
	s.write("-- src/pages/more.svelte --\n<p>more</p>")
	if out, errs, status := shugo(t, "update", s.root); status != 3 || !strings.Contains(errs, "shugo build") {
		t.Errorf("an update after a new page: %d\n%s\n%s", status, out, errs)
	}
}
