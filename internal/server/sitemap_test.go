package server

import (
	"slices"
	"strings"
	"testing"

	"github.com/grimalschi/shugo/internal/render"
	"github.com/grimalschi/shugo/internal/skeleton"
	"github.com/grimalschi/shugo/internal/store"
)

// The site of these tests is published at one address.
const origin = "https://shop.example"

var published = render.Publication{Origin: origin}

// aboutOf asks for a file about the site as the server does.
func aboutOf(t *testing.T, p *Pages, public []string, publication render.Publication, name string) (string, bool) {
	t.Helper()
	var body []byte
	var found bool
	err := p.store.View(func(v *store.View) error {
		site, err := p.skeleton(v)
		if err != nil {
			return err
		}
		about := aboutSite{ctx: t.Context(), view: v, site: site, publication: publication, public: func(name string) bool { return slices.Contains(public, name) }}
		body, found, err = about.file(name)
		return err
	})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return string(body), found
}

// locs returns the addresses a file of a sitemap lists.
func locs(body string) []string {
	var out []string
	for _, part := range strings.Split(body, "<loc>")[1:] {
		address, _, _ := strings.Cut(part, "</loc>")
		out = append(out, address)
	}
	return out
}

func shopSkeleton() skeleton.Site {
	static := func(pattern string, parts ...string) skeleton.Route {
		r := skeleton.Route{Pattern: pattern}
		for _, part := range parts {
			r.Segments = append(r.Segments, skeleton.Segment{Text: part})
		}
		return r
	}
	return skeleton.Site{
		Files: []skeleton.File{{Path: "src/pages/any.svelte"}},
		Routes: []skeleton.Route{
			0: static("/"),
			1: static("/about", "about"),
			2: static("/404", "404"),
			3: {Pattern: "/products/[slug]", Segments: []skeleton.Segment{{Text: "products"}, {Param: "slug"}}},
			4: {Pattern: "/a-b/[c]", Segments: []skeleton.Segment{{Text: "a-b"}, {Param: "c"}}},
			5: {Pattern: "/a/b/[c]", Segments: []skeleton.Segment{{Text: "a"}, {Text: "b"}, {Param: "c"}}},
			6: {Pattern: "/feed.xml", Segments: []skeleton.Segment{{Text: "feed"}}, Extension: ".xml"},
			7: {Pattern: "/admin", Segments: []skeleton.Segment{{Text: "admin"}}, Spa: &skeleton.Spa{}},
			8: {Pattern: "/docs/[...path]", Segments: []skeleton.Segment{{Text: "docs"}, {Rest: "path"}}},
		},
	}
}

var shopPages = map[string]int{
	"/": 0, "/about": 1, "/404": 2, "/feed.xml": 6, "/admin": 7,
	"/products/a&b": 3, "/products/cup": 3, "/products/jug": 3, "/products/tray": 3, "/products/vase": 3, "/products/éclair": 3, "/products/x y": 3,
	"/a-b/one": 4, "/a/b/two": 5,
}

// The server makes the sitemap of the pages a search engine may index: an
// index, a file of the pages without parameters and files of every route
// with them, cut by the limit of a file, in the order of the addresses.
func TestSitemap(t *testing.T) {
	defer func(n int) { perSitemap = n }(perSitemap)
	perSitemap = 3
	p := listing(t, shopSkeleton(), shopPages)

	index, found := aboutOf(t, p, nil, published, "sitemap.xml")
	if !found || !strings.HasPrefix(index, `<?xml version="1.0" encoding="UTF-8"?>`+"\n"+`<sitemapindex xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">`) {
		t.Fatalf("the index: %v\n%s", found, index)
	}
	// The pages without parameters first, then the routes by their names; of
	// two routes that would be named alike, the second gets a number. A
	// route without pages, the files of modules, the SPA and the page for
	// missing addresses have no file.
	want := []string{"sitemap-pages-1.xml", "sitemap-a-b-c-1.xml", "sitemap-a-b-c-2-1.xml", "sitemap-products-slug-1.xml", "sitemap-products-slug-2.xml", "sitemap-products-slug-3.xml"}
	for i := range want {
		want[i] = origin + "/" + want[i]
	}
	if got := locs(index); !slices.Equal(got, want) {
		t.Errorf("the index lists %v\nwant %v", got, want)
	}
	for name, want := range map[string][]string{
		"sitemap-pages-1.xml":   {"/", "/about"},
		"sitemap-a-b-c-1.xml":   {"/a-b/one"},
		"sitemap-a-b-c-2-1.xml": {"/a/b/two"},
		// As an address writes them, and as XML does.
		"sitemap-products-slug-1.xml": {"/products/a&amp;b", "/products/cup", "/products/jug"},
		"sitemap-products-slug-2.xml": {"/products/tray", "/products/vase", "/products/x%20y"},
		"sitemap-products-slug-3.xml": {"/products/%C3%A9clair"},
	} {
		body, found := aboutOf(t, p, nil, published, name)
		for i := range want {
			want[i] = origin + want[i]
		}
		if !found || !slices.Equal(locs(body), want) || !strings.HasSuffix(body, "</urlset>\n") {
			t.Errorf("%s: %v %v\nwant %v", name, found, locs(body), want)
		}
	}
	for _, name := range []string{"sitemap-products-slug-4.xml", "sitemap-products-slug-0.xml", "sitemap-products-slug-01.xml", "sitemap-products-slug.xml", "sitemap-pages-2.xml", "sitemap-products-slug-9223372036854775807.xml", "sitemap-docs-path-1.xml", "sitemap-feed-1.xml", "sitemap-.xml", "about.xml"} {
		if _, found := aboutOf(t, p, nil, published, name); found {
			t.Errorf("%s is a file of the sitemap", name)
		}
	}
	if robots, found := aboutOf(t, p, nil, published, "robots.txt"); !found || robots != "User-agent: *\nAllow: /\n\nSitemap: https://shop.example/sitemap.xml\n" {
		t.Errorf("robots.txt: %v %q", found, robots)
	}
}

