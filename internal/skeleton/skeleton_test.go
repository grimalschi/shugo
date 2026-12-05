package skeleton

import (
	"reflect"
	"strings"
	"testing"
)

func TestSiteRoundTrip(t *testing.T) {
	site := &Site{
		Files:  []File{{Path: "src/pages/index.svelte", Shared: true}},
		Shell:  Shell{Before: `<html><head><meta charset="utf-8">`, Middle: "</head><body>", After: "</body></html>"},
		Routes: []Route{{File: 0, Pattern: "/[slug]", Segments: []Segment{{Param: "slug"}}, Layouts: []int{0}}},
		Mounts: map[string]string{"head": "<link>"},
	}
	data, err := site.Encode()
	if err != nil {
		t.Fatal(err)
	}
	back, err := Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	// Empty lists come back as nil; compare what matters.
	again, _ := back.Encode()
	if string(again) != string(data) {
		t.Errorf("not the same after a round trip:\n%s\n%s", data, again)
	}
	if !reflect.DeepEqual(back.Shell, site.Shell) || !reflect.DeepEqual(back.Files, site.Files) {
		t.Errorf("not the same after a round trip: %+v", back)
	}
	if want := `"before":"<html><head><meta charset=\"utf-8\">"`; !strings.Contains(string(data), want) {
		t.Errorf("markup is escaped: %s", data)
	}
}

func TestDecodeRejects(t *testing.T) {
	cases := []string{
		`{"version":4,"files":[]}`,
		`{"version":7,"files":[{"path":"a","parts":[[["x"]]]}]}`,
		`{"version":7,"files":[{"path":"a","parts":[[["u","href"]]]}]}`,
		`{"version":7,"files":[{"path":"a","parts":[[["f"]]]}]}`,
		`{"version":7,"files":[{"path":"a","parts":[[["r"]]]}]}`,
		`{"version":7,"files":[{"path":"a","parts":[[["t",[]]]]}]}`,
		`{"version":7,"files":[{"path":"a","parts":[[[]]]}]}`,
		`{"version":7,"files":[{"path":"a","parts":[[["n","last"]]]}]}`,
	}
	for _, data := range cases {
		if _, err := Decode([]byte(data)); err == nil {
			t.Errorf("%s: no error", data)
		}
	}
}

func TestShell(t *testing.T) {
	shell, err := ParseShell("<html><head>" + HeadPlace + "</head><body>" + BodyPlace + "</body></html>")
	if err != nil {
		t.Fatal(err)
	}
	if want := (Shell{"<html><head>", "</head><body>", "</body></html>"}); shell != want {
		t.Errorf("got %+v", shell)
	}
	if _, err := ParseShell(DefaultShell); err != nil {
		t.Errorf("the default shell: %v", err)
	}
	for _, text := range []string{"", HeadPlace, BodyPlace + HeadPlace, HeadPlace + BodyPlace + BodyPlace} {
		if _, err := ParseShell(text); err == nil {
			t.Errorf("%q: no error", text)
		}
	}
}

func TestFits(t *testing.T) {
	special := &Route{Pattern: "/special", Segments: []Segment{{Text: "special"}}}
	slug := &Route{Pattern: "/[slug]", Segments: []Segment{{Param: "slug"}}}
	rest := &Route{Pattern: "/[...path]", Segments: []Segment{{Rest: "path"}}}
	nested := &Route{Segments: []Segment{{Text: "docs"}, {Rest: "path"}, {Text: "edit"}}}
	sitemap := &Route{Pattern: "/sitemap.xml", Segments: []Segment{{Text: "sitemap"}}, Extension: ".xml"}
	files := &Route{Pattern: "/docs/[...path].md", Segments: []Segment{{Text: "docs"}, {Rest: "path"}}, Extension: ".md"}
	for _, c := range []struct {
		route *Route
		path  string
		fits  bool
	}{
		{special, "/special", true}, {special, "/other", false}, {special, "/special/more", false}, {special, "/", false},
		{slug, "/special", true}, {slug, "/a/b", false}, {slug, "/", false},
		{rest, "/", true}, {rest, "/a", true}, {rest, "/a/b/c", true},
		{nested, "/docs/edit", true}, {nested, "/docs/a/b/edit", true}, {nested, "/docs", false}, {nested, "/blog/a/edit", false},
		{sitemap, "/sitemap.xml", true}, {sitemap, "/sitemap", false}, {sitemap, "/sitemap.xml/a", false}, {sitemap, "/a.xml", false},
		{files, "/docs.md", true}, {files, "/docs/a/b.md", true}, {files, "/docs/.md", false}, {files, "/docs/a", false},
	} {
		if got := c.route.Fits(c.path); got != c.fits {
			t.Errorf("%s fits %s: %v", c.path, c.route.Pattern, got)
		}
	}
}

