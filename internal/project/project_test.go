package project

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestTemplates(t *testing.T) {
	p := templateProject(t,
		"src/pages/index.svelte",
		"src/pages/+layout.svelte",
		"src/pages/(shop)/_parts/Card.svelte",
		"src/pages/(shop)/cart.island.svelte",
		"src/components/Card.svelte",
		"src/components/Cart.island.svelte",
		"src/styles/main.css",
		"src/node_modules/pkg/Page.shugo",
		"src/.archive/Page.shugo",
		"node_modules/pkg/Page.svelte",
	)
	files, err := p.Templates()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"src/components/Card.svelte",
		"src/pages/(shop)/_parts/Card.svelte",
		"src/pages/+layout.svelte",
		"src/pages/index.svelte",
	}
	if !slices.Equal(files, want) {
		t.Fatalf("got %q, want %q", files, want)
	}
}

// An SPA is a folder of src/pages/ named x.spa with all it holds, or a page
// named x.spa.svelte: code for the browser, and no templates of pages.
func TestSpas(t *testing.T) {
	for _, test := range []struct{ path, spa string }{
		{"src/pages/admin.spa/index.svelte", "src/pages/admin.spa"},
		{"src/pages/(shop)/admin.spa/products/[id].svelte", "src/pages/(shop)/admin.spa"},
		{"src/pages/admin.spa/inner.spa/index.svelte", "src/pages/admin.spa"},
		{"src/pages/admin.spa/api.ts", "src/pages/admin.spa"},
		{"src/pages/login.spa.svelte", "src/pages/login.spa.svelte"},
		{"src/pages/login.spa.svelte.ts", ""},
		{"src/pages/admin.spa", ""}, // a file of this name
		{"src/pages/spa.svelte", ""},
		{"src/pages/spa/index.svelte", ""},
		{"src/components/Card.spa.svelte", ""},
	} {
		if got := SpaOf(test.path); got != test.spa {
			t.Errorf("%s: got %q, want %q", test.path, got, test.spa)
		}
	}

	p := templateProject(t,
		"src/pages/index.svelte",
		"src/pages/admin.spa/+layout.svelte",
		"src/pages/admin.spa/products/[id].svelte",
		"src/pages/admin.spa/Chart.island.svelte",
		"src/pages/admin.spa/api.ts",
		"src/pages/login.spa.svelte",
		"src/pages/feed.xml.ts",
	)
	spas, err := p.Spas()
	if err != nil {
		t.Fatal(err)
	}
	want := []Spa{
		{"src/pages/admin.spa", []string{"src/pages/admin.spa/+layout.svelte", "src/pages/admin.spa/products/[id].svelte"}, []string{"src/pages/admin.spa/api.ts"}},
		{"src/pages/login.spa.svelte", []string{"src/pages/login.spa.svelte"}, nil},
	}
	if !reflect.DeepEqual(spas, want) {
		t.Errorf("got %+v, want %+v", spas, want)
	}
	templates, err := p.Templates()
	if err != nil || !slices.Equal(templates, []string{"src/pages/index.svelte"}) {
		t.Errorf("templates: %q %v", templates, err)
	}
	modules, err := p.PageModules()
	if err != nil || !slices.Equal(modules, []string{"src/pages/feed.xml.ts"}) {
		t.Errorf("modules: %q %v", modules, err)
	}
}

func TestSpaOutsideThePages(t *testing.T) {
	for file, want := range map[string]string{
		"src/components/Chart.spa.svelte": "src/components/Chart.spa.svelte: an SPA is a page or a folder of src/pages/, which has an address; a component that runs in the browser is an island: name it Chart.island.svelte",
		"src/admin.spa/index.svelte":      "src/admin.spa/index.svelte: an SPA is a page or a folder of src/pages/, which has an address: move src/admin.spa/ there",
	} {
		_, err := templateProject(t, "src/pages/index.svelte", file).Templates()
		if err == nil || err.Error() != want {
			t.Errorf("%s: got %v, want %s", file, err, want)
		}
	}
}

func TestPageModules(t *testing.T) {
	p := templateProject(t,
		"src/pages/sitemap.xml.ts",
		"src/pages/api/[slug].json.js",
		"src/pages/_feed.ts",
		"src/pages/_lib/urls.ts",
		"src/pages/app.d.ts",
		"src/pages/index.svelte",
		"src/lib/shop.ts",
	)
	files, err := p.PageModules()
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"src/pages/api/[slug].json.js", "src/pages/sitemap.xml.ts"}; !slices.Equal(files, want) {
		t.Fatalf("got %q, want %q", files, want)
	}
}

func TestLegacyTemplatesRequireRename(t *testing.T) {
	// Opening the project still works. Serving a compiled site does not
	// enumerate its source templates.
	p := templateProject(t, "src/pages/index.shugo")
	_, err := p.Templates()
	diagnostic := "src/pages/index.shugo: rename this template to src/pages/index.svelte and update its imports"
	if err == nil || !strings.Contains(err.Error(), diagnostic) {
		t.Fatalf("got %v, want diagnostic %q", err, diagnostic)
	}
}

func templateProject(t *testing.T, names ...string) *Project {
	t.Helper()
	root := t.TempDir()
	for _, name := range names {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	p, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPackageOf(t *testing.T) {
	for _, test := range []struct{ path, name, folder string }{
		{"node_modules/date-fns/format.js", "date-fns", "node_modules/date-fns"},
		{"node_modules/@scope/ui/dist/index.js", "@scope/ui", "node_modules/@scope/ui"},
		{"node_modules/a/node_modules/b/lib/b.js", "b", "node_modules/a/node_modules/b"},
		{"../node_modules/shared/index.js", "shared", "../node_modules/shared"},
		{"/home/site/node_modules/x/x.js", "x", "/home/site/node_modules/x"},
		{"src/lib/shop.ts", "", ""},
		{"src/my_node_modules/x/x.js", "", ""},
		{"node_modules/@scope", "", ""},
	} {
		name, folder := PackageOf(test.path)
		if name != test.name || folder != test.folder {
			t.Errorf("PackageOf(%q) = %q, %q; want %q, %q", test.path, name, folder, test.name, test.folder)
		}
	}
}
