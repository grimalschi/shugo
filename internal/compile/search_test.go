package compile

import (
	"strings"
	"testing"
)

// A project searches when its code calls search; importing it is not enough.
func TestSearchModuleFlags(t *testing.T) {
	for _, test := range []struct {
		name, source string
		search       bool
	}{
		{"no search", `<script>import { query } from "shugo"</script><p>Page</p>`, false},
		{"unused import", `<script>import { search } from "shugo"</script><p>Page</p>`, false},
		{"a search", `<script>import { search } from "shugo"</script><p>{search("items", {}).total}</p>`, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			p := templateProject(t, map[string]string{"src/pages/index.svelte": test.source})
			compiled, err := Build(p)
			if err != nil {
				t.Fatal(err)
			}
			if compiled.Site.Search != test.search {
				t.Fatalf("searches = %v, want %v", compiled.Site.Search, test.search)
			}
		})
	}
}

// search comes from shugo: code of the project that imports it from
// shugo:search, the framework's own module, is told so.
func TestSearchFromTheFrameworksModule(t *testing.T) {
	p := templateProject(t, map[string]string{"src/pages/index.svelte": `<script>import { search } from "shugo:search"</script><p>{search("items").total}</p>`})
	if _, err := Build(p); err == nil || !strings.Contains(err.Error(), `import { search } from "shugo"`) {
		t.Errorf("shugo:search: %v", err)
	}
}
