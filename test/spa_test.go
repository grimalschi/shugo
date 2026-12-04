package test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/grimalschi/shugo/internal/compile"
	"github.com/grimalschi/shugo/internal/jsrt"
	"github.com/grimalschi/shugo/internal/project"
	"github.com/grimalschi/shugo/internal/skeleton"
)

// admin is a site with an SPA in a folder and one in a page.
const admin = `
-- src/pages/+layout.svelte --
<script>
import "../styles/all.css"
let { children } = $props()
</script>
<main>{@render children()}</main>
-- src/pages/(shop)/+layout.svelte --
<script>
import "../../styles/shop.css"
let { children } = $props()
</script>
<header>SHOP HEADER</header>{@render children()}
-- src/pages/(shop)/index.svelte --
<script>
import Button from "../../components/Button.svelte"
</script>
<svelte:head><title>Shop</title></svelte:head>
<h1>Shop</h1><Button label="buy" />
-- src/pages/404.svelte --
<h1>SITE 404</h1>
-- src/pages/login.spa.svelte --
<script>
const name = localStorage.getItem("name")
</script>
<h1>LOGIN SCREEN {name}</h1>
-- src/pages/admin.spa/+layout.svelte --
<script>
import { page } from "shugo"
let { children } = $props()
</script>
<nav class="menu">ADMIN MENU {page.url.pathname}</nav>{@render children()}
<style>.menu { color: green }</style>
-- src/pages/admin.spa/index.svelte --
<script>
import Chart from "../../components/Chart.svelte"
import Button from "../../components/Button.svelte"
</script>
<h1>DASHBOARD SCREEN</h1><Chart /><Button label="go" onclick={() => {}} />
-- src/pages/admin.spa/products/index.svelte --
<h1>LIST SCREEN</h1>
-- src/pages/admin.spa/products/[id].svelte --
<script>
import { page } from "shugo"
import NotFound from "../404.svelte"
import { one } from "../api"
</script>
{#await one(page.params.id) then product}{#if product}<h1>PRODUCT SCREEN</h1>{:else}<NotFound />{/if}{/await}
-- src/pages/admin.spa/404.svelte --
<h1>ADMIN 404</h1>
-- src/pages/admin.spa/api.ts --
export const one = async (id: string): Promise<unknown> => (await fetch("/api/" + id)).json()
-- src/components/Button.svelte --
<script>let { label, onclick } = $props()</script>
<button class="shared" {onclick}>{label}</button>
<style>.shared { color: red }</style>
-- src/components/Chart.svelte --
<script>
import { draw } from "chart"
</script>
<p class="chart">{draw()}</p>
<style>.chart { color: blue }</style>
-- node_modules/chart/package.json --
{"name": "chart", "type": "module", "main": "index.js"}
-- node_modules/chart/index.js --
const width = window.innerWidth
export const draw = () => "CHART PACKAGE " + width
-- src/styles/all.css --
.all { color: black }
-- src/styles/shop.css --
.shop { color: gold }
`

