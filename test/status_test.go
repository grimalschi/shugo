package test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/grimalschi/shugo/internal/cli"
	"github.com/grimalschi/shugo/internal/project"
)

// status runs `shugo status -json` with the arguments and returns what it told.
func status(t *testing.T, arguments ...string) (cli.Status, int) {
	t.Helper()
	out, errs, code := shugo(t, append([]string{"status", "-json"}, arguments...)...)
	var told cli.Status
	if err := json.Unmarshal([]byte(out), &told); err != nil {
		t.Fatalf("status %v: %v\n%s\n%s", arguments, err, out, errs)
	}
	return told, code
}

// routesOf names the routes of a status with their pages: "/products/[slug] 3 /products/cup /products/jug".
func routesOf(told cli.Status) []string {
	var out []string
	for _, r := range told.Pages {
		out = append(out, fmt.Sprintf("%s %s %d %s", r.Route, r.File, r.Count, strings.Join(r.Paths, " ")))
	}
	return out
}

// The status tells how the site stands with the files and the data as they
// are when it is asked: it brings the site up to date first.
func TestStatus(t *testing.T) {
	s := newShop(t)
	s.store.Close() // the commands open the store themselves

	told, code := status(t, s.root)
	if code != 0 || len(told.Errors) != 0 || len(told.Warnings) != 0 || told.Pages != nil {
		t.Errorf("a site that builds: %d %+v", code, told)
	}
	if out, _, code := shugo(t, "status", s.root); code != 0 || out != "ok\n" {
		t.Errorf("in words: %d %q", code, out)
	}

	// Every page, by route, with the file of the route.
	told, _ = status(t, "-pages", "/", s.root)
	want := []string{
		"/ src/pages/index.svelte 1 /",
		"/about src/pages/about.svelte 1 /about",
		"/products/[slug] src/pages/products/[slug].svelte 3 /products/cup /products/jug /products/tray",
	}
	if got := routesOf(told); !slices.Equal(got, want) {
		t.Errorf("pages:\n got %q\nwant %q", got, want)
	}
	told, _ = status(t, "-pages", "jug", s.root)
	if got := routesOf(told); !slices.Equal(got, []string{"/products/[slug] src/pages/products/[slug].svelte 1 /products/jug"}) {
		t.Errorf("pages with jug: %q", got)
	}
	if told, _ = status(t, "-pages", "nothing", s.root); told.Pages == nil || len(told.Pages) != 0 {
		t.Errorf("no page found is an empty list: %#v", told.Pages)
	}
	out, _, _ := shugo(t, "status", "-pages", "/", s.root)
	if want := "ok\npages: 5 in 3 routes\n" +
		"  /                 src/pages/index.svelte\n" +
		"  /about            src/pages/about.svelte\n" +
		"  /products/[slug]  src/pages/products/[slug].svelte, 3 pages\n" +
		"    /products/cup\n    /products/jug\n    /products/tray\n"; out != want {
		t.Errorf("pages in words:\n got %q\nwant %q", out, want)
	}

	// A row of the data is in the answer at once.
	s.sql(`INSERT INTO products VALUES ('pot', 'Pot', 3, '', 4)`)
	told, _ = status(t, "-pages", "pot", s.root)
	if got := routesOf(told); !slices.Equal(got, []string{"/products/[slug] src/pages/products/[slug].svelte 1 /products/pot"}) {
		t.Errorf("a new product: %q", got)
	}

	// An error in getStaticPaths: its place and what was computed, and no
	// list of pages that is no longer true.
	page := s.read("src/pages/products/[slug].svelte")
	s.write("-- src/pages/products/[slug].svelte --\n" + strings.Replace(page,
		"export const getStaticPaths = () =>", `export const getStaticPaths = () => { throw new Error("no products today") }
export const unused = () =>`, 1))
	told, code = status(t, "-pages", "/", s.root)
	if code != 1 || len(told.Errors) != 1 || told.Pages != nil {
		t.Fatalf("a failing getStaticPaths: %d %+v", code, told)
	}
	got := told.Errors[0]
	if got.File != "src/pages/products/[slug].svelte" || got.Line != 3 || got.Column == 0 ||
		!strings.Contains(got.Message, "no products today") || got.While != "getStaticPaths of src/pages/products/[slug].svelte" {
		t.Errorf("the error: %+v", got)
	}
	out, _, code = shugo(t, "status", "-pages", "/", s.root)
	if code != 1 || !strings.HasPrefix(out, "error: no products today\n  while computing getStaticPaths of src/pages/products/[slug].svelte\n  at src/pages/products/[slug].svelte:3:") ||
		!strings.Contains(out, "     3 | export const getStaticPaths") || !strings.HasSuffix(out, "pages: not known while an error stops the site\n") {
		t.Errorf("the error in words: %d\n%s", code, out)
	}

	// A mistake of the compiler, at its place, and the warnings of the
	// files as they are once they compile.
	s.write("-- src/pages/products/[slug].svelte --\n" + page)
	s.write("-- src/pages/broken.svelte --\n<main>\n  <p>café!</div>\n</main>")
	told, code = status(t, s.root)
	if want := (cli.Problem{File: "src/pages/broken.svelte", Line: 2, Column: 11, Message: "`</div>` attempted to close an element that was not open https://svelte.dev/e/element_invalid_closing_tag"}); code != 1 || len(told.Errors) != 1 || !reflect.DeepEqual(told.Errors[0], want) {
		t.Errorf("a mistake:\n got %d %+v\nwant %+v", code, told, want)
	}
	s.write(`-- src/pages/broken.svelte --
<main>
  <img src="/a.png">
</main>`)
	for range 2 { // the second time, the project is not compiled again
		told, code = status(t, s.root)
		if code != 0 || len(told.Errors) != 0 || len(told.Warnings) != 1 {
			t.Fatalf("a warning: %d %+v", code, told)
		}
		if got := told.Warnings[0]; got.File != "src/pages/broken.svelte" || got.Line != 2 || got.Column != 3 || !strings.Contains(got.Message, "alt attribute") {
			t.Errorf("the warning: %+v", got)
		}
	}
	if out, _, _ := shugo(t, "status", s.root); !strings.HasPrefix(out, "ok\nwarning: src/pages/broken.svelte:2:3: `<img>` element should have an alt attribute") {
		t.Errorf("a warning in words: %s", out)
	}
}

