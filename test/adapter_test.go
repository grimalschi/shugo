package test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/grimalschi/shugo/internal/adapter"
	"github.com/grimalschi/shugo/internal/evaluate"
)

// A small source for the tables of the tests: a JSON file of items beside
// its table, each with the moment it changed, and the items deleted since,
// which the source tells of as rows with deleted_at. The table imports it:
// an update bundles the tables anew, so it reads the file as it is then.
const adapterProject = `
-- data/items.json --
{
  "items": [
    { "id": "a", "title": "Apple", "price": 3, "updated_at": "2026-11-20T10:00:00.000Z" },
    { "id": "b", "title": "Bread", "price": 2, "updated_at": "2026-11-20T10:00:00.000Z" },
    { "id": "c", "title": "Cheese", "price": 9, "updated_at": "2026-11-20T10:00:00.000Z" }
  ],
  "deleted": []
}
-- data/after.ts --
// Not a table: code the tables share.
export const after = (moment: Date) => (at: string) => Date.parse(at) > moment.getTime()
-- data/items.table.ts --
import source from "./items.json"
import { after as since_ } from "./after"

export async function all() {
  return source.items
}

export async function since(moment: Date) {
  const { items, deleted } = source as { items: any[]; deleted: { id: string; at: string }[] }
  const after = since_(moment)
  return [
    ...items.filter((item) => after(item.updated_at)),
    ...deleted.filter((one) => after(one.at)).map((one) => ({ id: one.id, deleted_at: one.at })),
  ]
}
-- data/shop/settings.table.ts --
export function all() {
  return [{ id: 1, name: "Corner shop", open: true }]
}
-- src/pages/index.svelte --
<script>
  import { query } from "shugo"
  const shop = query("settings").get(1)
  const items = query("items").order("title").all()
</script>
<h1>{shop.name}</h1>
<ul>{#each items as item}<li>{item.title}</li>{/each}</ul>
-- src/pages/items/[id].svelte --
<script module>
  import { query, page } from "shugo"
  export function getStaticPaths() {
    return query("items").select("id").all().map(({ id }) => ({ params: { id } }))
  }
</script>
<script>
  const item = query("items").get(page.params.id)
</script>
<p>{item.title}: {item.price}</p>
`

// writeSource replaces the items of the source and the deletions it tells of.
func writeSource(s *site, items []map[string]any, deleted []map[string]any) {
	s.t.Helper()
	if deleted == nil {
		deleted = []map[string]any{}
	}
	text, err := json.MarshalIndent(map[string]any{"items": items, "deleted": deleted}, "", "  ")
	if err != nil {
		s.t.Fatal(err)
	}
	s.write("-- data/items.json --\n" + string(text))
}

