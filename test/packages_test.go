package test

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/grimalschi/shugo/internal/compile"
)

// The packages of npm are bundled with the code of the site: Svelte in
// them is the one Shugo has inside, whatever node_modules holds, a package
// written for CommonJS finds require and __dirname on Node too, and every
// file of a package in the bundle is a source of the build.
func TestPackagesAreBundled(t *testing.T) {
	s := newSite(t, `
-- node_modules/shout/package.json --
{"name": "shout", "type": "module", "main": "index.js"}
-- node_modules/shout/index.js --
export const shout = (text) => text.toUpperCase();
-- node_modules/legacy/package.json --
{"name": "legacy", "main": "index.js"}
-- node_modules/legacy/index.js --
const path = require("node:path");
exports.folder = () => typeof __dirname === "string" && path.isAbsolute(__dirname);
-- node_modules/theme/package.json --
{"name": "theme", "type": "module", "main": "index.js", "peerDependencies": {"svelte": "^5.0.0"}}
-- node_modules/theme/index.js --
import { getContext } from "svelte";
import { writable, get } from "svelte/store";
const count = writable(3);
export const theme = () => getContext("theme") ?? "none";
export const counted = () => get(count);
-- node_modules/svelte/package.json --
{"name": "svelte", "version": "4.2.0", "type": "module", "exports": {".": "./index.js", "./store": "./index.js"}}
-- node_modules/svelte/index.js --
throw new Error("the Svelte of node_modules runs");
-- src/pages/index.svelte --
<script>
import { setContext } from "svelte"
import { shout } from "shout"
import { folder } from "legacy"
import Theme from "../components/Theme.svelte"
setContext("theme", "dark")
</script>
<p>{shout("jug")} {folder()}</p><Theme />
-- src/components/Theme.svelte --
<script>
import { theme, counted } from "theme"
</script>
<i>{theme()} {counted()}</i>
`)
	s.build()
	expect(t, s.page("/"), "<p>JUG true</p><i>dark 3</i>")
	if changed, err := compile.Changed(s.project()); err != nil || changed {
		t.Fatalf("fresh build: changed = %v, error = %v", changed, err)
	}
	s.write("-- node_modules/shout/index.js --\nexport const shout = (text) => text + \"!\";")
	if changed, err := compile.Changed(s.project()); err != nil || !changed {
		t.Fatalf("a file of a package changed: changed = %v, error = %v", changed, err)
	}
}

