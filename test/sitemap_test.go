package test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/grimalschi/shugo/internal/robots"
)

// A project that writes no sitemap and no robots.txt gets both from the
// server and from the export. The sitemap lists the pages a search engine may
// index: a page that says noindex is left out, whether the tag stands in the
// page, in the layout of its folder or in a component, and whether it is
// written out or follows the data.
const mappedSite = `
-- shugo.json --
{"database": "data/shop.db"}
-- src/pages/+layout.svelte --
<script>
let { children } = $props()
</script>
<main>{@render children()}</main>
-- src/pages/index.svelte --
<h1>Shop</h1>
-- src/pages/about.svelte --
<h1>About</h1>
-- src/pages/404.svelte --
<h1>Nothing here</h1>
-- src/pages/admin.spa/index.svelte --
<h1>Admin</h1>
-- src/pages/cart.svelte --
<svelte:head><meta name="robots" content="noindex" /></svelte:head>
<h1>Cart</h1>
-- src/pages/account/+layout.svelte --
<script>
let { children } = $props()
</script>
<svelte:head><meta name="robots" content="noindex, nofollow" /></svelte:head>
<section>{@render children()}</section>
-- src/pages/account/orders.svelte --
<h1>Orders</h1>
-- src/components/Seo.svelte --
<script>
let { title, noindex = false } = $props()
</script>
<svelte:head>
  <title>{title}</title>
  {#if noindex}<meta name="robots" content="noindex" />{/if}
</svelte:head>
-- src/pages/thanks.svelte --
<script>
import Seo from "../components/Seo.svelte"
</script>
<Seo title="Thanks" noindex />
<h1>Thanks</h1>
-- src/pages/products/[slug].svelte --
<script module>
import { query, page } from "shugo"
export function getStaticPaths() {
  return query("products").select("slug").all().map(({ slug }) => ({ params: { slug } }))
}
</script>
<script>
import Seo from "../../components/Seo.svelte"
const product = query("products").where({ slug: page.params.slug }).first()
console.log("page " + product.slug)
</script>
<Seo title={product.title} noindex={product.price > 9} />
<h1>{product.title}</h1>
-- src/components/Gate.svelte --
<script>
import { query } from "shugo"
let { id } = $props()
const category = query("categories").get(id)
console.log("gate " + id)
</script>
<svelte:head>{#if category.title === "Closed"}<meta name="robots" content="noindex" />{/if}</svelte:head>
-- src/pages/categories/[id].svelte --
<script module>
import { query, page } from "shugo"
export const getStaticPaths = () => query("categories").select("id").all().map(({ id }) => ({ params: { id } }))
</script>
<script>
import Gate from "../../components/Gate.svelte"
console.log("category " + page.params.id)
</script>
<Gate id={page.params.id} />
<h1>Category</h1>
-- src/pages/api/[slug].json.ts --
import { query, page } from "shugo"
export const getStaticPaths = () => query("products").select("slug").all().map(({ slug }) => ({ params: { slug } }))
export const GET = () => JSON.stringify(query("products").where({ slug: page.params.slug }).first().title)
`

var locOfSitemap = regexp.MustCompile(`<loc>([^<]*)</loc>`)

// listedIn returns the addresses a file of a sitemap lists, without the
// address of the site.
func listedIn(body string) []string {
	out := []string{}
	for _, m := range locOfSitemap.FindAllStringSubmatch(body, -1) {
		out = append(out, strings.TrimPrefix(m[1], publishedAt))
	}
	return out
}