// A route with many pages gives the first of them and tells how many it has.
func TestStatusOfManyPages(t *testing.T) {
	s := newSite(t, `
-- src/pages/n/[n].svelte --
<script module>
export const getStaticPaths = () => Array.from({ length: 150 }, (_, i) => ({ params: { n: String(i).padStart(3, "0") } }))
</script>
<p>page</p>`)
	s.store.Close()
	told, code := status(t, "-pages", "/", s.root)
	if code != 0 || len(told.Pages) != 1 {
		t.Fatalf("%d %+v", code, told)
	}
	r := told.Pages[0]
	if r.Route != "/n/[n]" || r.Count != 150 || len(r.Paths) != 100 || r.Paths[0] != "/n/000" || r.Paths[99] != "/n/099" {
		t.Errorf("the route: %s %d %d %q…%q", r.Route, r.Count, len(r.Paths), r.Paths[0], r.Paths[len(r.Paths)-1])
	}
	if out, _, _ := shugo(t, "status", "-pages", "/n/14", s.root); out != "ok\npages with \"/n/14\" in the address: 10 in 1 route\n"+
		"  /n/[n]  src/pages/n/[n].svelte, 10 pages\n"+
		"    /n/140\n    /n/141\n    /n/142\n    /n/143\n    /n/144\n    /n/145\n    /n/146\n    /n/147\n    /n/148\n    /n/149\n" {
		t.Errorf("in words: %q", out)
	}
	if out, _, _ := shugo(t, "status", "-pages", "/", s.root); !strings.HasSuffix(out, "    /n/099\n    and 50 more\n") {
		t.Errorf("the rest in words: %s", out)
	}
}