// The document of an SPA is a page: the layouts above it are rendered as
// around any page, and in their place stands the place of the SPA, with the
// table of its screens. No code of it runs on the server, nor what only it
// imports.
func TestSpa(t *testing.T) {
	s := newSite(t, admin)
	if report := s.build(); report.Pages.Added != 4 {
		t.Fatalf("report: %+v", report)
	}
	document := s.page("/admin")
	asset := `/_assets/(spa/admin/[\w.-]+\.(?:js|css))`
	shape := regexp.MustCompile(`^<meta name="robots" content="noindex"><link rel="stylesheet" href="` + asset + `">(?:<link rel="modulepreload" href="` + asset + `">)+` +
		`<main><div data-shugo-spa style="display:contents"></div><script type="application/json" data-shugo-screens>(\{.*\})</script><script type="module" src="` + asset + `"></script></main>$`)
	found := shape.FindStringSubmatch(document)
	if found == nil {
		t.Fatalf("the document: %s", document)
	}

	// The table tells the browser of the screens, and of their code.
	var table struct {
		Base    string
		Code    [][]any
		Screens []struct {
			Route    string
			Segments []skeleton.Segment
			Code     []int
		}
		Missing []int
		Leave   []string
	}
	if err := json.Unmarshal([]byte(found[3]), &table); err != nil {
		t.Fatal(err)
	}
	code := func(places []int) (out []string) {
		for _, at := range places {
			name := strings.TrimPrefix(table.Code[at][0].(string), compile.AssetsURL)
			text := s.read("_build/assets/" + name)
			word := regexp.MustCompile(`[A-Z]+ (?:MENU|SCREEN|404)`).FindString(text)
			for _, chunk := range table.Code[at][2].([]any) {
				if word == "" {
					word = regexp.MustCompile(`[A-Z]+ (?:MENU|SCREEN|404)`).FindString(s.read("_build/assets/" + strings.TrimPrefix(chunk.(string), compile.AssetsURL)))
				}
			}
			out = append(out, fmt.Sprint(word, table.Code[at][1]))
		}
		return out
	}
	var screens []string
	for _, one := range table.Screens {
		screens = append(screens, one.Route+" "+strings.Join(code(one.Code), " > "))
	}
	want := []string{
		"/admin ADMIN MENU[] > DASHBOARD SCREEN[]",
		"/admin/products ADMIN MENU[] > LIST SCREEN[]",
		"/admin/products/[id] ADMIN MENU[] > PRODUCT SCREEN[id]",
	}
	if !slices.Equal(screens, want) {
		t.Errorf("screens:\n%s\nwant:\n%s", strings.Join(screens, "\n"), strings.Join(want, "\n"))
	}
	if got := strings.Join(code(table.Missing), " > "); table.Base != "/admin" || got != "ADMIN MENU[] > ADMIN 404[]" || len(table.Leave) != 0 {
		t.Errorf("base %s, missing %s, leave %v", table.Base, got, table.Leave)
	}

	// The styles of the document are those of the layouts above the SPA and
	// its own, and those of the pages are the pages'.
	expect(t, regexp.MustCompile(`\.svelte-\w+`).ReplaceAllString(s.read("_build/assets/"+found[1]), ""),
		".all{color:#000}.menu{color:green}.chart{color:#00f}.shared{color:red}\n")
	shop := s.page("/")
	if strings.Contains(shop, "spa") || !strings.Contains(shop, "SHOP HEADER") || strings.Contains(document, "SHOP HEADER") {
		t.Errorf("the shop: %s", shop)
	}
	sheet := regexp.MustCompile(`href="/_assets/(styles\.\w+\.css)"`).FindStringSubmatch(shop)
	expect(t, regexp.MustCompile(`\.svelte-\w+`).ReplaceAllString(s.read("_build/assets/"+sheet[1]), ""),
		".shop{color:gold}.shared{color:red}.all{color:#000}\n")

	// What an SPA alone shows is not in the code of the pages.
	pages := s.read("_build/eval.mjs")
	for _, text := range []string{"CHART PACKAGE", "ADMIN MENU", " SCREEN", "ADMIN 404", "innerWidth", "/api/"} {
		if strings.Contains(pages, text) {
			t.Errorf("eval.mjs has %s", text)
		}
	}

	// A page that is an SPA has one screen, its own, and the words of the
	// framework for what cannot be there.
	login := s.page("/login")
	if !strings.Contains(login, `{"base":"/login","code":[["/_assets/spa/login/`) || !strings.Contains(login, `"missing":[-1],"leave":[]}`) {
		t.Errorf("the page: %s", login)
	}
}

func TestSpaAssetNamespaces(t *testing.T) {
	s := newSite(t, `
-- src/document.html --
<html><head>%shugo.head%</head><body data-shell="site">%shugo.body%</body></html>
-- src/pages/+layout.svelte --
<script>let { children } = $props()</script>
<main data-site-layout>{@render children()}</main>
-- src/pages/index.svelte --
<h1>Home</h1>
-- src/pages/admin.spa/index.svelte --
<script>
import { shared } from "@/lib/shared"
import icon from "./icon.svg"
</script>
<h1 class="badge">ADMIN VIEW {shared()}</h1>
<img src={icon} alt="">
<style>.badge { background: url("./badge.svg") }</style>
-- src/pages/admin.spa/icon.svg --
<svg xmlns="http://www.w3.org/2000/svg" id="admin-icon"/>
-- src/pages/admin.spa/badge.svg --
<svg xmlns="http://www.w3.org/2000/svg" id="admin-badge"/>
-- src/pages/Labs/café.spa/document.html --
<html><head>%shugo.head%</head><body data-shell="labs">%shugo.body%</body></html>
-- src/pages/Labs/café.spa/index.svelte --
<script>
import { shared } from "@/lib/shared"
import icon from "./icon.svg"
</script>
<h1 class="badge">LAB VIEW {shared()}</h1>
<img src={icon} alt="">
<style>.badge { background: url("./badge.svg") }</style>
-- src/pages/Labs/café.spa/icon.svg --
<svg xmlns="http://www.w3.org/2000/svg" id="lab-icon"/>
-- src/pages/Labs/café.spa/badge.svg --
<svg xmlns="http://www.w3.org/2000/svg" id="lab-badge"/>
-- src/lib/shared.ts --
export const shared = () => "SHARED VIEW " + window.location.pathname
`)
	s.build()
	ts := serve(t, s)
	out := filepath.Join(s.root, "dist")
	s.export(out)

	assetURL := regexp.MustCompile(`/_assets/[\w./~-]+`)
	checkURLs := func(name, body, prefix string) int {
		t.Helper()
		urls := assetURL.FindAllString(body, -1)
		for _, url := range urls {
			if !strings.HasPrefix(url, prefix) {
				t.Errorf("%s links %s outside %s", name, url, prefix)
			}
		}
		return len(urls)
	}
	assets := s.assets()
	served := 0
	for _, c := range []struct {
		address, page, prefix, shell, own, other string
		usesSiteLayout                           bool
	}{
		{"/admin", "admin.html", "/_assets/spa/admin/", "site", "admin", "lab", true},
		{"/Labs/caf%C3%A9", "Labs/café.html", "/_assets/spa/~4cabs~2fcaf~c3~a9/", "labs", "lab", "admin", false},
	} {
		status, _, document := get(t, ts, c.address)
		if status != http.StatusOK || !strings.Contains(document, `data-shell="`+c.shell+`"`) ||
			strings.Contains(document, `data-site-layout`) != c.usesSiteLayout {
			t.Errorf("%s: status %d, document %s", c.address, status, document)
		}
		if checkURLs(c.address, document, c.prefix) == 0 {
			t.Errorf("no asset URLs in %s: %s", c.address, document)
		}
		expect(t, s.read("dist/"+c.page), document)

		var code, images strings.Builder
		for _, name := range assets {
			url := compile.AssetsURL + name
			if !strings.HasPrefix(url, c.prefix) {
				continue
			}
			served++
			status, _, body := get(t, ts, url)
			if status != http.StatusOK {
				t.Errorf("%s: status %d", url, status)
			}
			expect(t, s.read("dist"+url), body)
			switch filepath.Ext(name) {
			case ".js":
				checkURLs(url, body, c.prefix)
				code.WriteString(body)
			case ".css":
				if checkURLs(url, body, c.prefix) == 0 {
					t.Errorf("no asset URLs in %s: %s", url, body)
				}
			case ".svg":
				images.WriteString(body)
			}
		}
		if !strings.Contains(code.String(), strings.ToUpper(c.own)+" VIEW") || !strings.Contains(code.String(), "SHARED VIEW") ||
			strings.Contains(code.String(), strings.ToUpper(c.other)+" VIEW") {
			t.Errorf("%s: JavaScript does not match its SPA", c.prefix)
		}
		if !strings.Contains(images.String(), c.own+"-icon") || !strings.Contains(images.String(), c.own+"-badge") ||
			strings.Contains(images.String(), c.other+"-icon") || strings.Contains(images.String(), c.other+"-badge") {
			t.Errorf("%s: SVG dependencies do not match its SPA", c.prefix)
		}
	}
	if served != len(assets) {
		t.Errorf("compiled files outside the SPA prefixes: %v", assets)
	}
	if done := s.export(out); done.Written != 0 || done.Removed != 0 || done.Built != 0 {
		t.Errorf("an export with nothing new: %+v", done)
	}
}

