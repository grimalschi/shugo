package test

import (
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/grimalschi/shugo/internal/adapter"
)

// The tables of the tests of development mode: items come from a file
// outside the project, which development mode does not watch, as a source
// on the network would; every call of all() is written down in another
// file, to count them.
const devProject = `
-- data/items.table.ts --
import { appendFileSync, readFileSync } from "node:fs"

export async function all() {
  appendFileSync(process.env.SHUGO_TEST_CALLS, "items\n")
  if (process.env.SHUGO_TEST_SLOW) await new Promise((done) => setTimeout(done, Number(process.env.SHUGO_TEST_SLOW)))
  return JSON.parse(readFileSync(process.env.SHUGO_TEST_SOURCE, "utf8"))
}
-- data/notes.table.ts --
import { appendFileSync } from "node:fs"

export function all() {
  appendFileSync(process.env.SHUGO_TEST_CALLS, "notes\n")
  return [{ id: 1, text: "first" }]
}
-- src/pages/index.svelte --
<script>
  import { query } from "shugo"
  const items = query("items").order("title").all()
  const notes = query("notes").all()
</script>
<ul>{#each items as item}<li>{item.title}</li>{/each}</ul>
<p>{notes.length} notes</p>
`

// calls reads, and forgets, which tables were called since it was read.
type calls string

