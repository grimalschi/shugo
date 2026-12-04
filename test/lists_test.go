package test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/grimalschi/shugo/internal/evaluate"
)

// The code of a site lists its routes and the paths of their pages with
// site of shugo, as a sitemap does. Whoever reads the paths of a route is
// computed again when the route gets a page or loses one, and only then; a
// getStaticPaths may read the paths of another route, which is listed first.
const listedSite = `
-- shugo.json --
{"database": "data/shop.db"}
-- src/pages/+layout.svelte --
<script>
import Menu from "../components/Menu.svelte"
let { children } = $props()
</script>
<Menu />{@render children()}
-- src/components/Menu.svelte --
<script>
import { site } from "shugo"
const list = site.paths("/categories/[id]")
console.log("menu")
</script>
<nav>{list.map((one) => one.params.id).join(" ")}</nav>
-- src/pages/index.svelte --
<p>home</p>
-- src/pages/about.svelte --
<p>about</p>
-- src/pages/404.svelte --
<p>missing</p>
-- src/pages/admin.spa/index.svelte --
<h1>Admin</h1>
-- src/pages/products/[slug].svelte --
<script module>
import { query } from "shugo"
export function getStaticPaths() {
  return query("products").select("slug").all().map(({ slug }) => ({ params: { slug } }))
}
</script>
<script>
import { page } from "shugo"
const product = query("products").where({ slug: page.params.slug }).first()
console.log("page " + product.slug)
</script>
<h1>{product.title}</h1>
-- src/pages/categories/[id].svelte --
<script module>
import { query } from "shugo"
export const getStaticPaths = () => query("categories").select("id").all().map(({ id }) => ({ params: { id } }))
</script>
<script>
import { page } from "shugo"
console.log("category " + page.params.id)
</script>
<p>{page.params.id}</p>
-- src/pages/sitemap.xml.ts --
import { page, site } from "shugo"
export function GET() {
  console.log("sitemap")
  return site.routes()
    .filter((route) => route.file.endsWith(".svelte"))
    .flatMap((route) => site.paths(route.route))
    .map((one) => new URL(one.path, page.url).href)
    .join("\n")
}
-- src/pages/routes.json.ts --
import { site } from "shugo"
export function GET() {
  console.log("routes")
  return JSON.stringify(site.routes())
}
-- src/pages/sitemaps/products/[page].xml.ts --
import { page, paginate, query, site } from "shugo"
export function getStaticPaths() {
  return paginate(site.paths("/products/[slug]").length, { pageSize: query("settings").get("size").value })
}
export function GET() {
  const part = paginate(site.paths("/products/[slug]"), { pageSize: query("settings").get("size").value })
  console.log("part " + page.params.page)
  return part.data.map((one) => one.params.slug).join(",")
}
-- src/pages/sitemap-index.xml.ts --
import { site } from "shugo"
export function GET() {
  console.log("index")
  return site.paths("/sitemaps/products/[page].xml").map((one) => one.path).join(",")
}
`