// The server answers every address of an SPA with its document, and by the
// status tells whether there is a screen at it. A page, a file, and a
// redirect come first.
func TestSpaAnswers(t *testing.T) {
	s := newSite(t, admin+`
-- shugo.json --
{"redirects": {"/admin/old": "/admin/products", "/admin/products/old": "/admin/products/7", "/empty": "/login"}}
-- public/admin/report.txt --
a report
-- public/admin/products/fact-sheet.txt --
a public product fact sheet
-- src/pages/empty.spa/one.svelte --
<h1>ONE SCREEN</h1>
-- src/pages/(shop)/team.spa/files/[...path].svelte --
<h1>FILES SCREEN</h1>
`)
	s.build()
	ts := serve(t, s)
	document := s.page("/admin")
	for _, c := range []struct {
		address string
		status  int
		body    string // a part of it; that of the SPA when empty
	}{
		{"/admin", 200, ""}, {"/admin?x=1", 200, ""}, {"/admin/products", 200, ""}, {"/admin/products/7", 200, ""},
		{"/admin/products/a%2Fb", 200, ""}, {"/admin/products/caf%C3%A9", 200, ""},
		{"/admin/bla", 404, ""}, {"/admin/products/7/more", 404, ""}, {"/admin/404", 404, ""},
		{"/admin/report.txt", 200, "a report"},
		{"/admin/products/fact-sheet.txt", 200, "a public product fact sheet"},
		{"/admin/old", 301, "/admin/products"}, {"/admin/products/old", 301, "/admin/products/7"},
		{"/admin/products/", 308, "/admin/products"},
		{"/administrator", 404, "SITE 404"}, {"/admin//products", 404, "SITE 404"}, {"/login/more", 404, "SITE 404"},
		{"/login", 200, `{"base":"/login"`},
		// An SPA without a screen at its own address: a redirect leads from it.
		{"/empty", 301, "/login"}, {"/empty/one", 200, `{"base":"/empty"`}, {"/empty/two", 404, `{"base":"/empty"`},
		{"/team", 404, "SHOP HEADER"}, {"/team/files", 200, "SHOP HEADER"}, {"/team/files/a/b", 200, "SHOP HEADER"},
	} {
		status, header, body := get(t, ts, c.address)
		want := c.body
		if want == "" {
			want = document
		}
		if status != c.status || !strings.Contains(body+header.Get("Location"), want) {
			t.Errorf("%s: %d %s %s, want %d with %s", c.address, status, header.Get("Location"), body, c.status, want)
		}
	}

	// A browser that has the document is told that it is the same.
	_, header, _ := get(t, ts, "/admin/products/7")
	request, _ := http.NewRequest("GET", ts.URL+"/admin/products/8", nil)
	request.Header.Set("If-None-Match", header.Get("ETag"))
	if response, err := http.DefaultClient.Do(request); err != nil || response.StatusCode != http.StatusNotModified {
		t.Errorf("the same document: %v %v", response, err)
	}
	// The browser needs exceptions only for addresses that match a screen.
	if !strings.Contains(document, `"leave":["/admin/products/fact-sheet.txt","/admin/products/old"]}`) {
		t.Errorf("the document: %s", document)
	}
}