func TestStatusOfSpaScreens(t *testing.T) {
	s := newSite(t, `
-- src/pages/index.svelte --
<h1>Home</h1>
-- src/pages/area/portal.spa.svelte --
<h1>Portal</h1>
-- src/pages/shop.spa/index.svelte --
<h1>Shop</h1>
<style>h1 { color: red }</style>
-- src/pages/shop.spa/items/[id].svelte --
<h1>Item</h1>
`)
	s.store.Close()
	if told, code := status(t, s.root); code != 0 || told.SpaScreens != nil {
		t.Fatalf("status without -pages: %d %+v", code, told)
	}

	told, code := status(t, "-pages", "/", s.root)
	want := []cli.SpaScreen{
		{File: "src/pages/area/portal.spa.svelte", Route: "/area/portal", Spa: "/area/portal", AssetsPrefix: "/_assets/spa/area~2fportal/"},
		{File: "src/pages/shop.spa/index.svelte", Route: "/shop", Spa: "/shop", AssetsPrefix: "/_assets/spa/shop/"},
		{File: "src/pages/shop.spa/items/[id].svelte", Route: "/shop/items/[id]", Spa: "/shop", AssetsPrefix: "/_assets/spa/shop/"},
	}
	if code != 0 || !slices.Equal(told.SpaScreens, want) {
		t.Fatalf("SPA screens: %d %+v, want %+v", code, told.SpaScreens, want)
	}
	pages := []string{
		"/ src/pages/index.svelte 1 /",
		"/area/portal src/pages/area/portal.spa.svelte 1 /area/portal",
		"/shop src/pages/shop.spa 1 /shop",
	}
	if got := routesOf(told); !slices.Equal(got, pages) {
		t.Errorf("pages: %q, want %q", got, pages)
	}

	told, code = status(t, "-pages", "/shop/items/", s.root)
	if code != 0 || len(told.Pages) != 0 || !slices.Equal(told.SpaScreens, want[2:]) {
		t.Errorf("status filtered by screen pattern: %d %+v", code, told)
	}

	d := startDev(t, s.root)
	if told := d.status("?pages=/"); !slices.Equal(told.SpaScreens, want) {
		t.Errorf("development mode SPA screens: %+v, want %+v", told.SpaScreens, want)
	}
	document := d.get("/shop")
	prefix := regexp.QuoteMeta(want[1].AssetsPrefix)
	for _, pattern := range []string{`href="(` + prefix + `[^"/]+\.css)"`, `src="(` + prefix + `[^"/]+\.js)"`} {
		link := regexp.MustCompile(pattern).FindStringSubmatch(document)
		if link == nil {
			t.Fatalf("development mode SPA document has no asset matching %s: %s", pattern, document)
		}
		if asset := d.get(link[1]); asset == "" {
			t.Errorf("development mode SPA asset is empty: %s", link[1])
		}
	}
}

// development is `shugo dev` running for a project in the test.
type development struct {
	t       *testing.T
	address string
	stop    context.CancelFunc
	done    chan int
	stdout  bytes.Buffer
	stderr  bytes.Buffer
}

// startDev runs `shugo dev` for the project at root until the test ends,
// once it has told where it answers.
func startDev(t *testing.T, root string) *development {
	t.Helper()
	return startDevWithArgs(t, root, root)
}

func startDevWithArgs(t *testing.T, root string, options ...string) *development {
	t.Helper()
	ctx, stop := context.WithCancel(context.Background())
	d := &development{t: t, stop: stop, done: make(chan int, 1)}
	arguments := append([]string{"dev", "-addr", "127.0.0.1:0"}, options...)
	if runtime := os.Getenv("SHUGO_RUNTIME"); runtime != "" {
		arguments = append(arguments, "-runtime", runtime)
	}
	go func() { d.done <- cli.Run(ctx, arguments, &d.stdout, &d.stderr) }()
	t.Cleanup(func() { d.end() })
	note := filepath.Join(root, project.Dev, "dev.json")
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(20 * time.Millisecond) {
		if written, err := os.ReadFile(note); err == nil {
			var told struct{ Address string }
			if json.Unmarshal(written, &told) == nil && told.Address != "" {
				d.address = told.Address
				return d
			}
		}
		select {
		case code := <-d.done:
			t.Fatalf("dev ended with %d:\n%s\n%s", code, &d.stdout, &d.stderr)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("dev did not tell where it answers")
		}
	}
}