func TestListsOfPages(t *testing.T) {
	s := newSite(t, listedSite)
	s.sql(queryRows + `
CREATE TABLE settings (id TEXT PRIMARY KEY, value INTEGER);
INSERT INTO settings VALUES ('size', 2);`)
	s.build()
	s.computed()

	// site.routes() tells of the routes of pages and of files, in their order,
	// without the page for missing addresses and the SPA.
	var listed []struct {
		Route, File string
		Count       int
	}
	if err := json.Unmarshal([]byte(s.page("/routes.json")), &listed); err != nil {
		t.Fatal(err)
	}
	var routes []string
	for _, one := range listed {
		routes = append(routes, one.Route+" "+one.File+" "+strings.Repeat("*", one.Count))
	}
	expect(t, strings.Join(routes, "\n"), strings.Join([]string{
		"/ src/pages/index.svelte *",
		"/about src/pages/about.svelte *",
		"/categories/[id] src/pages/categories/[id].svelte **",
		"/products/[slug] src/pages/products/[slug].svelte ****",
		"/routes.json src/pages/routes.json.ts *",
		"/sitemap-index.xml src/pages/sitemap-index.xml.ts *",
		"/sitemap.xml src/pages/sitemap.xml.ts *",
		"/sitemaps/products/[page].xml src/pages/sitemaps/products/[page].xml.ts **",
	}, "\n"))

	// site.paths() gives the addresses in their order, with their parameters.
	sitemap := func(products ...string) string {
		out := []string{"/", "/about", "/categories/c1", "/categories/c2"}
		for _, slug := range products {
			out = append(out, "/products/"+slug)
		}
		for i := range out {
			out[i] = publishedAt + out[i]
		}
		return strings.Join(out, "\n")
	}
	expect(t, s.page("/sitemap.xml"), sitemap("cup", "jug", "tray", "vase"))
	// The parts read the pages of products in their getStaticPaths: the
	// route of the products is listed first, though it comes later.
	expect(t, s.page("/sitemaps/products/1.xml"), "cup,jug")
	expect(t, s.page("/sitemaps/products/2.xml"), "tray,vase")
	expect(t, s.page("/sitemap-index.xml"), "/sitemaps/products/1.xml,/sitemaps/products/2.xml")
	if !strings.Contains(s.page("/about"), "<nav>c1 c2</nav>") {
		t.Errorf("the menu: %s", s.page("/about"))
	}

	// A change that gives no route a page and takes none recomputes no
	// list reader.
	s.changed(`UPDATE products SET title = 'Big jug' WHERE slug = 'jug'`, "page jug")

	// A new product: its page, whoever read the pages of the products, and,
	// a round later, the parts that its getStaticPaths gives, and whoever
	// read those.
	s.changed(`INSERT INTO products VALUES ('p5', 'bowl', 'Bowl', 4, 'c2')`,
		"index", "page bowl", "part 1", "part 2", "part 3", "routes", "sitemap")
	expect(t, s.page("/sitemap.xml"), sitemap("bowl", "cup", "jug", "tray", "vase"))
	expect(t, s.page("/sitemaps/products/1.xml"), "bowl,cup")
	expect(t, s.page("/sitemaps/products/3.xml"), "vase")
	expect(t, s.page("/sitemap-index.xml"), "/sitemaps/products/1.xml,/sitemaps/products/2.xml,/sitemaps/products/3.xml")

	// One change that reaches both lists: the parts wait for the products
	// within the same request.
	s.changed(`DELETE FROM products WHERE slug = 'bowl'; UPDATE settings SET value = 3 WHERE id = 'size'`,
		"index", "part 1", "part 2", "routes", "sitemap")
	expect(t, s.page("/sitemaps/products/1.xml"), "cup,jug,tray")
	expect(t, s.page("/sitemaps/products/2.xml"), "vase")
	if s.has("/sitemaps/products/3.xml") {
		t.Error("the third part is still there")
	}

	// A shared block that reads a list is computed again once for all the
	// pages that show it.
	s.changed(`INSERT INTO categories VALUES ('c3', 'Hall')`, "category c3", "menu", "routes", "sitemap")
	if !strings.Contains(s.page("/about"), "<nav>c1 c2 c3</nav>") {
		t.Errorf("the menu after a new category: %s", s.page("/about"))
	}

	// A check that computes everything finds nothing that the lists did not
	// tell to compute.
	s.sql(`INSERT INTO products VALUES ('p6', 'pot', 'Pot', 3, 'c1')`)
	report, err := s.run(evaluate.Options{Check: true})
	if err != nil || len(report.Unseen) != 0 {
		t.Fatalf("check: %v, unseen %v", err, report)
	}
	expect(t, s.page("/sitemaps/products/1.xml"), "cup,jug,pot")
}

// A site with no data database lists its pages too.
func TestListsWithoutData(t *testing.T) {
	s := newSite(t, `
-- src/pages/index.svelte --
<p>home</p>
-- src/pages/docs/[name].svelte --
<script module>
export const getStaticPaths = () => ["b", "a"].map((name) => ({ params: { name } }))
</script>
<p>doc</p>
-- src/pages/sitemap.xml.ts --
import { page, site } from "shugo"
export function GET() {
  return site.routes().filter((r) => r.file.endsWith(".svelte")).flatMap((r) => site.paths(r.route)).map((p) => new URL(p.path, page.url).href).join(" ")
}
`)
	s.build()
	expect(t, s.page("/sitemap.xml"), publishedAt+"/ "+publishedAt+"/docs/a "+publishedAt+"/docs/b")
}

func TestListMistakes(t *testing.T) {
	cases := []struct{ name, files, want string }{
		{"its own paths", "-- src/pages/[id].svelte --\n<script module>\nimport { site } from \"shugo\"\nexport const getStaticPaths = () => site.paths(\"/[id]\").map((p) => p)\n</script>\n<p>x</p>",
			"site.paths() in getStaticPaths of /[id] reads the paths of its own route"},
		{"lists that wait for each other", "-- src/pages/a/[x].svelte --\n<script module>\nimport { site } from \"shugo\"\nexport const getStaticPaths = () => site.paths(\"/b/[y]\").map((p) => ({ params: { x: p.params.y } }))\n</script>\n<p>a</p>\n-- src/pages/b/[y].svelte --\n<script module>\nimport { site } from \"shugo\"\nexport const getStaticPaths = () => site.paths(\"/a/[x]\").map((p) => ({ params: { y: p.params.x } }))\n</script>\n<p>b</p>",
			"getStaticPaths of /a/[x] reads the paths of /b/[y], that of /b/[y] reads the paths of /a/[x]: a list of pages cannot wait for itself"},
		{"a route there is not", "-- src/pages/index.svelte --\n<script>\nimport { site } from \"shugo\"\nconst list = site.paths(\"/nope\")\n</script>\n<p>{list.length}</p>",
			`site.paths("/nope"): the site has no such route; site.routes() names the routes as their files do: /`},
		{"the page for missing addresses", "-- src/pages/404.svelte --\n<p>none</p>\n-- src/pages/index.svelte --\n<script>\nimport { site } from \"shugo\"\nconst list = site.paths(\"/404\")\n</script>\n<p>{list.length}</p>",
			`site.paths("/404"): /404 is the page for missing addresses, shown at any of them`},
		{"routes at the top of a module", "-- src/lib/all.ts --\nimport { site } from \"shugo\"\nexport const all = site.routes()\n-- src/pages/index.svelte --\n<script>\nimport { all } from \"../lib/all\"\n</script>\n<p>{all.length}</p>",
			"site.routes() is asked while nothing is computed"},
	}
	for _, c := range cases {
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