// An export writes the document of an SPA for every screen whose address is
// known, and has the page for what is not there open it at the others.
func TestSpaExport(t *testing.T) {
	s := newSite(t, admin)
	s.build()
	out := filepath.Join(s.root, "dist")
	// Four pages and one more screen, the style sheets and the modules.
	done := s.export(out)
	assets := 0
	if err := filepath.WalkDir(filepath.Join(out, "_assets"), func(_ string, entry os.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			assets++
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if done.Pages != 4 || done.Files != 5+assets || done.Written != done.Files {
		t.Errorf("first export: %+v", done)
	}
	read := func(name string) string { return s.read("dist/" + name) }
	expect(t, read("admin.html"), s.page("/admin"))
	expect(t, read("admin/products.html"), s.page("/admin"))
	expect(t, read("login.html"), s.page("/login"))
	for _, name := range []string{"admin/products/[id].html", "admin/404.html", "admin/index.html"} {
		if _, err := os.Stat(filepath.Join(out, name)); err == nil {
			t.Errorf("%s is there", name)
		}
	}
	missing := read("404.html")
	if !strings.Contains(missing, `["/admin"].find(`) || !strings.Contains(missing, `fetch(base + ".html")`) || !strings.HasSuffix(missing, "<main><h1>SITE 404</h1></main>") {
		t.Errorf("404.html: %s", missing)
	}
	if strings.Contains(s.page("/404"), "fetch(") {
		t.Error("the server opens SPAs itself")
	}
	if done := s.export(out); done.Written != 0 || done.Removed != 0 || done.Built != 0 {
		t.Errorf("an export with nothing new: %+v", done)
	}

	// A screen comes and another goes.
	s.write("-- src/pages/admin.spa/(more)/team.svelte --\n<h1>TEAM SCREEN</h1>")
	s.remove("src/pages/admin.spa/products/index.svelte")
	s.build()
	s.export(out)
	expect(t, read("admin/team.html"), s.page("/admin"))
	if _, err := os.Stat(filepath.Join(out, "admin", "products.html")); err == nil {
		t.Error("the file of a screen that is gone is there")
	}
	// The SPA goes, and its document, screens and code with it.
	for _, name := range []string{"admin.spa", "login.spa.svelte"} {
		if err := os.RemoveAll(filepath.Join(s.root, "src", "pages", name)); err != nil {
			t.Fatal(err)
		}
	}
	s.build()
	s.export(out)
	var left []string
	filepath.WalkDir(out, func(path string, entry os.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			name, _ := filepath.Rel(out, path)
			left = append(left, filepath.ToSlash(name))
		}
		return err
	})
	left = slices.DeleteFunc(left, func(name string) bool { return strings.HasPrefix(name, "_assets/styles.") })
	if want := []string{".shugo-export.json", "404.html", "index.html"}; !slices.Equal(left, want) {
		t.Errorf("without SPAs: %v, want %v", left, want)
	}
	if strings.Contains(read("404.html"), "fetch(") {
		t.Errorf("404.html without SPAs: %s", read("404.html"))
	}
}

// After a change of the data, an export writes the document of an SPA again
// when a layout above it shows the data, and its screens with it.
func TestSpaExportAfterUpdate(t *testing.T) {
	s := newShop(t)
	s.write(`
-- src/pages/admin.spa/+layout.svelte --
<script>let { children } = $props()</script>
{@render children()}
-- src/pages/admin.spa/index.svelte --
<h1>admin</h1>
-- src/pages/admin.spa/team.svelte --
<h1>team</h1>
`)
	s.build()
	out := filepath.Join(s.root, "dist")
	s.export(out)
	before := s.read("dist/admin/team.html")
	// The site has no page for what is not there, and gets one.
	if text := s.read("dist/404.html"); !strings.Contains(text, `["/admin"].find(`) || !strings.Contains(text, "<h1>404</h1>") {
		t.Errorf("404.html: %s", text)
	}
	// The header counts the products.
	s.sql(`DELETE FROM related WHERE other = 'tray'`)
	s.sql(`DELETE FROM products WHERE slug = 'tray'`)
	s.update()
	if done := s.export(out); done.Removed != 1 {
		t.Errorf("after a product is gone: %+v", done)
	}
	after := s.read("dist/admin/team.html")
	if after == before || after != s.read("dist/admin.html") || after != s.page("/admin") {
		t.Errorf("the screen: %s, and before: %s", after, before)
	}
	if done := s.export(out); done.Written != 0 {
		t.Errorf("an export with nothing new: %+v", done)
	}
}

// A file that hosts give out as the page for what is not there, and that is
// the project's own, stays as it is.
func TestSpaExportKeepsPublic404(t *testing.T) {
	s := newSite(t, `
-- src/pages/index.svelte --
<h1>Home</h1>
-- src/pages/admin.spa/index.svelte --
<h1>admin</h1>
-- public/404.html --
my own
`)
	s.build()
	s.export(filepath.Join(s.root, "dist"))
	expect(t, s.read("dist/404.html"), "my own")
}

// A mistake in an SPA is told at its place, with what to write.
func TestSpaMistakes(t *testing.T) {
	const home = "-- src/pages/index.svelte --\n<h1>Home</h1>\n"
	const index = "-- src/pages/admin.spa/index.svelte --\n<h1>admin</h1>\n"
	screen := func(text string) string { return home + "-- src/pages/admin.spa/index.svelte --\n" + text }
	for _, c := range []struct{ name, files, want string }{
		{"query", screen("<script>\nimport { page, query } from \"shugo\"\n</script>\n<p>{query(\"products\").count()}</p>"),
			"src/pages/admin.spa/index.svelte:2:16: query reads the data database: the data database of the site is not in the browser, where an SPA lives: take the data from an API with fetch"},
		{"search", screen("<script>\nimport { search } from \"shugo\"\n</script>\n<p>{search}</p>"),
			"src/pages/admin.spa/index.svelte:2:10: search reads the data database: the data database of the site is not in the browser"},
		{"paginate", screen("<script>\nimport { paginate } from \"shugo\"\n</script>\n<p>{paginate}</p>"),
			`src/pages/admin.spa/index.svelte:2:10: paginate cuts lists of the data database into pages made ahead: in an SPA the number of the page comes from the address, page.url.searchParams.get("page"), and the part of the list from an API`},
		{"query in a module", screen("<script>\nimport { all } from \"../../lib/all\"\n</script>\n<p>{all()}</p>") + "\n-- src/lib/all.ts --\nimport { query } from \"shugo\"\nexport const all = () => query(\"products\").all()",
			`src/lib/all.ts:1:10: query of "shugo" is not in the browser, where an SPA lives, and only page is: take the data from an API with fetch`},
		{"query in a component a page shows too", "-- src/pages/index.svelte --\n<script>\nimport All from \"../components/All.svelte\"\n</script>\n<All />\n-- src/pages/admin.spa/index.svelte --\n<script>\nimport All from \"../../components/All.svelte\"\n</script>\n<All />\n-- src/components/All.svelte --\n<script>\nimport { query } from \"shugo\"\n</script>\n<p>{query}</p>",
			"src/components/All.svelte:2:10: query reads the data database: the data database of the site is not in the browser"},
		{"a module of the framework", screen("<script>\nimport { x } from \"shugo:runtime\"\n</script>\n<p>{x}</p>"),
			`src/pages/admin.spa/index.svelte:2:19: there is no module shugo:runtime: an SPA imports page from "shugo"`},
		{"a module of SvelteKit", screen("<script>\nimport { goto } from \"$app/navigation\"\n</script>\n<p>{goto}</p>"),
			`$app/navigation is a module of SvelteKit, and Shugo is not SvelteKit: the browser goes to an address by itself, location.assign("/admin/products")`},
		{"page of SvelteKit", screen("<script>\nimport { page } from \"$app/state\"\n</script>\n<p>{page.url}</p>"),
			`$app/state is a module of SvelteKit, and Shugo is not SvelteKit: page comes from the module shugo, import { page } from "shugo"`},
		{"getStaticPaths", home + "-- src/pages/admin.spa/[id].svelte --\n<script module>\nexport function getStaticPaths() { return [] }\n</script>\n<p>x</p>",
			"src/pages/admin.spa/[id].svelte:2:1: an SPA lists no addresses ahead: a screen opens at every address that fits the name of its file, and reads page.params; take getStaticPaths away"},
		{"await", screen("<script>\nconst all = await fetch(\"/api\")\n</script>\n<p>{all}</p>"),
			"src/pages/admin.spa/index.svelte:2:13: a screen does not wait in its script: keep the promise, const product = fetch(…).then((response) => response.json()), and wait for it in the markup, {#await product then product}…{/await}"},
		{"a layout without children", home + index + "-- src/pages/admin.spa/+layout.svelte --\n<nav>menu</nav>",
			"src/pages/admin.spa/+layout.svelte:1:1: a layout shows the screen inside itself: put {@render children()} where the screen goes"},
		{"a layout that is imported", screen("<script>\nimport Layout from \"./+layout.svelte\"\n</script>\n<Layout />") + "\n-- src/pages/admin.spa/+layout.svelte --\n<script>let { children } = $props()</script>{@render children()}",
			"src/pages/admin.spa/index.svelte:2:20: ./+layout.svelte is a layout, which wraps the screens of its folder by itself, and no file imports it"},
		{"request:", screen("<script>\nimport Search from \"../../components/Search.island.svelte\"\n</script>\n<Search request:initial={1} />") + "\n-- src/components/Search.island.svelte --\n<p>search</p>",
			"src/pages/admin.spa/index.svelte:4:9: request:initial has the server render an island with the search of the address, and an SPA lives in the browser alone: take the data from an API with fetch"},
		{"a mistake of Svelte", screen("<p>{#if x}</p>"),
			"src/pages/admin.spa/index.svelte:1:11: "},
		{"a mistake in a module with runes", screen("<script>\nimport { count } from \"./count.svelte.ts\"\n</script>\n<p>{count}</p>") + "\n-- src/pages/admin.spa/count.svelte.ts --\ninterface Count { n: number }\n\nexport const count: Count = $state.oops({ n: 1 })",
			"src/pages/admin.spa/count.svelte.ts:3:29: "},
		{"a name that is not there", screen("<script>\n  import { one, two } from \"./api\"\n</script>\n<p>{one}{two}</p>") + "\n-- src/pages/admin.spa/api.ts --\nexport const one = 1",
			`src/pages/admin.spa/index.svelte:2:17: No matching export in "src/pages/admin.spa/api.ts" for import "two"`},
		{"a page that is shown", screen("<script>\nimport Home from \"../index.svelte\"\n</script>\n<Home />"),
			"an SPA cannot show the page or layout src/pages/index.svelte: what both show goes into a component of src/components/"},
		{"a screen that a page shows", "-- src/pages/index.svelte --\n<script>\nimport Admin from \"./admin.spa/index.svelte\"\n</script>\n<Admin />\n" + index,
			"src/pages/admin.spa/index.svelte is a part of the SPA src/pages/admin.spa, which lives in the browser alone, and a page cannot show it: what both show goes into a component of src/components/"},
		{"a screen that an island shows", "-- src/pages/index.svelte --\n<script>\nimport Box from \"../components/Box.island.svelte\"\n</script>\n<Box />\n-- src/components/Box.island.svelte --\n<script>\nimport Admin from \"../pages/admin.spa/index.svelte\"\n</script>\n<Admin />\n" + index,
			"an island cannot import src/pages/admin.spa/index.svelte, a part of the SPA src/pages/admin.spa; extract a reusable Svelte component"},
		{"a file of the site", home + index + "-- src/pages/admin.spa/stats.json.ts --\nexport function GET() { return \"[]\" }",
			"src/pages/admin.spa/stats.json.ts: this module exports GET, and the folder of an SPA gives no files of the site: its modules are code for the browser; a file the build makes lies outside of it, as src/pages/api/stats.json.ts"},
		{"a folder without a screen", home + "-- src/pages/admin.spa/api.ts --\nexport const one = 1",
			"src/pages/admin.spa: an SPA shows screens, and this folder has none: index.svelte is the one at /admin"},
		{"no screens", home + "-- src/pages/admin.spa/+layout.svelte --\n<script>let { children } = $props()</script>{@render children()}",
			"src/pages/admin.spa: an SPA shows screens, and this folder has none: index.svelte is the one at /admin"},
		{"two screens at one address", home + index + "-- src/pages/admin.spa/(a)/one.svelte --\n<p>1</p>\n-- src/pages/admin.spa/(b)/one.svelte --\n<p>2</p>",
			"src/pages/admin.spa/(b)/one.svelte: this file and src/pages/admin.spa/(a)/one.svelte give the same addresses"},
		{"two screens for what is not there", home + index + "-- src/pages/admin.spa/404.svelte --\n<p>1</p>\n-- src/pages/admin.spa/(b)/404.svelte --\n<p>2</p>",
			"src/pages/admin.spa/404.svelte: this file and src/pages/admin.spa/(b)/404.svelte give the same addresses"},
		{"an SPA inside an SPA", home + index + "-- src/pages/admin.spa/team.spa/index.svelte --\n<p>1</p>",
			"src/pages/admin.spa/team.spa/index.svelte: team.spa is an SPA inside the SPA admin.spa, all of which lives in the browser already: take .spa out of the name"},
		{"a component", home + "-- src/components/Chart.spa.svelte --\n<p>1</p>",
			"src/components/Chart.spa.svelte: an SPA is a page or a folder of src/pages/, which has an address; a component that runs in the browser is an island: name it Chart.island.svelte"},
		{"a folder of components", home + "-- src/admin.spa/index.svelte --\n<p>1</p>",
			"src/admin.spa/index.svelte: an SPA is a page or a folder of src/pages/, which has an address: move src/admin.spa/ there"},
		{"a page at the address", home + index + "-- src/pages/admin.svelte --\n<p>1</p>",
			"src/pages/admin.spa: this SPA and src/pages/admin.svelte give the same addresses"},
		{"a page below the address", home + index + "-- src/pages/admin/guide.svelte --\n<p>1</p>",
			"src/pages/admin/guide.svelte: the addresses below /admin belong to the SPA src/pages/admin.spa, and this file gives /admin/guide: move it into the SPA, or give it another address"},
		{"a module below the address", home + index + "-- src/pages/admin/all.json.ts --\nexport const GET = () => \"\"",
			"src/pages/admin/all.json.ts: the addresses below /admin belong to the SPA src/pages/admin.spa, and this file gives /admin/all.json"},
		{"a page of data below the address", index + "-- src/pages/[...path].svelte --\n<script module>\nexport const getStaticPaths = () => [{ params: { path: \"admin/one\" } }]\n</script>\n<p>1</p>",
			"getStaticPaths of /[...path] returned the page /admin/one, and the addresses below /admin belong to the SPA src/pages/admin.spa"},
		{"an SPA below the address of another", home + index + "-- src/pages/admin/team.spa.svelte --\n<p>1</p>",
			"src/pages/admin/team.spa.svelte: the addresses below /admin belong to the SPA src/pages/admin.spa, and this SPA has the address /admin/team: move its files there"},
		{"two SPAs at one address", home + index + "-- src/pages/admin.spa.svelte --\n<p>1</p>",
			"src/pages/admin.spa: this SPA and src/pages/admin.spa.svelte give the same addresses"},
		{"ssr of SvelteKit", "-- src/pages/index.svelte --\n<script module>\nexport const ssr = false\n</script>\n<h1>Home</h1>",
			"src/pages/index.svelte:2:1: ssr is an option of SvelteKit: a page that lives in the browser alone is an SPA, and its name says so, login.spa.svelte; so does the name of a folder of such pages, admin.spa/"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := newSite(t, c.files).tryBuild()
			if err == nil {
				t.Fatal("no error")
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Errorf("\n got: %v\nwant: %s", err, c.want)
			}
		})
	}
}

