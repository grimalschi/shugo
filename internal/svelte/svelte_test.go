package svelte

import (
	"errors"
	"fmt"
	"os/exec"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// compiler starts a compiler on Bun, or on Node without it.
func compiler(t *testing.T) *Compiler {
	t.Helper()
	runtime := "bun"
	if _, err := exec.LookPath(runtime); err != nil {
		runtime = "node"
	}
	pkg, err := Find(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c, err := pkg.Start(runtime, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c
}

func TestCompile(t *testing.T) {
	c := compiler(t)
	got, err := c.Compile("src/pages/index.svelte", `<script module>
  import Counter from '@/components/Counter.island.svelte'
  export function getStaticPaths() { return [] }
</script>
<script lang="ts">
  import { page, type Page } from "shugo"
  import { getContext } from "svelte"
  import Card from '@/components/Card.svelte'
  const id: string = $props.id()
  const theme = getContext("theme")
</script>
<Counter start={2} />
<Card {id} />
<p class="x">{page.url.pathname}</p>
<style>p { color: red }</style>`)
	if err != nil {
		t.Fatal(err)
	}
	want := Facts{Page: true, Context: true, ID: true, Paths: true, Islands: []Island{{Source: "@/components/Counter.island.svelte"}}}
	if !reflect.DeepEqual(got.Facts, want) {
		t.Errorf("facts: %+v, want %+v", got.Facts, want)
	}
	if !strings.Contains(got.Code, "export default function Pages($$renderer") || !strings.Contains(got.Map, `"sources":["index.svelte"]`) {
		t.Errorf("code: %s\nmap: %s", got.Code, got.Map)
	}
	if !strings.HasPrefix(got.CSS, "p.svelte-") {
		t.Errorf("css: %s", got.CSS)
	}
}

func TestRequestBindings(t *testing.T) {
	c := compiler(t)
	for _, test := range []struct {
		markup string
		want   bool
	}{
		{`<Island />`, false},
		{`<Island initial={search()} />`, false},
		{`<Island {...props} />`, false},
		{`<Island request:initial={search()} />`, true},
		{`<Island request:results={source} {...props} />`, true},
		{`<Island request:initial={source} /><Island initial={data} />`, true},
		{`<Island request:initial={source} /><Same initial={data} />`, true},
	} {
		got, err := c.Compile("src/pages/catalog.svelte", `<script>import Island from './Island.island.svelte'; import Same from './Island.island.svelte'</script>`+test.markup)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Islands) != 1 || got.Islands[0].Request != test.want {
			t.Errorf("%s: islands %+v, want request %v", test.markup, got.Islands, test.want)
		}
		if len(got.Warnings) > 0 {
			t.Errorf("%s: warnings %v", test.markup, got.Warnings)
		}
	}
}

// The mistakes that are Shugo's own are told as Svelte tells its own. Those in
// the tags of islands come apart: they are none in an SPA.
func TestMistakes(t *testing.T) {
	c := compiler(t)
	for _, test := range []struct{ source, message string }{
		{`<script>import { Counter } from './Counter.island.svelte';</script><Counter />`, "1:18: import an island as a default component"},
		{`<script>import Counter from './Counter.island.svelte';</script><Counter>child text</Counter>`, "cannot pass children or snippets"},
		{`<script>import Counter from './Counter.island.svelte';</script><Counter>{#snippet detail()}hi{/snippet}</Counter>`, "cannot pass children or snippets"},
		{`<script>import Counter from './Counter.island.svelte';</script><svelte:component this={Counter} />`, "is rendered by its imported tag"},
		{`<script>import Counter from './Counter.island.svelte'; let value = $state(1)</script><Counter bind:value />`, "directives belong inside"},
		{`<script>import Counter from './Counter.island.svelte';</script><Counter request:initial />`, "needs one source expression"},
		{`<script>import Counter from './Counter.island.svelte';</script><Counter request:initial={source} initial={value} />`, "already gets its value"},
		{`<script>import Counter from './Counter.island.svelte';</script><Counter request:initial={source} request:initial={other} />`, "Attributes need to be unique"},
		{`<div request:initial={source}></div>`, "binds a prop on an .island.svelte component"},
		{`<script>import Counter from './Counter.island.svelte';</script><svg><Counter /></svg>`, "its wrapper in the HTML body"},
		{"<svelte:options runes={false} />\n<script>export let a</script>", "1:17: runes={false} turns on the syntax of Svelte 4"},
		{"<p>{cond && <b>x</b>}</p>", "1:13: markup cannot stand inside {…}"},
		{`<g-if cond={true}>x</g-if>`, "there is no <g-if>: write {#if condition}"},
		{`<div><slot /></div>`, "there is no <slot>: write {@render children?.()}"},
		{`<script>import C from "./c.svelte"</script><C><b slot="x">t</b></C>`, `slot="…" is a part of the slots of Svelte 4`},
		{`<html><body><p>x</p></body></html>`, "1:1: <html> is written in src/document.html"},
		{"<script>\nconst items = await Promise.resolve([1])\n</script>", "a page is computed without waiting"},
		{`<script>export function getStaticPaths() { return [] }</script>`, "getStaticPaths goes into <script module>"},
		{`<p>{#if x}</p>`, "1:11: `</p>` attempted to close an element that was not open"},
	} {
		got, err := c.Compile("src/pages/index.svelte", test.source)
		found := Mistakes(got.IslandErrors)
		if err != nil {
			errors.As(err, &found)
		}
		if len(found) != 1 || !strings.Contains(found.Error(), test.message) {
			t.Errorf("compile %s: got %v %v, want %q", test.source, err, found, test.message)
		}
	}
}

// A static page is rendered once: the warnings of Svelte about what changes
// in a browser are not told.
func TestWarnings(t *testing.T) {
	c := compiler(t)
	got, err := c.Compile("src/components/Card.svelte", `<script>
  let { product } = $props()
  const price = product.price * 2
</script>
<img src="/a.png"><b>{price}</b>`)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Warnings) != 1 || !strings.Contains(got.Warnings[0].Text, "`<img>` element should have an alt attribute") {
		t.Errorf("warnings: %+v", got.Warnings)
	}
}

// What works only in a browser is found where it stands, by its rule; what
// works on a server too is not. Every rule of browserOnly in compile.mjs has
// its cases here.
func TestBrowserOnly(t *testing.T) {
	c := compiler(t)
	for _, test := range []struct {
		source string
		want   []string // line:column code
	}{
		{`<button onclick={() => {}}>x</button>`, []string{"1:9 static_event_handler"}},
		{`<button onclick="{() => {}}">x</button>`, []string{"1:9 static_event_handler"}},
		{`<button on:click={() => {}}>x</button>`, []string{"1:9 static_event_handler"}},
		{`<svelte:body on:mouseenter={() => {}} />`, []string{"1:14 static_event_handler"}},
		{`<svelte:window onkeydown={() => {}} />`, []string{"1:16 static_event_handler"}},
		{`<svelte:element this={"p"} role="note" onmouseenter={() => {}}>x</svelte:element>`, []string{"1:40 static_event_handler"}},
		{"<script>\n  let open = $state(false)\n</script>\n<p>{open}</p>", []string{"2:14 static_state"}},
		{`<script>let rows = $state.raw([])</script>{rows}`, []string{"1:20 static_state"}},
		{`<script>class Box { n = $state(0) }</script>`, []string{"1:25 static_state"}},
		{`<script module>let shared = $state(0)</script>`, []string{"1:29 static_state"}},
		{`<script>$effect(() => {}); $effect.pre(() => {}); const stop = $effect.root(() => {})</script>`, []string{"1:9 static_effect", "1:28 static_effect", "1:64 static_effect"}},
		{`<script>import { onMount } from "svelte"; onMount(() => {})</script>`, []string{"1:43 static_mount"}},
		{`<script>import { onMount as ready } from "svelte"; ready(() => {})</script>`, []string{"1:52 static_mount"}},
		{`<script>import * as svelte from "svelte"; svelte.onMount(() => {})</script>`, []string{"1:43 static_mount"}},
		{`<script module>import { onMount } from "svelte"</script><script>onMount(() => {})</script>`, []string{"1:65 static_mount"}},
		{`<script>let name = ""</script><input bind:value={name}>`, []string{"1:38 static_binding"}},
		{`<script>let open = false</script><details bind:open>x</details>`, []string{"1:43 static_binding"}},
		{`<script>let el</script><div bind:this={el}></div>`, []string{"1:29 static_binding"}},
		{`<script>import Card from "./Card.svelte"; let card</script><Card bind:this={card} />`, []string{"1:66 static_binding"}},
		{`<script>let y = 0</script><svelte:window bind:scrollY={y} />`, []string{"1:42 static_binding"}},
		{`<script>function tip(node) {}</script><p use:tip>x</p>`, []string{"1:42 static_action"}},
		{`<script>import { fade } from "svelte/transition"</script><p transition:fade>x</p><b in:fade>y</b><i out:fade>z</i>`, []string{"1:61 static_transition", "1:85 static_transition", "1:101 static_transition"}},
		{`<script>import { flip } from "svelte/animate"</script>{#each [1] as n (n)}<p animate:flip>{n}</p>{/each}`, []string{"1:78 static_transition"}},
		{`<p {@attach (node) => {}}>x</p>`, []string{"1:4 static_attachment"}},
		{`<script>import { innerWidth } from "svelte/reactivity/window"</script>{innerWidth.current}`, []string{"1:9 static_window"}},
		// What a server does too.
		{`<script>let { value = $bindable(), items } = $props(); const count = $derived(items.length)</script>{count}`, nil},
		{`<script>import { onDestroy, tick } from "svelte"; onDestroy(() => {}); tick()</script>`, nil},
		{`<script>import Card from "./Card.svelte"; let value = ""</script><Card bind:value onclick={() => {}} />`, nil},
		{`<svelte:boundary onerror={() => {}}><p>x</p></svelte:boundary>`, nil},
		{`<script>function onMount(f) {}; onMount(() => {})</script>`, nil},
		{`<p class:on={true} style:color="red" title="on">x</p>`, nil},
		{`<script>import Counter from "./Counter.island.svelte"</script><Counter start={1} />`, nil},
		{`<script lang="ts">import type { innerWidth } from "svelte/reactivity/window"</script>`, nil},
		{`<script lang="ts">import type { onMount } from "svelte"; import { type tick } from "svelte"; onMount(() => {}); tick()</script>`, nil},
		// $state is a store, as Svelte reads it, where the file declares
		// state otherwise than by a rune, or takes it from $props().
		{`<script>import { writable } from "svelte/store"; const state = writable(() => 1); const x = $state()</script>{x}`, nil},
		{`<script>import { writable } from "svelte/store"; const effect = writable(() => {}); $effect()</script>`, nil},
		{`<script>let { state } = $props(); const x = $state(1)</script>{x}`, nil},
		{`<script>const state = $state({ n: 0 })</script>{state.n}`, []string{"1:23 static_state"}},
		{"<div>\n  <script>document.body.addEventListener('click', () => {})</script>\n</div>", nil},
	} {
		got, err := c.Compile("src/pages/index.svelte", test.source)
		if err != nil {
			t.Errorf("compile %s: %v", test.source, err)
			continue
		}
		var found []string
		for _, m := range got.BrowserOnly {
			found = append(found, fmt.Sprintf("%d:%d %s", m.Line, m.Column, m.Code))
		}
		if !slices.Equal(found, test.want) {
			t.Errorf("%s:\n got %q\nwant %q", test.source, found, test.want)
		}
	}

	// A message says what does nothing, why, and where it works.
	got, err := c.Compile("src/pages/index.svelte", `<script>let n = $state(0)</script><button onclick={() => n++}>{n}</button>`)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{
		"$state does nothing on a static page: the page is rendered once, on the server, and nothing on it changes, so $state(x) is just x; write the value itself, or make the part that needs the browser an .island.svelte component",
		"onclick does nothing on a static page: the page is rendered once, on the server, and Svelte leaves the handler out of its HTML; make the part that needs the browser an .island.svelte component",
	} {
		if len(got.BrowserOnly) != 2 || got.BrowserOnly[i].Text != want {
			t.Errorf("messages: %+v", got.BrowserOnly)
		}
	}
}

// A file of an SPA is compiled for the browser alone, and what it cannot do
// there is told at its place.
func TestCompileBrowser(t *testing.T) {
	c := compiler(t)
	got, err := c.CompileBrowser("src/pages/admin.spa/+layout.svelte", `<script lang="ts">
  import { page } from "shugo"
  import Box from "@/components/Box.island.svelte"
  let { children } = $props()
  let open: boolean = $state(false)
</script>
<button onclick={() => (open = !open)}>{page.url.pathname}</button><Box />
{#if open}{@render children()}{/if}
<style>button { color: red }</style>`, false, false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got.Code, "svelte/internal/client") || !strings.Contains(got.Map, `"sources":["+layout.svelte"]`) || !strings.HasPrefix(got.CSS, "button.svelte-") {
		t.Errorf("code: %s\nmap: %s\ncss: %s", got.Code, got.Map, got.CSS)
	}
	if !got.Renders || got.Paths != nil || len(got.Warnings) != 0 {
		t.Errorf("renders %v, paths %v, warnings %v", got.Renders, got.Paths, got.Warnings)
	}

	listed, err := c.CompileBrowser("src/pages/admin.spa/[id].svelte", "<script module>\nexport const getStaticPaths = () => []\n</script>\n<img src=\"a.png\">", false, false)
	if err != nil {
		t.Fatal(err)
	}
	if listed.Renders || listed.Paths == nil || listed.Paths.Line != 2 || len(listed.Warnings) != 1 || listed.Warnings[0].Line != 4 {
		t.Errorf("renders %v, paths %+v, warnings %+v", listed.Renders, listed.Paths, listed.Warnings)
	}

	module, err := c.CompileBrowser("src/pages/admin.spa/count.svelte.js", "export const count = $state({ n: 1 })", true, false)
	if err != nil || !strings.Contains(module.Code, "svelte/internal/client") {
		t.Errorf("a module: %+v %v", module, err)
	}
	// A component of a package is its own: it may be written as in Svelte 4,
	// and is not warned of.
	library, err := c.CompileBrowser("node_modules/cards/Card.svelte", "<script>export let title</script>\n<img src={title}>", false, true)
	if err != nil || len(library.Warnings) != 0 {
		t.Errorf("a component of a package: %+v %v", library, err)
	}

	for source, want := range map[string]string{
		"<script>\nimport { query as ask } from \"shugo\"\n</script>":   "2:10: query reads the data database: the data database of the site is not in the browser, where an SPA lives: take the data from an API with fetch",
		"<script>\nimport { site } from \"shugo\"\n</script>":           "2:10: site lists the routes and the pages Shugo makes ahead, and they are not in the browser, where an SPA lives: take the list from an API with fetch",
		"<script>\nconst all = await fetch(\"/api\")\n</script>\n{all}": "2:13: a screen does not wait in its script: keep the promise",
		"<Search request:initial={1} />":                                "1:9: request:initial has the server render an island with the search of the address, and an SPA lives in the browser alone",
		"<html><body>x</body></html>":                                   "1:1: <html> is written in src/document.html",
		"<script>\nexport let title\n</script>":                         "2:1: ",
	} {
		_, err := c.CompileBrowser("src/pages/admin.spa/index.svelte", source, false, false)
		var mistakes Mistakes
		if !errors.As(err, &mistakes) || len(mistakes) == 0 {
			t.Errorf("%s: %v", source, err)
			continue
		}
		if text := fmt.Sprintf("%d:%d: %s", mistakes[0].Line, mistakes[0].Column, mistakes[0].Text); !strings.HasPrefix(text, want) {
			t.Errorf("%s:\n got %s\nwant %s", source, text, want)
		}
	}
}

func TestModules(t *testing.T) {
	modules := Modules()
	for _, want := range []string{"svelte", "svelte/internal/server", "svelte/store", "svelte/reactivity/window"} {
		found := false
		for _, module := range modules {
			found = found || module == want
		}
		if !found {
			t.Errorf("no %s among %v", want, modules)
		}
	}
}