// A page's parameters are read back from its address, as the runtime reads
// them for site.paths(), and every address of a route lies within its span.
func TestParamsAndSpan(t *testing.T) {
	special := &Route{Pattern: "/special", Segments: []Segment{{Text: "special"}}}
	index := &Route{Pattern: "/"}
	slug := &Route{Pattern: "/[slug]", Segments: []Segment{{Param: "slug"}}}
	items := &Route{Pattern: "/items/[slug]", Segments: []Segment{{Text: "items"}, {Param: "slug"}}}
	rest := &Route{Pattern: "/[...path]", Segments: []Segment{{Rest: "path"}}}
	nested := &Route{Pattern: "/docs/[...path]/edit", Segments: []Segment{{Text: "docs"}, {Rest: "path"}, {Text: "edit"}}}
	paged := &Route{Pattern: "/categories/[category]/[...page]", Segments: []Segment{{Text: "categories"}, {Param: "category"}, {Rest: "page"}}}
	sitemap := &Route{Pattern: "/sitemap.xml", Segments: []Segment{{Text: "sitemap"}}, Extension: ".xml"}
	files := &Route{Pattern: "/docs/[...path].md", Segments: []Segment{{Text: "docs"}, {Rest: "path"}}, Extension: ".md"}
	cafe := &Route{Pattern: "/café/[id].json", Segments: []Segment{{Text: "café"}, {Param: "id"}}, Extension: ".json"}
	for _, c := range []struct {
		route  *Route
		path   string
		params map[string]string
	}{
		{special, "/special", map[string]string{}},
		{index, "/", map[string]string{}},
		{slug, "/cup", map[string]string{"slug": "cup"}},
		{items, "/items/éclair", map[string]string{"slug": "éclair"}},
		{rest, "/", map[string]string{}}, {rest, "/a", map[string]string{"path": "a"}}, {rest, "/a/b/c", map[string]string{"path": "a/b/c"}},
		{nested, "/docs/edit", map[string]string{}}, {nested, "/docs/a/b/edit", map[string]string{"path": "a/b"}},
		{paged, "/categories/c1", map[string]string{"category": "c1"}}, {paged, "/categories/c1/2", map[string]string{"category": "c1", "page": "2"}},
		{sitemap, "/sitemap.xml", map[string]string{}},
		{files, "/docs.md", map[string]string{}}, {files, "/docs/a/b.md", map[string]string{"path": "a/b"}},
		{cafe, "/café/7.json", map[string]string{"id": "7"}},
	} {
		if !c.route.Fits(c.path) {
			t.Fatalf("%s does not fit %s", c.path, c.route.Pattern)
		}
		if got := c.route.Params(c.path); !reflect.DeepEqual(got, c.params) {
			t.Errorf("params of %s in %s: %v", c.path, c.route.Pattern, got)
		}
		if after, before := c.route.Span(); !(after < c.path && c.path < before) {
			t.Errorf("%s is not within the span of %s: %q to %q", c.path, c.route.Pattern, after, before)
		}
	}
	for _, c := range []struct {
		route         *Route
		after, before string
	}{
		{index, "", "0"}, {slug, "", "0"}, {items, "/item", "/items0"}, {paged, "/categorie", "/categories0"},
		{cafe, "/caf", "/café0"}, {nested, "/doc", "/docs0"},
	} {
		if after, before := c.route.Span(); after != c.after || before != c.before {
			t.Errorf("span of %s: %q to %q", c.route.Pattern, after, before)
		}
	}
}

// The server answers the addresses of an SPA with its document, and knows
// by the addresses of its screens which of them have one.
func TestSpaAddresses(t *testing.T) {
	site := &Site{Routes: []Route{
		{Pattern: "/admin/guide", Segments: []Segment{{Text: "admin"}, {Text: "guide"}}},
		{Pattern: "/admin", Segments: []Segment{{Text: "admin"}}, Spa: &Spa{Below: true, Screens: []Screen{
			{Pattern: "/admin/products", Segments: []Segment{{Text: "admin"}, {Text: "products"}}},
			{Pattern: "/admin/products/[id]", Segments: []Segment{{Text: "admin"}, {Text: "products"}, {Param: "id"}}},
			{Pattern: "/admin/files/[...path]", Segments: []Segment{{Text: "admin"}, {Text: "files"}, {Rest: "path"}}},
		}}},
		{Pattern: "/login", Segments: []Segment{{Text: "login"}}, Spa: &Spa{Screens: []Screen{{Pattern: "/login", Segments: []Segment{{Text: "login"}}}}}},
		{Pattern: "/", Spa: &Spa{Screens: []Screen{{Pattern: "/"}}}},
	}}
	for _, c := range []struct {
		address, document string
		screen, ok        bool
	}{
		{"/admin", "/admin", false, true}, {"/admin/products", "/admin", true, true}, {"/admin/products/5", "/admin", true, true},
		{"/admin/files", "/admin", true, true}, {"/admin/files/a/b", "/admin", true, true}, {"/admin/bla", "/admin", false, true},
		{"/admin/products/5/more", "/admin", false, true}, {"/administrator", "", false, false}, {"/adm", "", false, false},
		{"/login", "/login", true, true}, {"/login/more", "", false, false}, {"/", "/", true, true}, {"/other", "", false, false},
		// What is encoded in a part of an address belongs to that part.
		{"/admin/products/a%2Fb", "/admin", true, true}, {"/admin/products/a%20b", "/admin", true, true}, {"/%61dmin/products", "/admin", true, true},
		{"/admin//products", "", false, false}, {"/admin/products/", "", false, false}, {"/admin/%zz", "", false, false},
	} {
		document, screen, ok := site.Spa(c.address)
		if document != c.document || screen != c.screen || ok != c.ok {
			t.Errorf("%s: %q %v %v", c.address, document, screen, ok)
		}
	}
}