// Every file of an SPA is a source of the build, and so is the list of them.
func TestSpaSources(t *testing.T) {
	s := newSite(t, admin)
	s.build()
	fresh := func(want bool, what string) {
		t.Helper()
		changed, err := compile.Changed(s.project())
		if err != nil || changed == want {
			t.Fatalf("%s: changed %v, error %v", what, changed, err)
		}
	}
	fresh(true, "a fresh build")
	for _, files := range []string{
		"-- src/pages/admin.spa/index.svelte --\n<h1>NEW SCREEN</h1>",
		"-- src/pages/admin.spa/api.ts --\nexport const one = (id: string) => fetch(id)",
		"-- src/components/Chart.svelte --\n<p>chart</p>",
		"-- src/pages/admin.spa/team.svelte --\n<h1>TEAM SCREEN</h1>",
		"-- src/pages/admin.spa/+layout.svelte --\n<script>let { children } = $props()</script>{@render children()}",
		"-- src/pages/login.spa.svelte --\n<h1>NEW SCREEN</h1>",
		"-- src/pages/admin.spa/document.html --\n%shugo.head%<article>%shugo.body%</article>",
	} {
		s.write(files)
		fresh(false, files)
		s.build()
		fresh(true, files)
	}
	s.remove("src/pages/admin.spa/document.html")
	fresh(false, "a document that is gone")
	s.build()
	s.remove("src/pages/admin.spa/team.svelte")
	fresh(false, "a screen that is gone")
}

