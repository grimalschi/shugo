package test

import (
	"slices"
	"strings"
	"testing"

	"github.com/grimalschi/shugo/internal/compile"
)

// What works only in a browser does nothing on a static page: the build
// warns of it in every file that a page or a layout shows, and builds the
// page all the same. A component an island shows works there, however deep
// in the island and through whatever module, also when a page shows it too;
// one that nothing shows is on no page: neither is warned of, nor is the
// island.
func TestBrowserOnlyOnStaticPages(t *testing.T) {
	s := newSite(t, `
-- src/pages/+layout.svelte --
<script>
import { onMount } from "svelte"
let { children } = $props()
onMount(() => console.log("mounted"))
</script>
<main>{@render children()}</main>
-- src/pages/index.svelte --
<script>
import Counter from "../components/Counter.svelte"
import Shared from "../components/Shared.svelte"
import Deep from "../components/Deep.svelte"
import { Listed } from "../lib/parts"
import Widget from "../components/Widget.island.svelte"
let open = $state(false)
</script>
<button onclick={() => (open = !open)}>Menu</button>
<Counter /><Shared label="page" /><Deep /><Listed /><Widget />
-- src/components/Counter.svelte --
<script>let count = $state(0)</script>
<button onclick={() => count++}>{count}</button>
-- src/components/Shared.svelte --
<script>let { label } = $props()</script>
<button onclick={() => console.log(label)}>{label}</button>
-- src/components/Inner.svelte --
<script>
import Deep from "./Deep.svelte"
let n = $state(1)
</script>
<button onclick={() => n++}>{n}</button><Deep />
-- src/components/Deep.svelte --
<script>let open = $state(false)</script>
<button onclick={() => (open = !open)}>{open}</button>
-- src/lib/parts.ts --
export { default as Listed } from "../components/Listed.svelte"
-- src/components/Listed.svelte --
<script>import { onMount } from "svelte"; onMount(() => {})</script>
<p>listed</p>
-- src/components/Unused.svelte --
<button onclick={() => {}}>nowhere</button>
-- src/components/Widget.island.svelte --
<script>
import Inner from "./Inner.svelte"
import Shared from "./Shared.svelte"
import { Listed } from "../lib/parts"
let on = $state(false)
</script>
<button onclick={() => (on = !on)}>{on}</button><Inner /><Shared label="island" /><Listed />`)
	compiled, err := compile.Build(s.project())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, warning := range compiled.Warnings {
		text := warning.Error()
		if at := strings.Index(text, " on a static page: "); at >= 0 {
			got = append(got, text[:at])
		}
	}
	want := []string{
		"src/components/Counter.svelte:1:21: $state does nothing",
		"src/components/Counter.svelte:2:9: onclick does nothing",
		"src/pages/+layout.svelte:4:1: onMount never runs",
		"src/pages/index.svelte:7:12: $state does nothing",
		"src/pages/index.svelte:9:9: onclick does nothing",
	}
	if !slices.Equal(got, want) {
		t.Errorf("warnings:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	s.build()
	if page := s.page("/"); !strings.HasPrefix(page, "<main><button>Menu</button> <button>0</button><button>page</button><button>false</button><p>listed</p>") {
		t.Errorf("the page: %s", page)
	}
}
