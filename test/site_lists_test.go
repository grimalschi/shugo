package test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/grimalschi/shugo/internal/project"
	"github.com/grimalschi/shugo/internal/server"
	"github.com/grimalschi/shugo/internal/store"
)

// A shop whose lists have every kind of route: pages and files, parameters,
// rests that take nothing or several parts, a route without pages, and the
// page for missing addresses and an SPA, which are not listed. lists.json
// writes what site.routes() and site.paths() give the code of the site.
const listsProject = `
-- src/pages/index.svelte --
<h1>Shop</h1>
-- src/pages/404.svelte --
<p>Nothing here</p>
-- src/pages/admin.spa.svelte --
<p>Administration</p>
-- src/pages/bulk/[id].svelte --
<script module>
  export const getStaticPaths = () => Array.from({ length: 1005 }, (_, i) => ({ params: { id: String(i).padStart(4, "0") } }))
</script>
<p>Bulk</p>
-- src/pages/items/[slug].svelte --
<script module>
  export const getStaticPaths = () => ["éclair", "cup", "jug"].map((slug) => ({ params: { slug } }))
</script>
<p>Item</p>
-- src/pages/docs/[...path].svelte --
<script module>
  export const getStaticPaths = () => [{ params: {} }, { params: { path: "one/two" } }]
</script>
<p>Docs</p>
-- src/pages/none/[slug].svelte --
<script module>
  export const getStaticPaths = () => []
</script>
<p>None</p>
-- src/pages/variants/[id].json.ts --
export const getStaticPaths = () => [{ params: { id: "cup" } }]
export const GET = () => "{}"
-- src/pages/lists.json.ts --
import { site } from "shugo"

export const GET = () => JSON.stringify({
  routes: site.routes(),
  paths: Object.fromEntries(site.routes().map(({ route }) => [route, site.paths(route)])),
})
`

// listedBy runs shugo site with -json and reads what it tells into into.
func listedBy(t *testing.T, into any, arguments ...string) {
	t.Helper()
	out, errs, status := shugo(t, append([]string{"site", "-json"}, arguments...)...)
	if status != 0 {
		t.Fatalf("shugo site %s: %d %s", strings.Join(arguments, " "), status, errs)
	}
	if err := json.Unmarshal([]byte(out), into); err != nil {
		t.Fatalf("shugo site %s: %v\n%s", strings.Join(arguments, " "), err, out)
	}
}