func (c calls) take(t *testing.T) string {
	t.Helper()
	written, err := os.ReadFile(string(c))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := os.WriteFile(string(c), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	return string(written)
}

// peek reads which tables were called, without forgetting it.
func (c calls) peek(t *testing.T) string {
	t.Helper()
	written, err := os.ReadFile(string(c))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(written)
}

// get returns a page of development mode.
func (d *development) get(address string) string {
	d.t.Helper()
	response, err := http.Get("http://" + d.address + address)
	if err != nil {
		d.t.Fatal(err)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(response.Body)
	if response.StatusCode != http.StatusOK {
		d.t.Fatalf("%s: %d %s", address, response.StatusCode, body)
	}
	return string(body)
}

// rows counts the rows of a table of a data database.
func rows(t *testing.T, database, table string) int {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+database+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM "` + table + `"`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Development mode keeps a site of its own in _dev/, with its own copy of
// the data: it takes the data when it starts, a copy of the built site's
// where the code of a table is the same; again for a table whose code
// changes; and otherwise when update -dev asks it to. The built site in
// _build/ stays as it was.
func TestDevelopmentModeKeepsASiteOfItsOwn(t *testing.T) {
	s := newSite(t, devProject)
	s.store.Close() // the commands open the stores themselves
	outside := t.TempDir()
	called := calls(filepath.Join(outside, "calls"))
	source := filepath.Join(outside, "items.json")
	t.Setenv("SHUGO_TEST_CALLS", string(called))
	t.Setenv("SHUGO_TEST_SOURCE", source)
	t.Setenv("SHUGO_TEST_SLOW", "")
	items := func(titles ...string) {
		t.Helper()
		var list []map[string]string
		for i, title := range titles {
			list = append(list, map[string]string{"id": string(rune('a' + i)), "title": title})
		}
		written, _ := json.Marshal(list)
		if err := os.WriteFile(source, written, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	items("Apple")
	built, own := filepath.Join(s.root, "_build", "data.db"), filepath.Join(s.root, "_dev", "data.db")

	// Without development mode, status keeps its site itself, with data of
	// its own taken the same way.
	if told, code := status(t, s.root); code != 0 || len(told.Errors) != 0 {
		t.Fatalf("status: %d %+v", code, told)
	}
	if got := called.take(t); got != "items\nnotes\n" {
		t.Errorf("status called %q", got)
	}
	if _, err := os.Stat(built); !os.IsNotExist(err) {
		t.Errorf("status wrote the data of the built site: %v", err)
	}

	// The built site takes its data, and then the code of one table changes.
	if out, errs, code := shugo(t, "build", s.root); code != 0 {
		t.Fatalf("build: %d\n%s\n%s", code, out, errs)
	}
	called.take(t)
	s.write(`
-- data/notes.table.ts --
import { appendFileSync } from "node:fs"

export function all() {
  appendFileSync(process.env.SHUGO_TEST_CALLS, "notes\n")
  return [{ id: 1, text: "first" }, { id: 2, text: "second" }]
}`)

	// Development mode copies what the same code gave, and calls the rest.
	d := startDev(t, s.root)
	if page := d.get("/"); !strings.Contains(page, "<li>Apple</li>") || !strings.Contains(page, "2 notes") {
		t.Errorf("the first page: %s", page)
	}
	if got := called.take(t); got != "notes\n" {
		t.Errorf("development mode called %q at its start", got)
	}
	if !strings.Contains(d.stderr.String(), "items: copied from _build/data.db") {
		t.Errorf("development mode did not tell of the copy:\n%s", &d.stderr)
	}
	if rows(t, built, "notes") != 1 {
		t.Error("development mode changed the data of the built site")
	}
	for name, wanted := range map[string]bool{"_dev/dev.json": true, "_build/dev.json": false} {
		if _, err := os.Stat(filepath.Join(s.root, filepath.FromSlash(name))); (err == nil) != wanted {
			t.Errorf("%s: %v", name, err)
		}
	}

	// A change of the source reaches development mode when it is asked to
	// take the data.
	items("Apple", "Cherry")
	if told := d.status(""); len(told.Errors) != 0 || strings.Contains(d.get("/"), "Cherry") {
		t.Errorf("development mode took the data unasked: %+v", told)
	}
	out, errs, code := shugo(t, "update", "-dev", s.root)
	if code != 0 || !strings.Contains(out, "updated development mode") || !strings.Contains(errs, "items all(): 2 rows; 1 added") {
		t.Errorf("update -dev: %d\n%s\n%s", code, out, errs)
	}
	if page := d.get("/"); !strings.Contains(page, "<li>Cherry</li>") {
		t.Errorf("after update -dev: %s", page)
	}
	if got := called.take(t); got != "items\nnotes\n" {
		t.Errorf("update -dev called %q", got)
	}
	if rows(t, built, "items") != 1 {
		t.Error("update -dev changed the data of the built site")
	}

	// The same over HTTP, for one table; and only with POST.
	response, err := http.Post("http://"+d.address+"/_shugo/update?table=items", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	var answer struct {
		Sync   *adapter.Report `json:"sync"`
		Errors []any           `json:"errors"`
	}
	if json.NewDecoder(response.Body).Decode(&answer) != nil || response.StatusCode != http.StatusOK ||
		answer.Sync == nil || len(answer.Sync.Tables) != 1 || answer.Sync.Tables[0].Name != "items" || answer.Errors != nil {
		t.Errorf("POST /_shugo/update?table=items: %d %+v", response.StatusCode, answer)
	}
	response.Body.Close()
	if response, err := http.Get("http://" + d.address + "/_shugo/update"); err != nil || response.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("GET /_shugo/update: %v %v", response, err)
	}
	called.take(t)

	// Asked many times at once, development mode takes the data once for
	// all who asked while it waited to begin.
	t.Setenv("SHUGO_TEST_SLOW", "400")
	var asking sync.WaitGroup
	for range 5 {
		asking.Go(func() {
			response, err := http.Post("http://"+d.address+"/_shugo/update?table=items", "", nil)
			if err != nil {
				t.Error(err)
				return
			}
			response.Body.Close()
			if response.StatusCode != http.StatusOK {
				t.Errorf("asked at once: %d", response.StatusCode)
			}
		})
	}
	asking.Wait()
	t.Setenv("SHUGO_TEST_SLOW", "")
	if got := strings.Count(called.take(t), "items"); got < 1 || got > 2 {
		t.Errorf("5 asking at once called the table %d times", got)
	}

	// While a slow source gives its rows, the status answers as the site
	// stands.
	t.Setenv("SHUGO_TEST_SLOW", "3000")
	taken := make(chan struct{})
	go func() {
		defer close(taken)
		if response, err := http.Post("http://"+d.address+"/_shugo/update?table=items", "", nil); err == nil {
			response.Body.Close()
		}
	}()
	for deadline := time.Now().Add(10 * time.Second); !strings.Contains(called.peek(t), "items"); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the slow taking did not begin")
		}
	}
	if told := d.status(""); len(told.Errors) != 0 {
		t.Errorf("status while the source is slow: %+v", told)
	}
	select {
	case <-taken:
		t.Error("the status waited for the slow source")
	default:
	}

	// Another taking asked for meanwhile waits for the slow one, and so
	// does status once it sees an edit of a table. Neither waits for the
	// other forever.
	t.Setenv("SHUGO_TEST_SLOW", "") // for the takings to come
	next, told := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(next)
		if response, err := http.Post("http://"+d.address+"/_shugo/update", "", nil); err == nil {
			response.Body.Close()
		}
	}()
	time.Sleep(200 * time.Millisecond) // for it to wait before status does
	s.write(`
-- data/notes.table.ts --
import { appendFileSync } from "node:fs"

export function all() {
  appendFileSync(process.env.SHUGO_TEST_CALLS, "notes\n")
  return [{ id: 1, text: "first" }, { id: 2, text: "second" }, { id: 3, text: "third" }]
}`)
	go func() {
		defer close(told)
		if response, err := http.Get("http://" + d.address + "/_shugo/status"); err == nil {
			response.Body.Close()
		}
	}()
	for _, done := range []chan struct{}{taken, next, told} {
		select {
		case <-done:
		case <-time.After(30 * time.Second):
			t.Fatal("the takings and status waited for each other")
		}
	}
	if page := d.get("/"); !strings.Contains(page, "3 notes") {
		t.Errorf("after the edit of a table during a slow taking: %s", page)
	}
	called.take(t)

	// An edit of the code of a table takes that table again, before status
	// answers.
	s.write(`
-- data/items.table.ts --
import { appendFileSync, readFileSync } from "node:fs"

export function all() {
  appendFileSync(process.env.SHUGO_TEST_CALLS, "items\n")
  return JSON.parse(readFileSync(process.env.SHUGO_TEST_SOURCE, "utf8")).map((item) => ({ ...item, title: item.title.toUpperCase() }))
}`)
	if told := d.status(""); len(told.Errors) != 0 {
		t.Errorf("status after an edit of a table: %+v", told)
	}
	if page := d.get("/"); !strings.Contains(page, "<li>CHERRY</li>") {
		t.Errorf("after an edit of a table: %s", page)
	}
	if got := called.take(t); got != "items\n" {
		t.Errorf("an edit of a table called %q", got)
	}

	// A table whose file is gone goes with it.
	s.remove("data/notes.table.ts")
	s.write("-- src/pages/index.svelte --\n<p>no notes</p>")
	if told := d.status(""); len(told.Errors) != 0 {
		t.Errorf("status without notes: %+v", told)
	}
	if !strings.Contains(d.stderr.String(), "notes: its file is gone, and so is the table") {
		t.Errorf("the table of notes stayed:\n%s", &d.stderr)
	}

	if code := d.end(); code != 0 {
		t.Errorf("dev ended with %d:\n%s", code, &d.stderr)
	}
	if out, errs, code := shugo(t, "update", "-dev", s.root); code != 1 || !strings.Contains(errs, "development mode does not run for the project") {
		t.Errorf("update -dev without dev: %d\n%s\n%s", code, out, errs)
	}
	// The data of development mode stays for status, which calls nothing.
	if told, code := status(t, s.root); code != 0 || len(told.Errors) != 0 {
		t.Errorf("status after dev: %d %+v", code, told)
	}
	if got := called.take(t); got != "" {
		t.Errorf("status after dev called %q", got)
	}
	if rows(t, own, "items") != 2 {
		t.Errorf("the data of development mode: %d items", rows(t, own, "items"))
	}
}