// end stops development mode and returns its exit status.
func (d *development) end() int {
	d.stop()
	select {
	case code := <-d.done:
		d.done <- code // for another call
		return code
	case <-time.After(time.Minute):
		d.t.Fatal("dev did not stop")
		return -1
	}
}

// status asks development mode at /_shugo/status.
func (d *development) status(query string) cli.Status {
	d.t.Helper()
	response, err := http.Get("http://" + d.address + "/_shugo/status" + query)
	if err != nil {
		d.t.Fatal(err)
	}
	defer response.Body.Close()
	var told cli.Status
	if err := json.NewDecoder(response.Body).Decode(&told); err != nil || response.StatusCode != http.StatusOK ||
		response.Header.Get("Content-Type") != "application/json" || response.Header.Get("Shugo-Dev") == "" {
		d.t.Fatalf("status%s: %d %v %v", query, response.StatusCode, response.Header, err)
	}
	return told
}

// Development mode answers how the site stands at /_shugo/status, for the
// files and the data as they are when it is asked: a file written a moment
// before is in the answer, whether or not the watcher has seen it yet.
func TestStatusFromDevelopmentMode(t *testing.T) {
	s := newShop(t)
	s.store.Close()
	d := startDev(t, s.root)
	// Development mode tells where it answers before its first update ends,
	// and a request waits for that update: the store holds no site before.
	response, err := http.Get("http://" + d.address + "/about")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusOK || !strings.Contains(string(body), "<h1>About</h1>") {
		t.Errorf("a page asked for at once: %d %s", response.StatusCode, body)
	}
	if told := d.status(""); len(told.Errors) != 0 || told.Pages != nil {
		t.Errorf("the first status: %+v", told)
	}
	for _, step := range []struct {
		files, query string
		errors       int
		pages        []string
	}{
		{"-- src/pages/about.svelte --\n<h1>About</div>", "", 1, nil},
		{"-- src/pages/about.svelte --\n<h1>About us</h1>", "?pages=about", 0, []string{"/about src/pages/about.svelte 1 /about"}},
		{"-- src/pages/team.svelte --\n<h1>Team</h1>", "?pages=team", 0, []string{"/team src/pages/team.svelte 1 /team"}},
	} {
		s.write(step.files)
		told := d.status(step.query)
		if len(told.Errors) != step.errors || !slices.Equal(routesOf(told), step.pages) {
			t.Errorf("after %q: %+v", step.files, told)
		}
	}
	s.sql(`INSERT INTO products VALUES ('pot', 'Pot', 3, '', 4)`)
	if got := routesOf(d.status("?pages=pot")); !slices.Equal(got, []string{"/products/[slug] src/pages/products/[slug].svelte 1 /products/pot"}) {
		t.Errorf("a new product: %q", got)
	}

	// A data database put in the place of the one development mode holds
	// open, as one restored from a copy, is another one.
	rows := strings.Replace(shopRows, "('jug', 'Jug', 10, 'internal', 1), ('cup', 'Cup', 5, '', 2), ('tray', 'Tray', 7, '', 3)", "('mug', 'Mug', 4, '', 1)", 1)
	if !strings.Contains(rows, "'mug'") {
		t.Fatal("the rows of the shop have changed")
	}
	database := filepath.Join(s.root, "data", "shop.db")
	db, err := sql.Open("sqlite", "file:"+database+".next")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(rows); err != nil {
		t.Fatal(err)
	}
	db.Close()
	for _, beside := range []string{"-wal", "-shm"} {
		os.Remove(database + beside) // they belong to the old database
	}
	if err := os.Rename(database+".next", database); err != nil {
		t.Fatal(err)
	}
	if got := routesOf(d.status("?pages=/products/")); !slices.Equal(got, []string{"/products/[slug] src/pages/products/[slug].svelte 1 /products/mug"}) {
		t.Errorf("another database: %q", got)
	}

	// `shugo status` asks the development mode that runs for the project.
	// Development mode compiles the project again, and the command, which
	// computes nothing, does not tell of it.
	s.write("-- src/pages/about.svelte --\n<h1>About</span>")
	out, errs, code := shugo(t, "status", "-json", s.root)
	if code != 1 || !strings.Contains(out, "attempted to close an element that was not open") || strings.Contains(errs, "compiling it again") {
		t.Errorf("status while development mode runs: %d\n%s\n%s", code, out, errs)
	}
	s.write("-- src/pages/about.svelte --\n<h1>About us</h1>")
	if told, code := status(t, s.root); code != 0 || len(told.Errors) != 0 {
		t.Errorf("status once the page is mended: %d %+v", code, told)
	}

	// A note copied with the output folder into another project, or one
	// whose address another development mode has taken, is not followed:
	// the command computes the site of its own project, and finds its
	// mistake.
	other := newSite(t, "-- src/pages/index.svelte --\n<p>broken</div>")
	other.store.Close()
	var note map[string]string
	if err := json.Unmarshal([]byte(s.read("_dev/dev.json")), &note); err != nil || note["root"] == "" {
		t.Fatalf("the note: %v %v", note, err)
	}
	copied, _ := json.Marshal(note)
	note["root"], note["id"] = other.root, "another"
	elsewhere, _ := json.Marshal(note)
	for _, written := range [][]byte{copied, elsewhere} {
		other.write("-- _dev/dev.json --\n" + string(written))
		told, code := status(t, other.root)
		if code != 1 || len(told.Errors) != 1 || told.Errors[0].File != "src/pages/index.svelte" {
			t.Errorf("status with the note %s: %d %+v", written, code, told)
		}
	}

	if code := d.end(); code != 0 {
		t.Errorf("dev ended with %d:\n%s", code, &d.stderr)
	}
	if _, err := os.Stat(filepath.Join(s.root, "_dev", "dev.json")); !os.IsNotExist(err) {
		t.Errorf("the note is left: %v", err)
	}
	if !strings.Contains(d.stderr.String(), "attempted to close an element that was not open") {
		t.Errorf("dev did not print the mistake:\n%s", &d.stderr)
	}
}