// shugo site tells the routes of the built site and the paths of their pages
// as site.routes() and site.paths() give them to its code, the paths in
// portions. It reads a built site without its sources, as serve does.
func TestSiteCommand(t *testing.T) {
	s := newSite(t, listsProject)
	s.build()
	var own struct {
		Routes []server.Route
		Paths  map[string][]server.Path
	}
	if err := json.Unmarshal([]byte(s.page("/lists.json")), &own); err != nil {
		t.Fatal(err)
	}
	s.store.Close()
	if err := os.RemoveAll(filepath.Join(s.root, "src")); err != nil {
		t.Fatal(err)
	}
	wantRoutes := []server.Route{
		{Route: "/", File: "src/pages/index.svelte", Count: 1},
		{Route: "/bulk/[id]", File: "src/pages/bulk/[id].svelte", Count: 1005},
		{Route: "/docs/[...path]", File: "src/pages/docs/[...path].svelte", Count: 2},
		{Route: "/items/[slug]", File: "src/pages/items/[slug].svelte", Count: 3},
		{Route: "/lists.json", File: "src/pages/lists.json.ts", Count: 1},
		{Route: "/none/[slug]", File: "src/pages/none/[slug].svelte", Count: 0},
		{Route: "/variants/[id].json", File: "src/pages/variants/[id].json.ts", Count: 1},
	}
	if !reflect.DeepEqual(own.Routes, wantRoutes) {
		t.Fatalf("site.routes(): %+v", own.Routes)
	}
	var routes []server.Route
	if listedBy(t, &routes, s.root); !reflect.DeepEqual(routes, wantRoutes) {
		t.Errorf("routes: %+v", routes)
	}
	// Every route, whole, as the code of the site reads it.
	for _, route := range wantRoutes {
		var got server.Paths
		listedBy(t, &got, "-route", route.Route, s.root)
		want := own.Paths[route.Route]
		if route.Count > server.MaxPaths {
			want = want[:server.MaxPaths]
		}
		if len(got.Paths) != len(want) || got.HasMore != (route.Count > server.MaxPaths) || (len(want) > 0 && !reflect.DeepEqual(got.Paths, want)) {
			t.Errorf("%s: %d paths, more %v, want %d: %+v", route.Route, len(got.Paths), got.HasMore, len(want), got.Paths[:min(len(got.Paths), 3)])
		}
	}
	// Portions go on after the last path of the one before.
	for _, c := range []struct {
		arguments []string
		paths     []server.Path
		more      bool
	}{
		{[]string{"-route", "/items/[slug]", "-limit", "2"}, []server.Path{{Path: "/items/cup", Params: map[string]string{"slug": "cup"}}, {Path: "/items/jug", Params: map[string]string{"slug": "jug"}}}, true},
		{[]string{"-route", "/items/[slug]", "-after", "/items/jug", "-limit", "2"}, []server.Path{{Path: "/items/éclair", Params: map[string]string{"slug": "éclair"}}}, false},
		{[]string{"-route", "/items/[slug]", "-after", "/items/éclair"}, []server.Path{}, false},
		{[]string{"-route", "/docs/[...path]"}, []server.Path{{Path: "/docs", Params: map[string]string{}}, {Path: "/docs/one/two", Params: map[string]string{"path": "one/two"}}}, false},
		{[]string{"-route", "/none/[slug]"}, []server.Path{}, false},
		{[]string{"-route", "/variants/[id].json"}, []server.Path{{Path: "/variants/cup.json", Params: map[string]string{"id": "cup"}}}, false},
		{[]string{"-route", "/bulk/[id]", "-after", "/bulk/0999"}, []server.Path{
			{Path: "/bulk/1000", Params: map[string]string{"id": "1000"}}, {Path: "/bulk/1001", Params: map[string]string{"id": "1001"}},
			{Path: "/bulk/1002", Params: map[string]string{"id": "1002"}}, {Path: "/bulk/1003", Params: map[string]string{"id": "1003"}},
			{Path: "/bulk/1004", Params: map[string]string{"id": "1004"}},
		}, false},
	} {
		var got server.Paths
		if listedBy(t, &got, append(c.arguments, s.root)...); !reflect.DeepEqual(got, server.Paths{Paths: c.paths, HasMore: c.more}) {
			t.Errorf("%v: %+v", c.arguments, got)
		}
	}

	// In words, for people and agents.
	var words strings.Builder
	words.WriteString("1013 pages in 7 routes\n")
	for _, r := range wantRoutes {
		fmt.Fprintf(&words, "  %-19s  %s", r.Route, r.File)
		if r.Count != 1 || strings.Contains(r.Route, "[") {
			fmt.Fprintf(&words, ", %d page", r.Count)
			if r.Count != 1 {
				words.WriteString("s")
			}
		}
		words.WriteString("\n")
	}
	if out, errs, status := shugo(t, "site", s.root); status != 0 || out != words.String() {
		t.Errorf("routes in words: %d %s\n%s", status, errs, out)
	}
	if out, _, _ := shugo(t, "site", "-route", "/items/[slug]", "-limit", "2", s.root); out != "/items/cup\n/items/jug\nand more: -after /items/jug\n" {
		t.Errorf("paths in words: %q", out)
	}

	// A question there is no answer to is told why, and the command line
	// that asks it is rejected.
	for _, c := range []struct {
		arguments []string
		says      string
	}{
		{[]string{"-route", "/unknown"}, `the site has no route "/unknown"; the routes are named as their files name them: /, /bulk/[id], /docs/[...path]`},
		{[]string{"-route", "/admin"}, "/admin is an SPA"},
		{[]string{"-route", "/404"}, "/404 is the page for missing addresses"},
		{[]string{"-route", "/items/[slug]", "-limit", "0"}, "from 1 to 1000; got 0"},
		{[]string{"-route", "/items/[slug]", "-limit", "1001"}, "from 1 to 1000; got 1001"},
		{[]string{"-route", "/items/[slug]", "-after", "cup"}, `starts with a slash; got "cup"`},
		{[]string{"-after", "/items/cup"}, "name the route with -route"},
		{[]string{"-limit", "some"}, `invalid value "some" for flag -limit`},
		{[]string{"-pages", "/"}, "does not take -pages"},
	} {
		if _, errs, status := shugo(t, append(append([]string{"site"}, c.arguments...), s.root)...); status != 2 || !strings.Contains(errs, c.says) {
			t.Errorf("%v: %d %s", c.arguments, status, errs)
		}
	}
	if _, errs, status := shugo(t, "site", t.TempDir()); status != 1 || !strings.Contains(errs, "run `shugo build` first") {
		t.Errorf("a folder without a site: %d %s", status, errs)
	}
}