// What Svelte warns about in the files of an SPA is told, once for a file
// that a page shows too; and what does nothing on a static page works in an
// SPA.
func TestSpaWarnings(t *testing.T) {
	s := newSite(t, `
-- src/pages/index.svelte --
<script>
import Pic from "../components/Pic.svelte"
import Menu from "../components/Menu.svelte"
</script>
<Pic /><Menu />
-- src/pages/admin.spa/index.svelte --
<script>
import Pic from "../../components/Pic.svelte"
import Menu from "../../components/Menu.svelte"
import { count } from "./count.svelte"
let { start } = $props()
let n = $state(start)
</script>
<Pic /><Menu /><button onclick={() => n++}>{n}{count.n}</button>
-- src/pages/admin.spa/count.svelte.ts --
export const count = $state({ n: 1 } as { n: number })
-- src/components/Pic.svelte --
<img src="a.png">
-- src/components/Menu.svelte --
<script>let open = $state(false)</script>
<button onclick={() => (open = !open)}>{open}</button>`)
	compiled, err := compile.Build(s.project())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, warning := range compiled.Warnings {
		text, _, _ := strings.Cut(warning.Error(), " https://")
		got = append(got, text)
	}
	want := []string{
		"src/components/Pic.svelte:1:1: `<img>` element should have an alt attribute",
		"src/pages/admin.spa/index.svelte:6:16: This reference only captures the initial value of `start`. Did you mean to reference it inside a closure instead?",
	}
	if !slices.Equal(got, want) {
		t.Errorf("warnings:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// An SPA takes packages of npm as the pages do, components of Svelte among
// them, with their styles; and an island in it is a component like any other.
func TestSpaPackages(t *testing.T) {
	s := newSite(t, `
-- node_modules/cards/package.json --
{"name": "cards", "type": "module", "exports": {".": {"svelte": "./index.js"}}, "sideEffects": ["*.css"]}
-- node_modules/cards/index.js --
export { default as Card } from "./Card.svelte"
export { default as Other } from "./Other.svelte"
-- node_modules/cards/Card.svelte --
<script>
export let title = "CARD OF A PACKAGE"
</script>
<p class="card">{title}</p>
<style>.card { color: teal }</style>
-- node_modules/cards/Other.svelte --
<p>OTHER CARD</p>
-- src/pages/index.svelte --
<h1>Home</h1>
-- src/pages/admin.spa/index.svelte --
<script>
import { Card } from "cards"
import Box from "@/components/Box.island.svelte"
</script>
<Card /><Box />
-- src/components/Box.island.svelte --
<script>
const size = localStorage.getItem("size")
</script>
<p class="box">BOX ISLAND {size}</p>
<style>.box { color: navy }</style>`)
	s.build()
	var code, sheets string
	for _, name := range s.assets() {
		if strings.HasSuffix(name, ".js") {
			code += s.read("_build/assets/" + name)
		} else {
			sheets += s.read("_build/assets/" + name)
		}
	}
	if !strings.Contains(code, "CARD OF A PACKAGE") || strings.Contains(code, "OTHER CARD") || !strings.Contains(code, "BOX ISLAND") {
		t.Errorf("the code: %s", code)
	}
	if !strings.Contains(sheets, "color:teal") || !strings.Contains(sheets, "color:navy") {
		t.Errorf("the styles: %s", sheets)
	}
	if strings.Contains(s.page("/admin"), "data-shugo-island") {
		t.Errorf("the document: %s", s.page("/admin"))
	}
}

// The example builds without a warning, and answers as it tells.
func TestSpaExample(t *testing.T) {
	s := openSite(t, t.TempDir())
	demo := filepath.Join("..", "examples", "spa")
	if err := os.CopyFS(filepath.Join(s.root, "src"), os.DirFS(filepath.Join(demo, "src"))); err != nil {
		t.Fatal(err)
	}
	compiled, err := compile.Build(s.project())
	if err != nil {
		t.Fatal(err)
	}
	if len(compiled.Warnings) != 0 {
		t.Errorf("warnings: %v", compiled.Warnings)
	}
	s.build()
	ts := serve(t, s)
	for address, want := range map[string]int{
		"/": 200, "/login": 200, "/admin": 200, "/admin/products": 200, "/admin/products/5": 200, "/admin/settings": 200,
		"/admin/reports": 404, "/reports": 404, "/api/products.json": 200,
	} {
		if status, _, body := get(t, ts, address); status != want {
			t.Errorf("%s: %d, want %d: %s", address, status, want, body)
		}
	}
}

// assets are the names of the files the compiler made, as an export has them.
func (s *site) assets() []string {
	s.t.Helper()
	compiled, err := compile.Load(s.project())
	if err != nil {
		s.t.Fatal(err)
	}
	return compiled.Site.Assets
}

// The browser looks an address up among the screens as the server does.
func TestSpaLookup(t *testing.T) {
	site := &skeleton.Site{Routes: []skeleton.Route{{Pattern: "/a", Segments: []skeleton.Segment{{Text: "a"}}, Spa: &skeleton.Spa{Below: true, Screens: []skeleton.Screen{
		{Pattern: "/a", Segments: []skeleton.Segment{{Text: "a"}}},
		{Pattern: "/a/b", Segments: []skeleton.Segment{{Text: "a"}, {Text: "b"}}},
		{Pattern: "/a/café", Segments: []skeleton.Segment{{Text: "a"}, {Text: "café"}}},
		{Pattern: "/a/b/[id]", Segments: []skeleton.Segment{{Text: "a"}, {Text: "b"}, {Param: "id"}}},
		{Pattern: "/a/[x]/c", Segments: []skeleton.Segment{{Text: "a"}, {Param: "x"}, {Text: "c"}}},
		{Pattern: "/a/d/[...rest]", Segments: []skeleton.Segment{{Text: "a"}, {Text: "d"}, {Rest: "rest"}}},
	}}}}}
	var addresses []string
	parts := []string{"a", "b", "c", "d", "caf%C3%A9", "x%2Fy", "%61", "", "a b", "%", "%zz"}
	var add func(address string, deep int)
	add = func(address string, deep int) {
		for _, part := range parts {
			addresses = append(addresses, address+"/"+part)
			if deep > 1 && (part == "a" || address != "") {
				add(address+"/"+part, deep-1)
			}
		}
	}
	add("", 4)

	folder := t.TempDir()
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	input, _ := json.Marshal(map[string]any{"screens": site.Routes[0].Spa.Screens, "addresses": addresses})
	write("input.json", string(input))
	write("find.mjs", jsrt.SpaModules["shugo:spa-find"].Source)
	write("main.mjs", `import { readFileSync } from "node:fs";
import { find } from "./find.mjs";
const { screens, addresses } = JSON.parse(readFileSync(new URL("./input.json", import.meta.url), "utf8"));
console.log(JSON.stringify(addresses.map((address) => find(screens, address)?.screen.pattern ?? "")));`)
	program := os.Getenv("SHUGO_RUNTIME")
	if program == "" {
		program = (&project.Project{}).Runtime()
	}
	command := exec.Command(program, filepath.Join(folder, "main.mjs"))
	var complaints bytes.Buffer
	command.Stderr = &complaints
	output, err := command.Output()
	if err != nil {
		t.Fatalf("%v: %s", err, complaints.String())
	}
	var found []string
	if err := json.Unmarshal(output, &found); err != nil {
		t.Fatal(err)
	}
	screens := 0
	for i, address := range addresses {
		_, screen, _ := site.Spa(address)
		if screen != (found[i] != "") {
			t.Errorf("%s: the server has a screen: %v, the browser: %q", address, screen, found[i])
		}
		if screen {
			screens++
		}
	}
	if screens < 50 || screens > len(addresses)/2 {
		t.Errorf("%d of %d addresses have a screen", screens, len(addresses))
	}
}