// A page that says noindex is not in the sitemap: by itself, or by a shared
// block it shows, however deep.
func TestSitemapWithoutNoindex(t *testing.T) {
	p := listing(t, shopSkeleton(), shopPages,
		// /about says it itself. So does the shared block 5, which /about and
		// /products/jug show, and the shared block 6 too, which the jug and
		// /products/tray show; the block 9 shows itself through 10 and is
		// shown by /a-b/one. The block 7 says nothing.
		"UPDATE page SET noindex = 1 WHERE path = '/about'",
		"INSERT INTO shared (id, name, noindex, hash, record, reads, version) VALUES (5, '5', 1, x'', x'', x'', 1), (6, '6', 0, x'', x'', x'', 1), (7, '7', 0, x'', x'', x'', 1), (9, '9', 1, x'', x'', x'', 1), (10, '10', 0, x'', x'', x'', 1)",
		"INSERT INTO shows (shared, user) VALUES (5, '/about'), (5, '/products/jug'), (5, '6'), (6, '/products/jug'), (6, '/products/tray'), (7, '/products/cup'), (9, '10'), (9, '/a-b/one'), (9, '/gone'), (10, '9')")
	index, _ := aboutOf(t, p, nil, published, "sitemap.xml")
	if got, want := locs(index), []string{origin + "/sitemap-pages-1.xml", origin + "/sitemap-a-b-c-2-1.xml", origin + "/sitemap-products-slug-1.xml"}; !slices.Equal(got, want) {
		t.Errorf("the index lists %v\nwant %v", got, want)
	}
	pages, _ := aboutOf(t, p, nil, published, "sitemap-pages-1.xml")
	products, _ := aboutOf(t, p, nil, published, "sitemap-products-slug-1.xml")
	if got := strings.Join(append(locs(pages), locs(products)...), " "); got != strings.ReplaceAll("@/ @/products/a&amp;b @/products/cup @/products/vase @/products/x%20y @/products/%C3%A9clair", "@", origin) {
		t.Errorf("listed: %s", got)
	}

	// With every page closed there is no sitemap.
	p = listing(t, shopSkeleton(), shopPages, "UPDATE page SET noindex = 1")
	for _, name := range []string{"sitemap.xml", "sitemap-pages-1.xml", "sitemap-products-slug-1.xml"} {
		if _, found := aboutOf(t, p, nil, published, name); found {
			t.Errorf("%s of no pages", name)
		}
	}
}

// A site of SPAs and of files alone has nothing to list: no sitemap, and a
// robots.txt that names none.
func TestNoSitemapWithoutPages(t *testing.T) {
	site := shopSkeleton()
	site.Routes = []skeleton.Route{site.Routes[2], site.Routes[6], site.Routes[7]} // /404, /feed.xml, /admin
	p := listing(t, site, map[string]int{"/404": 0, "/feed.xml": 1, "/admin": 2})
	if _, found := aboutOf(t, p, nil, published, "sitemap.xml"); found {
		t.Error("a sitemap of no pages")
	}
	if robots, _ := aboutOf(t, p, nil, published, "robots.txt"); robots != "User-agent: *\nAllow: /\n" {
		t.Errorf("robots.txt of a site without a sitemap: %q", robots)
	}
}