// shugo site -dev tells the lists of the site of development mode, as it is
// shown: the last one computed whole. It reads beside a running development
// mode and never waits for it, and goes on reading after it has stopped.
func TestSiteCommandOfDevelopmentMode(t *testing.T) {
	const items = `
-- src/pages/items/[id].svelte --
<script module>
  import { query } from "shugo"
  export const getStaticPaths = () => query("items").select("id").all().map(({ id }) => ({ params: { id } }))
</script>
<p>Item</p>`
	s := newSite(t, devProject+items)
	s.store.Close()
	outside := t.TempDir()
	source := filepath.Join(outside, "items.json")
	write := func(json string) {
		t.Helper()
		if err := os.WriteFile(source, []byte(json), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(`[{"id":"a","title":"Apple"},{"id":"b","title":"Pear"}]`)
	t.Setenv("SHUGO_TEST_CALLS", filepath.Join(outside, "calls"))
	t.Setenv("SHUGO_TEST_SOURCE", source)
	t.Setenv("SHUGO_TEST_SLOW", "")
	if _, errs, status := shugo(t, "site", "-dev", s.root); status != 1 || !strings.Contains(errs, "development mode has computed no site yet") {
		t.Errorf("before development mode: %d %s", status, errs)
	}
	d := startDev(t, s.root)
	d.get("/") // waits for the first update
	want := func(ids ...string) {
		t.Helper()
		var got server.Paths
		listedBy(t, &got, "-dev", "-route", "/items/[id]", s.root)
		var paths []string
		for _, p := range got.Paths {
			paths = append(paths, p.Path)
		}
		var wanted []string
		for _, id := range ids {
			wanted = append(wanted, "/items/"+id)
		}
		if !reflect.DeepEqual(paths, wanted) {
			t.Errorf("paths: %v, want %v", paths, wanted)
		}
	}
	want("a", "b")

	// An update under way holds the store; the lists are read all the same,
	// of the site as it was before.
	db, err := sql.Open("sqlite", filepath.Join(s.root, project.Dev, store.Filename))
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(context.Background(), "BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(context.Background(), "DELETE FROM page WHERE path = '/items/a'"); err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	want("a", "b")
	if took := time.Since(started); took > 3*time.Second {
		t.Errorf("the lists waited for an update: %v", took)
	}
	conn.ExecContext(context.Background(), "ROLLBACK")
	conn.Close()
	db.Close()

	// A mistake leaves the site as it was, and its lists with it.
	s.write("-- src/pages/items/[id].svelte --\n<h1>Item</div>")
	if told := d.status(""); len(told.Errors) == 0 {
		t.Fatal("the mistake is not told")
	}
	want("a", "b")
	s.write(items)
	if told := d.status(""); len(told.Errors) != 0 {
		t.Fatalf("the mistake is mended, and still told: %+v", told.Errors)
	}
	write(`[{"id":"a","title":"Apple"},{"id":"b","title":"Pear"},{"id":"c","title":"Plum"}]`)
	if _, errs, code := shugo(t, "update", "-dev", s.root); code != 0 {
		t.Fatalf("update -dev: %d %s", code, errs)
	}
	want("a", "b", "c")
	if code := d.end(); code != 0 {
		t.Fatalf("dev ended with %d", code)
	}
	want("a", "b", "c")
	if _, errs, status := shugo(t, "site", s.root); status != 1 || !strings.Contains(errs, "run `shugo build` first") {
		t.Errorf("the built site, which there is none of: %d %s", status, errs)
	}
}

// Development mode whose first update failed has no site to list.
func TestSiteCommandWithoutASiteOfDevelopmentMode(t *testing.T) {
	s := newSite(t, "-- src/pages/index.svelte --\n<h1>Shop</div>")
	s.store.Close()
	d := startDev(t, s.root)
	if told := d.status(""); len(told.Errors) == 0 {
		t.Fatal("the mistake is not told")
	}
	if _, errs, status := shugo(t, "site", "-dev", s.root); status != 1 || !strings.Contains(errs, "development mode has computed no site yet") {
		t.Errorf("%d %s", status, errs)
	}
}