// What the build cannot take of a package is told at the import, with
// what to do.
func TestPackageMistakes(t *testing.T) {
	const page = "-- src/pages/index.svelte --\n<script>\nimport { format } from \"date-fns\"\n</script>\n<p>{format()}</p>\n"
	cases := []struct{ name, files, want string }{
		{"a package that is not installed", page + "-- bun.lock --\n{}", `src/pages/index.svelte:2:24: date-fns is not installed: bun add date-fns`},
		{"a package that npm installs", page + "-- package-lock.json --\n{}", `date-fns is not installed: npm install date-fns`},
		{"a package for Svelte 4", page + "-- node_modules/date-fns/package.json --\n{\"name\": \"date-fns\", \"main\": \"index.js\", \"peerDependencies\": {\"svelte\": \"^3.0.0 || ^4.0.0\"}}\n-- node_modules/date-fns/index.js --\nexports.format = () => \"\"",
			"date-fns needs Svelte ^3.0.0 || ^4.0.0, and Shugo is made for Svelte 5.59.1: take a version of date-fns made for Svelte 5"},
		{"native code in a package", page + "-- node_modules/date-fns/package.json --\n{\"name\": \"date-fns\", \"main\": \"index.js\"}\n-- node_modules/date-fns/index.js --\nexports.format = require(\"./build/format.node\").format\n-- node_modules/date-fns/build/format.node --\nnot javascript",
			`No loader is configured for ".node" files: node_modules/date-fns/build/format.node: the package date-fns brings a file that is not JavaScript`},
		{"a package that reads its own files", page + "-- node_modules/date-fns/package.json --\n{\"name\": \"date-fns\", \"main\": \"index.js\"}\n-- node_modules/date-fns/index.js --\nconst words = require(\"node:fs\").readFileSync(__dirname + \"/words.txt\", \"utf8\")\nexports.format = () => words\n-- node_modules/date-fns/words.txt --\nwords",
			"the package date-fns reads a file next to its own code, and its code is bundled with the code of the site into _build/eval.mjs, where that file is not"},
		{"a package made for SvelteKit", "-- node_modules/kit-link/package.json --\n{\"name\": \"kit-link\", \"type\": \"module\", \"exports\": {\".\": {\"svelte\": \"./Link.svelte\"}}}\n-- node_modules/kit-link/Link.svelte --\n<script>\nimport { browser } from \"$app/environment\"\nlet { href } = $props()\n</script>\n<a {href}>{browser}</a>\n-- src/pages/index.svelte --\n<script>\nimport Link from \"kit-link\"\n</script>\n<Link href=\"/\" />",
			"$app/environment is a module of SvelteKit, and Shugo is not SvelteKit: the package kit-link is made for SvelteKit, take one made for Svelte alone"},
		{"$lib of SvelteKit", "-- src/lib/words.ts --\nexport const word = \"jug\"\n-- src/pages/index.svelte --\n<script>\nimport { word } from \"$lib/words\"\n</script>\n<p>{word}</p>",
			`src/pages/index.svelte:2:22: $lib/words is how SvelteKit names src/lib/, and Shugo names it @/lib: import from "@/lib/words"`},
		{"a mistake in a component of a package", "-- node_modules/cards/package.json --\n{\"name\": \"cards\", \"type\": \"module\", \"exports\": {\".\": {\"svelte\": \"./Card.svelte\"}}}\n-- node_modules/cards/Card.svelte --\n<script>\nimport { title } from \"./words.js\"\n</script>\n<p>{title}</p>\n-- node_modules/cards/words.js --\nexport const name = \"card\"\n-- src/pages/index.svelte --\n<script>\nimport Card from \"cards\"\n</script>\n<Card />",
			`node_modules/cards/Card.svelte:2:10: No matching export in "node_modules/cards/words.js" for import "title"`},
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

// The code of the site may wait at the top of <script module> and of a
// module: it waits once, when the code is loaded, before any page is
// computed. In <script> and in markup a page does not wait: that is a
// mistake of its own.
func TestModulesWaitAtTheirTop(t *testing.T) {
	s := newSite(t, `
-- src/lib/words.ts --
export const words: string[] = await Promise.resolve(["jug", "cup"])
-- src/lib/count.svelte.js --
const start = await Promise.resolve(2)
export const counter = $state({ value: start })
-- src/pages/index.svelte --
<script module>
	const title = await Promise.resolve("Shop")
</script>
<script>
	import { words } from "@/lib/words"
	import { counter } from "@/lib/count.svelte.js"
</script>
<h1>{title}</h1><p>{words.join(" ")} {counter.value}</p>
-- src/pages/feed.json.ts --
const items = await Promise.resolve(["a"])
export function GET() { return JSON.stringify(items) }
`)
	s.build()
	expect(t, s.page("/"), "<h1>Shop</h1><p>jug cup 2</p>")
	expect(t, s.page("/feed.json"), `["a"]`)
}

// iconPackage is a package of icons made as @lucide/svelte is: a module
// names every icon, and each shows one component that takes its defaults
// from the context of Svelte, which setIconProps sets. The package says it
// has no side effects, and gives its components by the condition "svelte"
// alone, as the template of a package of SvelteKit has it. One of its icons
// is broken, and no page shows it.
func iconPackage(count int) string {
	var b strings.Builder
	b.WriteString(`
-- node_modules/icons/package.json --
{"name": "icons", "type": "module", "sideEffects": false, "exports": {".": {"types": "./dist/index.d.ts", "svelte": "./dist/index.js"}}, "peerDependencies": {"svelte": "^5.0.0"}}
-- node_modules/icons/dist/context.js --
import { getContext, setContext } from "svelte"
const key = Symbol("icons")
export const setIconProps = (props) => setContext(key, props)
export const iconProps = () => getContext(key)
-- node_modules/icons/dist/Icon.svelte --
<script>
import { iconProps } from "./context.js"
const defaults = iconProps() ?? {}
let { name, size = defaults.size ?? 24 } = $props()
</script>
<svg class="icon icon-{name}" width={size} height={size}></svg>
-- node_modules/icons/dist/broken.svelte --
<script>
import Icon from "./Icon.svelte"
</script>
{#if}<Icon name="broken" />
-- node_modules/icons/dist/index.js --
export * from "./context.js"
export { default as Icon } from "./Icon.svelte"
export { default as Broken } from "./broken.svelte"
`)
	for i := range count {
		fmt.Fprintf(&b, "export { default as Icon%d } from \"./icon%d.svelte\"\n", i, i)
	}
	for i := range count {
		fmt.Fprintf(&b, "-- node_modules/icons/dist/icon%d.svelte --\n<script>\nimport Icon from \"./Icon.svelte\"\nlet props = $props()\n</script>\n<Icon name=\"icon%d\" {...props} />\n", i, i)
	}
	return b.String()
}

// oldUI is a package of a component written for Svelte 4: Svelte compiles
// it as it is written, without runes.
const oldUI = `
-- node_modules/old-ui/package.json --
{"name": "old-ui", "svelte": "./Box.svelte", "main": "./Box.svelte", "peerDependencies": {"svelte": "^4.0.0 || ^5.0.0"}}
-- node_modules/old-ui/Box.svelte --
<script>
export let title = "box"
$: upper = title.toUpperCase()
</script>
<section><h2>{upper}</h2><slot /></section>
`

// A page shows the components of packages as its own. Svelte compiles those
// the code uses alone, and only they are sources of the build: a module
// that names hundreds of components costs what the one shown costs. A
// component that takes the context of Svelte is shared where the place it
// stands at gives none.
func TestComponentsOfPackages(t *testing.T) {
	s := newSite(t, iconPackage(300)+oldUI+`
-- node_modules/styled/package.json --
{"name": "styled", "type": "module", "exports": {".": {"svelte": "./Pill.svelte"}}}
-- node_modules/styled/Pill.svelte --
<script>
let { children } = $props()
</script>
<b class="pill">{@render children()}</b>
<style>.pill { color: teal }</style>
-- src/components/Card.svelte --
<script>
import { Icon7 } from "icons"
let { title } = $props()
</script>
<article><Icon7 />{title}</article>
-- src/pages/index.svelte --
<script>
import { Icon3 } from "icons"
import Box from "old-ui"
import Pill from "styled"
import Card from "../components/Card.svelte"
</script>
<h1><Icon3 size={16} /></h1><Card title="a" /><Card title="b" /><Box title="hello">inside</Box><Pill>pill</Pill>
-- src/pages/small.svelte --
<script>
import { setIconProps } from "icons"
import Card from "../components/Card.svelte"
setIconProps({ size: 8 })
</script>
<Card title="a" />
`)
	report := s.build()
	page := s.page("/")
	pill := scopeClass(t, page, "pill")
	sheet := regexp.MustCompile(`^<link rel="stylesheet" href="[^"]+">`)
	expect(t, sheet.ReplaceAllString(page, ""), `<h1><svg class="icon icon-icon3" width="16" height="16"></svg></h1><article><svg class="icon icon-icon7" width="24" height="24"></svg>a</article><article><svg class="icon icon-icon7" width="24" height="24"></svg>b</article><section><h2>HELLO</h2>inside</section><b class="pill `+pill+`">pill</b>`)
	// Where the page sets the context, the card is shown in place, with
	// the size the context gives.
	expect(t, sheet.ReplaceAllString(s.page("/small"), ""), `<article><svg class="icon icon-icon7" width="8" height="8"></svg>a</article>`)
	if report.Shared.Total != 2 {
		t.Errorf("the two cards of / are kept apart, the one of /small is not: %+v", report.Shared)
	}
	link := page[strings.Index(page, `href="/_assets/`)+len(`href="/_assets/`):]
	if styles := s.read("_build/assets/" + link[:strings.Index(link, `"`)]); !strings.Contains(styles, ".pill."+pill+"{color:teal}") {
		t.Errorf("the styles of a component of a package: %s", styles)
	}
	// An icon no page shows is no source of the build; one shown is.
	if changed, err := compile.Changed(s.project()); err != nil || changed {
		t.Fatalf("fresh build: changed = %v, error = %v", changed, err)
	}
	s.write("-- node_modules/icons/dist/icon100.svelte --\n<p>another</p>")
	if changed, err := compile.Changed(s.project()); err != nil || changed {
		t.Errorf("an icon no page shows changed: changed = %v, error = %v", changed, err)
	}
	s.write("-- node_modules/icons/dist/icon7.svelte --\n<p>another</p>")
	if changed, err := compile.Changed(s.project()); err != nil || !changed {
		t.Errorf("an icon a page shows changed: changed = %v, error = %v", changed, err)
	}
}

// An island compiles the components of packages as a page does: those it
// uses alone, each as its package writes it.
func TestComponentsOfPackagesInIslands(t *testing.T) {
	s := newSite(t, iconPackage(50)+oldUI+`
-- src/components/Rate.island.svelte --
<script>
import { Icon1 } from "icons"
import Box from "old-ui"
let { n } = $props()
</script>
<Box title="rate"><button>{#each { length: n } as _}<Icon1 size={10} />{/each}</button></Box>
-- src/pages/index.svelte --
<script>
import Rate from "../components/Rate.island.svelte"
</script>
<Rate n={2} />
`)
	s.build()
	page := regexp.MustCompile(`<!--[^>]*-->`).ReplaceAllString(s.page("/"), "")
	icon := `<svg class="icon icon-icon1" width="10" height="10"></svg>`
	if !strings.Contains(page, "<section><h2>RATE</h2><button>"+icon+icon+"</button></section>") {
		t.Errorf("an island with components of packages: %s", page)
	}
}