// What stands around the records of a page closes it too: the document of the
// project, which is around every page, and HTML the host adds to a route.
func TestSitemapWithoutNoindexAround(t *testing.T) {
	const tag = `<meta name="robots" content="noindex">`
	closed, commented := shopSkeleton(), shopSkeleton()
	closed.Shell = skeleton.Shell{Before: "<html><head>" + tag, Middle: "</head><body>", After: "</body></html>"}
	commented.Shell = skeleton.Shell{Before: "<html><head><!-- " + tag + " -->", Middle: "</head><body>", After: "</body></html>"}
	all := []string{"pages", "a-b-c", "a-b-c-2", "products-slug"}
	for name, c := range map[string]struct {
		site   skeleton.Site
		inject []render.Injection
		want   []string
	}{
		"nothing":                     {shopSkeleton(), nil, all},
		"the document":                {closed, nil, nil},
		"a comment in the document":   {commented, nil, all},
		"the host, on every page":     {shopSkeleton(), []render.Injection{{Route: "*", Head: tag}}, nil},
		"the host, on the products":   {shopSkeleton(), []render.Injection{{Route: "/products/[slug]", Head: tag}}, []string{"pages", "a-b-c", "a-b-c-2"}},
		"the host, in the body":       {shopSkeleton(), []render.Injection{{Route: "/a-b/[c]", Body: tag}}, []string{"pages", "a-b-c-2", "products-slug"}},
		"the host, something else":    {shopSkeleton(), []render.Injection{{Route: "*", Head: "<script>1</script>", Body: "<p>noindex</p>"}}, all},
		"the host, on no page at all": {shopSkeleton(), []render.Injection{{Route: "/nowhere", Head: tag}}, all},
	} {
		p := listing(t, c.site, shopPages)
		publication := render.Publication{Origin: origin, Inject: c.inject}
		index, found := aboutOf(t, p, nil, publication, "sitemap.xml")
		var want []string
		for _, group := range c.want {
			want = append(want, origin+"/sitemap-"+group+"-1.xml")
		}
		if got := locs(index); !slices.Equal(got, want) || found != (len(want) > 0) {
			t.Errorf("%s: %v, the index lists %v\nwant %v", name, found, got, want)
		}
		if robots, _ := aboutOf(t, p, nil, publication, "robots.txt"); strings.Contains(robots, "Sitemap:") != found {
			t.Errorf("%s: robots.txt %q", name, robots)
		}
	}
	// One page without parameters, and not the others.
	p := listing(t, shopSkeleton(), shopPages)
	pages, _ := aboutOf(t, p, nil, render.Publication{Origin: origin, Inject: []render.Injection{{Route: "/about", Head: tag}}}, "sitemap-pages-1.xml")
	if got := locs(pages); !slices.Equal(got, []string{origin + "/"}) {
		t.Errorf("with /about closed by the host: %v", got)
	}
}

// A project that answers /sitemap.xml itself has no sitemap of the server,
// and its robots.txt, if the server makes it, names the project's.
func TestSitemapOfTheProject(t *testing.T) {
	withModule := shopSkeleton()
	withModule.Routes = append(withModule.Routes, skeleton.Route{Pattern: "/sitemap.xml", Segments: []skeleton.Segment{{Text: "sitemap"}}, Extension: ".xml"})
	pages := map[string]int{"/sitemap.xml": len(withModule.Routes) - 1}
	for address, route := range shopPages {
		pages[address] = route
	}
	redirected := shopSkeleton()
	redirected.Redirects = map[string]string{"/sitemap.xml": "/feed.xml"}
	for name, c := range map[string]struct {
		p      *Pages
		public []string
	}{
		"a module among the pages": {listing(t, withModule, pages), nil},
		"a file of public/":        {listing(t, shopSkeleton(), shopPages), []string{"sitemap.xml"}},
		"a redirect":               {listing(t, redirected, shopPages), nil},
	} {
		for _, file := range []string{"sitemap.xml", "sitemap-pages-1.xml", "sitemap-products-slug-1.xml"} {
			if _, found := aboutOf(t, c.p, c.public, published, file); found {
				t.Errorf("%s: the server gives %s", name, file)
			}
		}
		if robots, found := aboutOf(t, c.p, c.public, published, "robots.txt"); !found || !strings.HasSuffix(robots, "\nSitemap: https://shop.example/sitemap.xml\n") {
			t.Errorf("%s: robots.txt %v %q", name, found, robots)
		}
	}
}

// A store that Shugo did not make gives no sitemap Shugo could not have made,
// and takes no more memory than a request may.
func TestSitemapOfAStoreNotMadeByShugo(t *testing.T) {
	const users = `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 20) INSERT INTO shows (shared, user) SELECT 5, '/' || i || printf('%.*c', 1000000, 'x') FROM n`
	for name, c := range map[string]struct {
		pages      map[string]int
		statements []string
		want       string
	}{
		"a page its route cannot give": {map[string]int{"/products/cup": 3, "/products/deep/er": 3}, nil,
			`the page "/products/deep/er" under the route /products/[slug]`},
		"a shared block on 20 MB of addresses": {map[string]int{"/products/cup": 3},
			[]string{"INSERT INTO shared (id, name, noindex, hash, record, reads, version) VALUES (5, '5', 1, x'', x'', x'', 1)", users},
			"more than one request may read"},
	} {
		err := listing(t, shopSkeleton(), c.pages, c.statements...).store.View(func(v *store.View) error {
			site := shopSkeleton()
			about := aboutSite{ctx: t.Context(), view: v, site: &site, publication: published, public: func(string) bool { return false }}
			_, _, err := about.file("sitemap-products-slug-1.xml")
			return err
		})
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
