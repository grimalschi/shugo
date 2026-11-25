package route

import (
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	cases := []struct{ file, pattern string }{
		{"index.svelte", "/"},
		{"about.svelte", "/about"},
		{"blog/index.svelte", "/blog"},
		{"blog/[slug].svelte", "/blog/[slug]"},
		{"docs/[...path].svelte", "/docs/[...path]"},
		{"(shop)/cart.svelte", "/cart"},
		{"(shop)/products/[id]/reviews.svelte", "/products/[id]/reviews"},
		{"404.svelte", "/404"},
		{"café/index.svelte", "/café"},
		// A module gives files of the type its name tells.
		{"sitemap.xml.ts", "/sitemap.xml"},
		{"robots.txt.js", "/robots.txt"},
		{"blog/index.xml.ts", "/blog/index.xml"},
		{"api/[id].json.ts", "/api/[id].json"},
		{"(feeds)/rss.xml.ts", "/rss.xml"},
	}
	for _, c := range cases {
		r, ok, err := Parse(c.file)
		if err != nil || !ok {
			t.Errorf("%s: %v %v", c.file, ok, err)
			continue
		}
		if got := r.Pattern(); got != c.pattern {
			t.Errorf("%s: got %s, want %s", c.file, got, c.pattern)
		}
	}
}

func TestParseSkipsAndErrors(t *testing.T) {
	for _, file := range []string{
		"_parts/card.svelte",
		"blog/_draft.svelte",
		"index.island.svelte",
		"(shop)/products/[id]/Cart.island.svelte",
		"blog/readme.md",
		"blog/_posts.ts",
		"_lib/feed.ts",
	} {
		if _, ok, err := Parse(file); ok || err != nil {
			t.Errorf("%s: %v %v", file, ok, err)
		}
	}
	errors := map[string]string{
		"blog/+page.svelte": "kept for the framework",
		"[...all]/x.svelte": "must be the last part",
		"post-[id].svelte":  "mixes text and a parameter",
		"[a]/[a].svelte":    "is there twice",
		"[my-id].svelte":    "is not a name of a parameter",
		"api/data.ts":       "its name tells the type of that file before .ts: sitemap.xml.ts gives /sitemap.xml",
		"feed.x-y.ts":       "its name tells the type",
		"post-[id].json.ts": "mixes text and a parameter",
	}
	for file, want := range errors {
		if _, _, err := Parse(file); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", file, err, want)
		}
	}
}

func TestOrder(t *testing.T) {
	files := []string{"[...all].svelte", "products/[slug].svelte", "[section]/new.svelte", "products/new.svelte", "index.svelte", "products/index.svelte", "products/[id].json.ts", "sitemap.xml.ts"}
	var routes []Route
	for _, file := range files {
		r, _, _ := Parse(file)
		routes = append(routes, r)
	}
	Sort(routes, func(r Route) Route { return r })
	var got []string
	for _, r := range routes {
		got = append(got, r.Pattern())
	}
	want := "/ /sitemap.xml /products /products/new /products/[id].json /products/[slug] /[section]/new /[...all]"
	if strings.Join(got, " ") != want {
		t.Errorf("\n got %s\nwant %s", strings.Join(got, " "), want)
	}
}

// An SPA is one document, whose address is known; the addresses of its
// screens start with it, and their names are read as those of pages.
func TestParseSpa(t *testing.T) {
	for path, want := range map[string]string{
		"admin.spa":                   "/admin",
		"(shop)/admin.spa":            "/admin",
		"shop/admin.spa":              "/shop/admin",
		"login.spa.svelte":            "/login",
		"account/login.spa.svelte":    "/account/login",
		"index.spa.svelte":            "/",
		"account/index.spa.svelte":    "/account",
		"v1.2.spa":                    "/v1.2",
		"(shop)/(x)/login.spa.svelte": "/login",
	} {
		r, ok, err := ParseSpa(path)
		if err != nil || !ok || r.Pattern() != want {
			t.Errorf("%s: got %s %v %v, want %s", path, r.Pattern(), ok, err, want)
		}
	}
	if _, ok, err := ParseSpa("_old/admin.spa"); ok || err != nil {
		t.Errorf("an SPA in a folder that starts with _: %v %v", ok, err)
	}
	for path, want := range map[string]string{
		"[lang]/admin.spa":         "an SPA is one document with one address, and [lang] stands for many",
		"orders/[id].spa.svelte":   "put the parameter inside the folder of an SPA, as in orders.spa/[id].svelte",
		"[...all].spa.svelte":      "an SPA is one document with one address",
		"(admin).spa":              "(admin) is a group, which has no address, and an SPA has one: name a folder inside it, (admin)/admin.spa/",
		"admin/+layout.spa.svelte": "a section that lives in the browser is a folder named with .spa, and its layout is a plain +layout.svelte in it",
		".spa.svelte":              "an SPA has a name before .spa",
		"404.spa":                  "the page for addresses that have none is shown at any address, and an SPA has its own",
		"(shop)/404.spa.svelte":    "name it 404.svelte, and an SPA shows what it has no screen for with a 404.svelte in its folder",
	} {
		if _, _, err := ParseSpa(path); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %q", path, err, want)
		}
	}
}

func TestParseScreen(t *testing.T) {
	for file, want := range map[string]string{
		"index.svelte":           "/shop/admin",
		"products/index.svelte":  "/shop/admin/products",
		"products/[id].svelte":   "/shop/admin/products/[id]",
		"(main)/team.svelte":     "/shop/admin/team",
		"files/[...path].svelte": "/shop/admin/files/[...path]",
	} {
		r, ok, err := ParseScreen("(x)/shop/admin.spa", file)
		if err != nil || !ok || r.Pattern() != want {
			t.Errorf("%s: got %s %v %v, want %s", file, r.Pattern(), ok, err, want)
		}
	}
	for _, file := range []string{"+layout.svelte", "products/+layout.svelte", "_parts/Table.svelte", "_Table.svelte", "Chart.island.svelte"} {
		if _, ok, err := ParseScreen("admin.spa", file); ok || err != nil {
			t.Errorf("%s: %v %v", file, ok, err)
		}
	}
	for file, want := range map[string]string{
		"users.spa/index.svelte": "users.spa is an SPA inside the SPA admin.spa",
		"login.spa.svelte":       "login.spa.svelte is an SPA inside the SPA admin.spa",
		"+page.svelte":           "kept for the framework",
		"[...all]/x.svelte":      "must be the last part",
	} {
		if _, _, err := ParseScreen("admin.spa", file); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %q", file, err, want)
		}
	}
}