// A failure past the project, such as a runtime that ended, may pass: the
// next question tries again, though no file and no row has changed.
func TestStatusTriesAgainAfterAFailurePastTheProject(t *testing.T) {
	crash := filepath.Join(t.TempDir(), "crash")
	if err := os.WriteFile(crash, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SHUGO_TEST_CRASH", crash)
	s := newSite(t, `
-- src/pages/index.svelte --
<script>
import { existsSync } from "node:fs"
if (existsSync(process.env.SHUGO_TEST_CRASH)) process.exit(3)
</script>
<p>ok</p>`)
	s.store.Close()
	d := startDev(t, s.root)
	if told := d.status(""); len(told.Errors) != 1 || !strings.Contains(told.Errors[0].Message, "ended before the site was computed") {
		t.Errorf("a runtime that ends: %+v", told)
	}
	if err := os.Remove(crash); err != nil {
		t.Fatal(err)
	}
	if told := d.status(""); len(told.Errors) != 0 {
		t.Errorf("once the runtime no longer ends: %+v", told)
	}
}

// The status sees a change of a source outside the folder of the project,
// such as a package linked from elsewhere, which development mode does not
// watch.
func TestStatusSeesSourcesOutsideTheProject(t *testing.T) {
	base := t.TempDir()
	shared := filepath.Join(base, "shared", "slugs.ts")
	share := func(slugs string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(shared), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(shared, []byte("export const slugs = "+slugs), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	share(`["a", "b"]`)
	s := openSite(t, filepath.Join(base, "site"))
	s.write("-- " + project.Document + " --\n" + bareDocument)
	s.write(`-- src/pages/[slug].svelte --
<script module>
import { slugs } from "../../../shared/slugs"
export const getStaticPaths = () => slugs.map((slug) => ({ params: { slug } }))
</script>
<p>page</p>`)
	s.store.Close()
	d := startDev(t, s.root)
	if got := routesOf(d.status("?pages=/")); !slices.Equal(got, []string{"/[slug] src/pages/[slug].svelte 2 /a /b"}) {
		t.Errorf("the pages: %q", got)
	}
	share(`["a", "b", "c"]`)
	if got := routesOf(d.status("?pages=/")); !slices.Equal(got, []string{"/[slug] src/pages/[slug].svelte 3 /a /b /c"}) {
		t.Errorf("the pages after a change outside the project: %q", got)
	}
}