func TestSitemapOfTheServer(t *testing.T) {
	s := newSite(t, mappedSite)
	s.sql(queryRows) // jug 10, cup 5, tray 7, vase 9
	s.build()
	s.computed()
	ts := serve(t, s)
	file := func(address string) string {
		t.Helper()
		status, header, body := get(t, ts, address)
		if want := "text/xml"; status != 200 || !strings.HasPrefix(header.Get("Content-Type"), want) || header.Get("ETag") == "" {
			t.Fatalf("%s: %d %s", address, status, header.Get("Content-Type"))
		}
		return body
	}
	listed := func(address string, want ...string) {
		t.Helper()
		if got := listedIn(file(address)); !slices.Equal(got, want) {
			t.Errorf("%s lists %v, want %v", address, got, want)
		}
	}

	if status, header, body := get(t, ts, "/robots.txt"); status != 200 || !strings.HasPrefix(header.Get("Content-Type"), "text/plain") || body != "User-agent: *\nAllow: /\n\nSitemap: "+publishedAt+"/sitemap.xml\n" {
		t.Errorf("robots.txt: %d %s %q", status, header.Get("Content-Type"), body)
	}
	// The index, then the pages without parameters together and those of
	// the products apart. The cart says noindex itself, the orders by the
	// layout of their folder, the thanks and the jug, which costs over 9, by
	// a component; the page for missing addresses, the SPA and the files of
	// the module are no pages to list.
	listed("/sitemap.xml", "/sitemap-pages-1.xml", "/sitemap-categories-id-1.xml", "/sitemap-products-slug-1.xml")
	listed("/sitemap-pages-1.xml", "/", "/about")
	listed("/sitemap-categories-id-1.xml", "/categories/c1", "/categories/c2")
	listed("/sitemap-products-slug-1.xml", "/products/cup", "/products/tray", "/products/vase")
	for _, address := range []string{"/sitemap-products-slug-2.xml", "/sitemap-api-slug-1.xml", "/sitemap-pages-2.xml"} {
		if status, _, _ := get(t, ts, address); status != 404 {
			t.Errorf("%s: %d", address, status)
		}
	}

	// The sitemap follows the pages as they are: a price closes one product
	// and opens another, each computed alone; a new product comes into the
	// sitemap, and one that is gone leaves it. Nothing is computed for the
	// sitemap itself.
	s.changed(`UPDATE products SET price = 12 WHERE slug = 'cup'; UPDATE products SET price = 3 WHERE slug = 'jug'`, "page cup", "page jug")
	listed("/sitemap-products-slug-1.xml", "/products/jug", "/products/tray", "/products/vase")
	s.changed(`INSERT INTO products VALUES ('p5', 'bowl', 'Bowl', 4, 'c2')`, "page bowl")
	s.changed(`DELETE FROM products WHERE slug = 'vase'`)
	listed("/sitemap-products-slug-1.xml", "/products/bowl", "/products/jug", "/products/tray")
	// A component kept once for its props closes the page that shows it when
	// its own data says so: the component is computed, the page is not, and
	// the sitemap follows all the same.
	s.changed(`UPDATE categories SET title = 'Closed' WHERE id = 'c2'`, "gate c2")
	listed("/sitemap-categories-id-1.xml", "/categories/c1")
	s.changed(`UPDATE categories SET title = 'Garden' WHERE id = 'c2'`, "gate c2")
	listed("/sitemap-categories-id-1.xml", "/categories/c1", "/categories/c2")

	// The export writes the same files when it is told the address of the
	// site, and the same as a site built anew from the same data has.
	out := filepath.Join(s.root, "dist")
	read := func(folder, name string) string {
		data, _ := os.ReadFile(filepath.Join(folder, name))
		return string(data)
	}
	s.exportAt(out, publishedAt)
	for _, name := range []string{"robots.txt", "sitemap.xml", "sitemap-pages-1.xml", "sitemap-categories-id-1.xml", "sitemap-products-slug-1.xml"} {
		_, _, served := get(t, ts, "/"+name)
		if got := read(out, name); got == "" || got != served {
			t.Errorf("%s of the export:\n%s\nof the server:\n%s", name, got, served)
		}
	}
	fresh := newSite(t, mappedSite)
	if err := os.MkdirAll(filepath.Join(fresh.root, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(s.root, "data", "shop.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fresh.root, "data", "shop.db"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	fresh.build()
	freshOut := filepath.Join(fresh.root, "dist")
	fresh.exportAt(freshOut, publishedAt)
	for _, name := range []string{"robots.txt", "sitemap.xml", "sitemap-pages-1.xml", "sitemap-categories-id-1.xml", "sitemap-products-slug-1.xml"} {
		if read(out, name) != read(freshOut, name) {
			t.Errorf("%s after updates:\n%s\nbuilt anew:\n%s", name, read(out, name), read(freshOut, name))
		}
	}
	if done := s.exportAt(out, publishedAt); done.Written != 0 || done.Removed != 0 {
		t.Errorf("an export of the same site: %+v", done)
	}

	// With every product closed the products have no file, and the export
	// removes the one it wrote.
	s.changed(`UPDATE products SET price = 50`, "page bowl", "page cup", "page jug", "page tray")
	listed("/sitemap.xml", "/sitemap-pages-1.xml", "/sitemap-categories-id-1.xml")
	if done := s.exportAt(out, publishedAt); read(out, "sitemap-products-slug-1.xml") != "" || done.Removed != 1 {
		t.Errorf("after the products are closed: %+v", done)
	}
	// Without the address of the site the export has nothing to write into
	// the files, says so, and removes those it wrote before.
	done := s.exportAt(out, "")
	if !slices.Equal(done.Unaddressed, []string{"sitemap.xml", "robots.txt"}) || read(out, "sitemap.xml") != "" || read(out, "robots.txt") != "" || read(out, "sitemap-pages-1.xml") != "" {
		t.Errorf("an export without the address of the site: %+v", done)
	}
}

// The sitemap and the pages agree on every way to write the tag: a page is in
// the sitemap when its HTML, as the server gives it, does not say noindex. The
// name of a page tells which it is.
func TestSitemapAgreesWithThePages(t *testing.T) {
	s := newSite(t, `
-- src/document.html --
<!doctype html>
<html><head><!-- <meta name="robots" content="noindex"> -->%shugo.head%</head><body>%shugo.body%</body></html>
-- src/components/Meta.svelte --
<script>
let { noindex = false } = $props()
</script>
<meta name="author" content="a">{#if noindex}<meta name="robots" content="noindex">{/if}
-- src/components/Deep.svelte --
<script>
import Meta from "./Meta.svelte"
let { noindex = false } = $props()
</script>
<Meta {noindex} />
-- src/components/Wrap.svelte --
<script>
let { children } = $props()
</script>
<meta name="author" content="a">{@render children()}
-- src/components/Head.svelte --
<script>
let { children } = $props()
</script>
<svelte:head>{@render children()}</svelte:head>
-- src/pages/open.svelte --
<h1>Open</h1>
-- src/pages/closed-unquoted.svelte --
<svelte:head><meta content=noindex name=robots></svelte:head>
-- src/pages/closed-spread.svelte --
<script>
const tag = { content: "NoIndex, NoFollow", name: "Robots" }
</script>
<svelte:head><meta {...tag}></svelte:head>
-- src/pages/closed-html.svelte --
<script>
const tag = "<META CONTENT='NONE' NAME='ROBOTS'>"
</script>
<svelte:head>{@html tag}</svelte:head>
-- src/pages/closed-canonical.svelte --
<script>
import { page } from "shugo"
</script>
<svelte:head><link rel="canonical" href={page.url.href}><meta name="robots" content="noindex"></svelte:head>
-- src/pages/closed-component.svelte --
<script>
import Meta from "../components/Meta.svelte"
</script>
<svelte:head><Meta noindex /></svelte:head>
-- src/pages/open-component.svelte --
<script>
import Meta from "../components/Meta.svelte"
</script>
<svelte:head><Meta /></svelte:head>
-- src/pages/closed-deep.svelte --
<script>
import Deep from "../components/Deep.svelte"
</script>
<svelte:head><Deep noindex /></svelte:head>
-- src/pages/open-deep.svelte --
<script>
import Deep from "../components/Deep.svelte"
</script>
<svelte:head><Deep /></svelte:head>
-- src/pages/closed-given.svelte --
<script>
import Wrap from "../components/Wrap.svelte"
</script>
<svelte:head><Wrap><meta name="robots" content="noindex"></Wrap></svelte:head>
-- src/pages/open-given.svelte --
<script>
import Wrap from "../components/Wrap.svelte"
</script>
<svelte:head><Wrap><meta name="rating" content="general"></Wrap></svelte:head>
-- src/pages/closed-given-to-head.svelte --
<script>
import Head from "../components/Head.svelte"
</script>
<Head><meta name="robots" content="noindex"></Head>
-- src/pages/closed-body.svelte --
<div><meta name="robots" content="noindex"></div>
-- src/pages/open-text.svelte --
<script>
const tag = '<meta name="robots" content="noindex">'
</script>
<svelte:head><title>{tag}</title></svelte:head>
<pre>{tag}</pre>
-- src/pages/open-script.svelte --
<script>
import { page } from "shugo"
const about = JSON.stringify({ url: page.url.href, text: '<meta name="robots" content="noindex">' })
const script = '<script type="application/ld+json">' + about + "</scr" + "ipt>"
</script>
<svelte:head>{@html script}</svelte:head>
-- src/pages/open-one-robot.svelte --
<svelte:head><meta name="googlebot" content="noindex"></svelte:head>
`)
	s.build()
	ts := serve(t, s)
	var open []string
	files, err := filepath.Glob(filepath.Join(s.root, "src", "pages", "*.svelte"))
	if err != nil || len(files) == 0 {
		t.Fatal(err, files)
	}
	for _, file := range files {
		address := "/" + strings.TrimSuffix(filepath.Base(file), ".svelte")
		status, _, body := get(t, ts, address)
		closed := strings.HasPrefix(address, "/closed")
		if status != 200 || robots.Noindex([]byte(body)) != closed {
			t.Errorf("%s: %d, closed %v\n%s", address, status, !closed, body)
		}
		if !closed {
			open = append(open, address)
		}
	}
	slices.Sort(open)
	if _, _, body := get(t, ts, "/sitemap-pages-1.xml"); !slices.Equal(listedIn(body), open) {
		t.Errorf("the sitemap lists %v\nwant %v", listedIn(body), open)
	}
}

// With the tag in the document every page is closed: the site has nothing to
// list and no sitemap.
func TestNoSitemapOfAClosedSite(t *testing.T) {
	s := newSite(t, `
-- src/document.html --
<!doctype html>
<html><head><meta name="robots" content="noindex">%shugo.head%</head><body>%shugo.body%</body></html>
-- src/pages/index.svelte --
<h1>Home</h1>
`)
	s.build()
	ts := serve(t, s)
	if status, _, body := get(t, ts, "/sitemap.xml"); status != 404 {
		t.Errorf("the sitemap: %d %s", status, body)
	}
	if status, _, body := get(t, ts, "/robots.txt"); status != 200 || body != "User-agent: *\nAllow: /\n" {
		t.Errorf("robots.txt: %d %q", status, body)
	}
	out := filepath.Join(s.root, "dist")
	s.exportAt(out, publishedAt)
	if _, err := os.Stat(filepath.Join(out, "sitemap.xml")); err == nil {
		t.Error("the export wrote a sitemap")
	}
}

// A project that answers /sitemap.xml or /robots.txt itself keeps its own,
// each apart: the server makes no sitemap beside the project's, and its
// robots.txt names the project's sitemap.
func TestSitemapOfTheProjectStays(t *testing.T) {
	pages := `
-- src/pages/index.svelte --
<h1>Home</h1>
-- src/pages/docs/[name].svelte --
<script module>
export const getStaticPaths = () => [{ params: { name: "a" } }]
</script>
<p>doc</p>
`
	for name, c := range map[string]struct {
		files   string
		sitemap string // what /sitemap.xml answers
		robots  string
		parts   int // the status of a file of the server's sitemap
	}{
		"a module of the sitemap": {
			files:   "-- src/pages/sitemap.xml.ts --\nexport const GET = () => \"<urlset>own</urlset>\"\n",
			sitemap: "<urlset>own</urlset>", robots: "User-agent: *\nAllow: /\n\nSitemap: " + publishedAt + "/sitemap.xml\n", parts: 404,
		},
		"a file of the sitemap": {
			files:   "-- public/sitemap.xml --\n<urlset>file</urlset>\n",
			sitemap: "<urlset>file</urlset>", robots: "User-agent: *\nAllow: /\n\nSitemap: " + publishedAt + "/sitemap.xml\n", parts: 404,
		},
		"a module of robots.txt": {
			files:  "-- src/pages/robots.txt.ts --\nexport const GET = () => \"User-agent: *\\nDisallow: /docs\\n\"\n",
			robots: "User-agent: *\nDisallow: /docs\n", parts: 200,
		},
		"a file of robots.txt": {
			files:  "-- public/robots.txt --\nUser-agent: nobody\n",
			robots: "User-agent: nobody", parts: 200,
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSite(t, pages+c.files)
			s.build()
			ts := serve(t, s)
			if _, _, body := get(t, ts, "/robots.txt"); body != c.robots {
				t.Errorf("robots.txt: %q", body)
			}
			_, _, sitemap := get(t, ts, "/sitemap.xml")
			if c.sitemap != "" && sitemap != c.sitemap {
				t.Errorf("sitemap.xml: %q", sitemap)
			}
			if c.sitemap == "" && !slices.Equal(listedIn(sitemap), []string{"/sitemap-pages-1.xml", "/sitemap-docs-name-1.xml"}) {
				t.Errorf("the sitemap of the server: %q", sitemap)
			}
			for _, address := range []string{"/sitemap-pages-1.xml", "/sitemap-docs-name-1.xml"} {
				if status, _, _ := get(t, ts, address); status != c.parts {
					t.Errorf("%s: %d, want %d", address, status, c.parts)
				}
			}
			// The export leaves the same files.
			out := filepath.Join(s.root, "dist")
			s.exportAt(out, publishedAt)
			robots, _ := os.ReadFile(filepath.Join(out, "robots.txt"))
			_, partErr := os.Stat(filepath.Join(out, "sitemap-pages-1.xml"))
			if string(robots) != c.robots || (partErr == nil) != (c.parts == 200) {
				t.Errorf("the export: robots.txt %q, a file of the server's sitemap: %v", robots, partErr == nil)
			}
		})
	}
}

// The command tells when it wrote no sitemap for lack of the address.
func TestExportTellsOfTheSitemap(t *testing.T) {
	s := newSite(t, "-- src/pages/index.svelte --\n<h1>Home</h1>\n")
	s.build()
	s.store.Close()
	out := filepath.Join(s.root, "dist")
	stdout, stderr, status := shugo(t, "export", "-out", out, s.root)
	if status != 0 || !strings.Contains(stdout, "wrote no sitemap.xml and no robots.txt: tell it with -site") {
		t.Errorf("an export without -site: %d %s %s", status, stdout, stderr)
	}
	stdout, stderr, status = shugo(t, "export", "-out", out, "-site", "https://shop.example", s.root)
	sitemap, _ := os.ReadFile(filepath.Join(out, "sitemap-pages-1.xml"))
	if status != 0 || strings.Contains(stdout, "wrote no") || !strings.Contains(string(sitemap), "<loc>https://shop.example/</loc>") {
		t.Errorf("an export with -site: %d %s %s\n%s", status, stdout, stderr, sitemap)
	}
}