// syncReport reads a JSON report with what the tables of data/ gave.
func syncReport(t *testing.T, out string) (*evaluate.Report, *adapter.Report) {
	t.Helper()
	var report struct {
		*evaluate.Report
		Sync *adapter.Report `json:"sync"`
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return report.Report, report.Sync
}

func TestAdapter(t *testing.T) {
	s := newSite(t, adapterProject)
	s.store.Close()
	item := func(id, title string, price int, at string) map[string]any {
		return map[string]any{"id": id, "title": title, "price": price, "updated_at": at}
	}
	export := func() {
		t.Helper()
		if out, errs, status := shugo(t, "export", s.root); status != 0 {
			t.Fatalf("export: %s %s", out, errs)
		}
	}

	// A build calls all() of every table before computing the site.
	out, errs, status := shugo(t, "build", "-json", s.root)
	if status != 0 {
		t.Fatalf("build: %d\n%s\n%s", status, out, errs)
	}
	report, synced := syncReport(t, out)
	if report.Pages.Added != 4 || len(synced.Tables) != 2 || synced.Tables[0].Called != "all()" || synced.Tables[0].Added != 3 || synced.Tables[1].Added != 1 {
		t.Fatalf("first build: %+v %+v", report.Pages, synced)
	}
	export()
	if html := s.read("_build/dist/index.html"); !strings.Contains(html, "Corner shop") || !strings.Contains(html, "<li>Cheese</li>") {
		t.Errorf("index: %s", html)
	}

	// Nothing changed: since() gives nothing new, all() of settings the same.
	out, _, _ = shugo(t, "update", "-json", "-since", "last", s.root)
	report, synced = syncReport(t, out)
	if !strings.HasPrefix(synced.Tables[0].Called, "since(2026-11-20T09:59:00") || synced.Tables[1].Called != "all()" || report.Computed.Pages != 0 {
		t.Errorf("nothing changed: %+v %+v", report.Computed, synced)
	}

	// A price changes: since() gives the item, and its page is computed.
	writeSource(s, []map[string]any{
		item("a", "Apple", 3, "2026-11-20T10:00:00.000Z"),
		item("b", "Bread", 4, "2026-11-21T08:00:00.000Z"),
		item("c", "Cheese", 9, "2026-11-20T10:00:00.000Z"),
	}, nil)
	out, _, _ = shugo(t, "update", "-json", "-since", "last", s.root)
	report, synced = syncReport(t, out)
	if synced.Tables[0].Rows != 3 || synced.Tables[0].Changed != 1 || report.Pages.Changed != 1 || report.Computed.Pages != 1 {
		t.Errorf("a price: %+v %+v %+v", report.Pages, report.Computed, synced.Tables[0])
	}
	export()
	if html := s.read("_build/dist/items/b.html"); html != "<p>Bread: 4</p>" {
		t.Errorf("the page of b: %s", html)
	}

	// The moment is the latest updated_at, less a minute; -table chooses.
	writeSource(s, []map[string]any{
		item("a", "Apple", 3, "2026-11-20T10:00:00.000Z"),
		item("b", "Bread", 5, "2026-11-22T08:00:00.000Z"),
		item("c", "Cheese", 9, "2026-11-20T10:00:00.000Z"),
	}, nil)
	out, _, _ = shugo(t, "update", "-json", "-since", "last", "-table", "items", s.root)
	_, synced = syncReport(t, out)
	if len(synced.Tables) != 1 || synced.Tables[0].Called != "since(2026-11-21T07:59:00.000Z)" || synced.Tables[0].Rows != 1 || synced.Tables[0].Changed != 1 {
		t.Errorf("-since last -table items: %+v", synced.Tables)
	}

	// A deletion the source tells of: a row with deleted_at.
	writeSource(s, []map[string]any{
		item("a", "Apple", 3, "2026-11-20T10:00:00.000Z"),
		item("b", "Bread", 5, "2026-11-22T08:00:00.000Z"),
	}, []map[string]any{{"id": "c", "at": "2026-11-22T09:00:00.000Z"}})
	out, _, _ = shugo(t, "update", "-json", "-since", "last", s.root)
	report, synced = syncReport(t, out)
	if synced.Tables[0].Deleted != 1 || synced.Tables[0].Removed != 1 || report.Pages.Removed != 1 {
		t.Errorf("a deletion: %+v %+v", report.Pages, synced.Tables[0])
	}

	// A deletion it does not tell of goes with the next all().
	writeSource(s, []map[string]any{item("a", "Apple", 3, "2026-11-20T10:00:00.000Z")}, nil)
	out, _, _ = shugo(t, "update", "-json", "-since", "last", s.root)
	if report, _ = syncReport(t, out); report.Pages.Removed != 0 {
		t.Errorf("a silent deletion with -since: %+v", report.Pages)
	}
	out, _, _ = shugo(t, "update", "-json", s.root)
	report, synced = syncReport(t, out)
	if synced.Tables[0].Called != "all()" || synced.Tables[0].Removed != 1 || report.Pages.Removed != 1 {
		t.Errorf("a silent deletion with all(): %+v %+v", report.Pages, synced.Tables[0])
	}

	// A moment given as it is, in seconds of Unix time.
	out, _, _ = shugo(t, "update", "-json", "-since", "1795435200", s.root)
	if _, synced = syncReport(t, out); synced.Tables[0].Called != "since(2026-11-23T12:00:00.000Z)" {
		t.Errorf("-since in seconds: %+v", synced.Tables[0])
	}

	// Building again calls all() on every table, including when the source
	// changes a row without advancing its updated_at.
	writeSource(s, []map[string]any{item("a", "Avocado", 3, "2026-11-20T10:00:00.000Z")}, nil)
	out, errs, status = shugo(t, "build", "-json", s.root)
	if status != 0 {
		t.Fatalf("build: %d\n%s\n%s", status, out, errs)
	}
	_, synced = syncReport(t, out)
	if synced == nil || len(synced.Tables) != 2 || synced.Tables[0].Called != "all()" || synced.Tables[0].Changed != 1 || synced.Tables[1].Called != "all()" {
		t.Errorf("sync on a later build: %+v", synced)
	}
	export()
	if html := s.read("_build/dist/items/a.html"); html != "<p>Avocado: 3</p>" {
		t.Errorf("the page after a build: %s", html)
	}

	// Removing a table and changing a page together takes an explicit build
	// to drop the table and publish the changed page.
	if err := os.Remove(filepath.Join(s.root, "data", "shop", "settings.table.ts")); err != nil {
		t.Fatal(err)
	}
	s.write("-- src/pages/index.svelte --\n<h1>Shop</h1>")
	if out, errs, status := shugo(t, "update", s.root); status != 3 || !strings.Contains(errs, "shugo build") {
		t.Fatalf("update after a page change: %d\n%s\n%s", status, out, errs)
	}
	if _, errs, status := shugo(t, "build", s.root); status != 0 || !strings.Contains(errs, "settings: its file is gone, and so is the table") {
		t.Errorf("a file gone: %d %s", status, errs)
	}
	// Shugo keeps the data database of a project with tables in _build/.
	db, err := sql.Open("sqlite", "file:"+filepath.Join(s.root, "_build", "data.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var tables int
	if err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'settings'").Scan(&tables); err != nil || tables != 0 {
		t.Errorf("the table of a file gone: %d %v", tables, err)
	}
}

// Shugo trusts all(): the rows it does not give go, every row when it gives
// an empty list, and their pages with them.
func TestAllRemovesWhatItDoesNotGive(t *testing.T) {
	s := newSite(t, adapterProject)
	s.store.Close()
	if out, errs, status := shugo(t, "build", s.root); status != 0 {
		t.Fatalf("build: %d\n%s\n%s", status, out, errs)
	}
	var many []map[string]any
	for i := range 30 {
		many = append(many, map[string]any{"id": fmt.Sprintf("i%d", i), "title": "Item", "price": i, "updated_at": "2026-11-20T10:00:00.000Z"})
	}
	for _, command := range []string{"update", "build"} {
		for _, rows := range []int{2, 0} {
			writeSource(s, many, nil)
			if out, errs, status := shugo(t, "update", s.root); status != 0 {
				t.Fatalf("update: %d\n%s\n%s", status, out, errs)
			}
			writeSource(s, many[:rows], nil)
			out, errs, status := shugo(t, command, "-json", s.root)
			if status != 0 {
				t.Fatalf("%s with %d rows: %d\n%s\n%s", command, rows, status, out, errs)
			}
			report, synced := syncReport(t, out)
			if items := synced.Tables[0]; items.Called != "all()" || items.Rows != rows || items.Removed != int64(len(many)-rows) || report.Pages.Total != 1+rows {
				t.Errorf("%s with %d rows: %+v, %d pages", command, rows, items, report.Pages.Total)
			}
		}
	}
}

func TestUpdateRejectsUnusableBuildBeforeSync(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*site)
	}{
		{"incompatible compiler revision", func(s *site) {
			var manifest map[string]json.RawMessage
			if err := json.Unmarshal([]byte(s.read("_build/sources.json")), &manifest); err != nil {
				s.t.Fatal(err)
			}
			manifest["revision"] = json.RawMessage(`-1`)
			contents, err := json.Marshal(manifest)
			if err != nil {
				s.t.Fatal(err)
			}
			s.write("-- _build/sources.json --\n" + string(contents))
		}},
		{"missing compiler manifest", func(s *site) {
			s.remove("_build/sources.json")
		}},
		{"incompatible store layout", func(s *site) {
			db, err := sql.Open("sqlite", "file:"+filepath.Join(s.root, "_build", "store.db"))
			if err != nil {
				s.t.Fatal(err)
			}
			defer db.Close()
			if _, err := db.Exec("UPDATE meta SET value = 'obsolete' WHERE name = 'layout'"); err != nil {
				s.t.Fatal(err)
			}
		}},
		{"store from another build", func(s *site) {
			db, err := sql.Open("sqlite", "file:"+filepath.Join(s.root, "_build", "store.db"))
			if err != nil {
				s.t.Fatal(err)
			}
			defer db.Close()
			if _, err := db.Exec("UPDATE meta SET value = 'another build' WHERE name = 'build'"); err != nil {
				s.t.Fatal(err)
			}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := newSite(t, adapterProject)
			s.store.Close()
			if out, errs, status := shugo(t, "build", s.root); status != 0 {
				t.Fatalf("first build: %d\n%s\n%s", status, out, errs)
			}
			test.change(s)
			s.write(`-- data/shop/settings.table.ts --
export function all() {
  return [{ id: 1, name: "New shop", open: true }]
}`)
			if out, errs, status := shugo(t, "update", s.root); status != 3 || !strings.Contains(errs, "shugo build") {
				t.Fatalf("update: %d\n%s\n%s", status, out, errs)
			}
			published, err := sql.Open("sqlite", "file:"+filepath.Join(s.root, "_build", "store.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer published.Close()
			var pages int
			if err := published.QueryRow("SELECT count(*) FROM page").Scan(&pages); err != nil || pages != 4 {
				t.Fatalf("pages after a refused update: %d %v", pages, err)
			}
			db, err := sql.Open("sqlite", "file:"+filepath.Join(s.root, "_build", "data.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			var name string
			if err := db.QueryRow("SELECT name FROM settings WHERE id = 1").Scan(&name); err != nil || name != "Corner shop" {
				t.Fatalf("settings after a refused update: %q %v", name, err)
			}
			if out, errs, status := shugo(t, "build", s.root); status != 0 {
				t.Fatalf("build: %d\n%s\n%s", status, out, errs)
			}
			if out, errs, status := shugo(t, "export", s.root); status != 0 {
				t.Fatalf("export: %d\n%s\n%s", status, out, errs)
			}
			if html := s.read("_build/dist/index.html"); !strings.Contains(html, "<h1>New shop</h1>") {
				t.Errorf("index after the build: %s", html)
			}
		})
	}
}

func TestAdapterMistakes(t *testing.T) {
	s := newSite(t, adapterProject)
	s.store.Close()
	if out, errs, status := shugo(t, "build", s.root); status != 0 {
		t.Fatalf("build: %d\n%s\n%s", status, out, errs)
	}
	mistake := func(want string, arguments ...string) {
		t.Helper()
		out, errs, status := shugo(t, append([]string{"update"}, append(arguments, s.root)...)...)
		if status != 1 || !strings.Contains(errs, want) {
			t.Errorf("shugo update %v: %d\n%s\n%s", arguments, status, out, errs)
		}
	}
	mistake("-table nope: there is no table nope, no nope.table.ts in data/; the tables are items, settings", "-table", "nope")
	mistake("-since yesterday: say last", "-since", "yesterday")

	settings := "-- data/shop/settings.table.ts --\n"
	s.write(settings + `export function all() { throw new Error("source unavailable") }`)
	mistake("source unavailable", "-json")
	s.write(settings + "export function all() { return [{ id: 1 }] }\nexport function sinse() { return [] }")
	mistake("data/shop/settings.table.ts exports sinse: a table exports all() and since(moment) only")
	s.write(settings + "export function all() { return [{ id: 1 }] }\nexport function since() { return [] }")
	mistake("data/shop/settings.table.ts has since(), so every row it gives has updated_at; the row 1 has none")
	s.write(settings + "export function all() { return [{ id: 1, open: true }, { id: 2, open: \"yes\" }] }")
	mistake("data/shop/settings.table.ts: open is a boolean in one row and a string in the row 2")
	s.write(settings + "export function all() { return [{ name: \"no id\" }] }")
	mistake("data/shop/settings.table.ts: a row has no id")
	s.write(settings + "export function all() { return [{ id: 1, name: \"Shop\" }] }")

	// A table is a file whose name ends with .table.ts, wherever it lies in
	// data/; any other module there is code the tables share. Two files of
	// one table are a mistake.
	mistake("-table after: there is no table after", "-table", "after")
	s.write("-- data/more/items.table.ts --\nexport function all() { return [] }")
	mistake("data/items.table.ts and data/more/items.table.ts are both the table items: a table has one file")
	if err := os.RemoveAll(filepath.Join(s.root, "data", "more")); err != nil {
		t.Fatal(err)
	}

	// The setting that named the database is called database now.
	old := newSite(t, "-- shugo.json --\n{ \"data\": \"data/site.db\" }\n-- src/pages/index.svelte --\n<p>hi</p>")
	old.store.Close()
	if _, errs, status := shugo(t, "update", old.root); status == 0 || !strings.Contains(errs, `"data" is called "database" now`) {
		t.Errorf("the old setting: %d %s", status, errs)
	}

	// Without data/, -since and -table have nothing to choose.
	plain := newSite(t, "-- src/pages/index.svelte --\n<p>hi</p>")
	plain.store.Close()
	if out, errs, status := shugo(t, "build", plain.root); status != 0 {
		t.Fatalf("build: %d\n%s\n%s", status, out, errs)
	}
	if _, errs, status := shugo(t, "update", "-since", "last", plain.root); status == 0 || !strings.Contains(errs, "the project has none") {
		t.Errorf("-since without data/: %d %s", status, errs)
	}
}

// An update that starts while another runs waits for it to end.
func TestUpdateWaitsForAnother(t *testing.T) {
	s := newSite(t, "-- src/pages/index.svelte --\n<p>hi</p>")
	s.store.Close()
	if _, errs, status := shugo(t, "build", s.root); status != 0 {
		t.Fatal(errs)
	}
	// The lock is held as a running update holds it.
	db, err := sql.Open("sqlite", "file:"+filepath.Join(s.root, "_build", "update.lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	ctx := context.Background()
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(ctx, "BEGIN EXCLUSIVE"); err != nil {
		t.Fatal(err)
	}
	done := make(chan string, 1)
	go func() {
		_, errs, _ := shugo(t, "update", s.root)
		done <- errs
	}()
	select {
	case errs := <-done:
		t.Fatalf("the update did not wait: %s", errs)
	case <-time.After(300 * time.Millisecond):
	}
	conn.ExecContext(ctx, "ROLLBACK")
	conn.Close()
	select {
	case errs := <-done:
		if !strings.Contains(errs, "another update of the project is running: waiting for it to end") {
			t.Errorf("the update said: %s", errs)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the update did not go on once the other ended")
	}
}

// Tables that give their rows one at a time, as a source gives them page by
// page: an async generator, a generator, a promise of rows to come.
const streamProject = `
-- data/stream.table.ts --
// The rows come a page at a time; the last page brings a field the others
// did not have.
const at = (day: number) => ` + "`2026-11-${day}T10:00:00.000Z`" + `
async function* pages() {
  for (let page = 0; page < 3; page++) {
    await new Promise((resolve) => setTimeout(resolve, 1))
    yield { id: page * 2, name: "Row " + page * 2, updated_at: at(20) }
    yield { id: page * 2 + 1, name: "Row " + (page * 2 + 1), updated_at: at(20), ...(page === 2 ? { note: "late" } : {}) }
  }
}
export const all = () => pages()
export async function* since(moment: Date) {
  yield { id: 1, name: "One", updated_at: at(21) }
  yield { id: 4, deleted_at: at(21) }
}
-- data/walk.table.ts --
// A generator, as iterate() of SQLite is.
export function* all() {
  yield { id: "x", n: 1 }
  yield { id: "y", n: 2 }
}
-- data/later.table.ts --
export async function all() {
  return (async function* () {
    yield { id: 1, title: "Later" }
  })()
}
-- src/pages/index.svelte --
<script>
  import { query } from "shugo"
  const rows = query("stream").order("id").all()
  const walked = query("walk").count()
  const later = query("later").get(1)
</script>
<ul>{#each rows as row}<li>{row.name}{row.note ? ", " + row.note : ""}</li>{/each}</ul>
<p>{walked} {later.title}</p>
`

func TestAdapterStreams(t *testing.T) {
	for _, runtime := range []string{"bun", "node"} {
		t.Run(runtime, func(t *testing.T) {
			s := newSite(t, streamProject+"-- shugo.json --\n{ \"runtime\": \""+runtime+"\" }\n")
			s.store.Close()
			table := func(synced *adapter.Report, name string) adapter.TableReport {
				t.Helper()
				for _, one := range synced.Tables {
					if one.Name == name {
						return one
					}
				}
				t.Fatalf("no table %s in %+v", name, synced)
				return adapter.TableReport{}
			}
			index := func() string {
				t.Helper()
				if out, errs, status := shugo(t, "export", s.root); status != 0 {
					t.Fatalf("export: %s %s", out, errs)
				}
				return s.read("_build/dist/index.html")
			}

			out, errs, status := shugo(t, "build", "-json", s.root)
			if status != 0 {
				t.Fatalf("build: %d\n%s\n%s", status, out, errs)
			}
			_, synced := syncReport(t, out)
			if stream, walk, later := table(synced, "stream"), table(synced, "walk"), table(synced, "later"); stream.Rows != 6 || stream.Added != 6 || walk.Added != 2 || later.Added != 1 {
				t.Errorf("first build: %+v", synced.Tables)
			}
			html := index()
			for _, want := range []string{"<li>Row 0</li>", "<li>Row 4</li>", "<li>Row 5, late</li>", "<p>2 Later</p>"} {
				if !strings.Contains(html, want) {
					t.Errorf("no %s in %s", want, html)
				}
			}

			// since() yields a change and a deletion.
			out, _, _ = shugo(t, "update", "-json", "-since", "last", "-table", "stream", s.root)
			_, synced = syncReport(t, out)
			if stream := table(synced, "stream"); stream.Rows != 1 || stream.Deleted != 1 || stream.Changed != 1 || stream.Removed != 1 {
				t.Errorf("since: %+v", stream)
			}
			if html := index(); !strings.Contains(html, "<li>One</li>") || strings.Contains(html, "Row 4") {
				t.Errorf("after since: %s", html)
			}

			// What goes wrong in the middle of a stream stops the update, and
			// the data stays as it was.
			mistake := func(code, want string) {
				t.Helper()
				s.write("-- data/walk.table.ts --\n" + code)
				out, errs, status := shugo(t, "update", s.root)
				if status == 0 || !strings.Contains(errs, want) {
					t.Errorf("%s: %d\n%s\n%s", code, status, out, errs)
				}
			}
			mistake("export function* all() { yield { id: 1 }; yield { id: 1 } }", "data/walk.table.ts: two rows have the id 1")
			mistake("export async function* all() { yield { id: 1 }; yield { id: 1, deleted_at: new Date() } }", "data/walk.table.ts: two rows have the id 1")
			mistake("export async function* all() { yield { id: 1, n: 1 }; yield { id: 2, n: \"two\" } }", "data/walk.table.ts: n is a number in one row and a string in the row 2")
			mistake("export function all() { return 5 }", "data/walk.table.ts: all() returned number, not rows")
			mistake("export function all() { return [1, 2].map(async (id) => ({ id })) }", "data/walk.table.ts: all() gave a promise, not a row")
			mistake("export async function* all() { yield { id: \"x\", n: 7 }; throw new Error(\"the source went away\") }", "the source went away")
			if html := index(); !strings.Contains(html, "<p>2 Later</p>") {
				t.Errorf("the data after the mistakes: %s", html)
			}
		})
	}
}
