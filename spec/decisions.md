# Decisions pending approval

Here is written what is decided without direct confirmation of the author of the project: where the answer was “don’t know”, “decision” or question before. Every decision has a reason. After approval, the decision is transferred to the “Decision” section of its document, after refusal redone. The numbers don’t change so that the links don’t break; every decision above tells you what happened to it.

The [current CLI decisions](cli.md#decisions) supersede earlier entries that describe `shugo update` compiling the site or `shugo build` using an adapter database without syncing first.

Decisions 1–27 taken during the assembly of the first version, 28–35 when switching to syntax Svelte 21 November 2026 years, 36–38 — 22 November 2026 The year when the shell appeared `src/site.html` Files are not HTML, 39 When there is only one search, 40–48 — the same time when the templates began to compile and render themselves Svelte, 49–53 — then, according to the author's answers to questions about documents, 54–55 then, according to the answers about the packages npm and the waiting, 56–57 — 23 November 2026 The year when Shugo the Slippery Pack npm, and Svelte his dependence, 58–59 — the same day, when pages began to show the components of packages, 60 — the same day, when the build began to warn of what works only in a browser, 61 — the same day, when `shugo status` began to tell how a site stands, 62 — 24 November 2026, when the document got its name, 63 — the same day, when a section of the site could live in the browser alone.

## 1. Data loading and expression are counted together, Go compares the result

**Rejected by the author of the project 20 November 2026 year.** Data change analysis is mandatory: expressions are calculated only for the changed one. The author’s doubt was only about who was comparing the dataGo or TSrather than whether a comparison was needed. The argument for “saving almost nothing” is not complete below: it takes into account expressions, but not the code of components and templates, which can be expensive. In return, [proposal](../docs/change-tracking.md). It is described in the first version.

**What's done.** Stages three, not four: compilation, computation, runtime. At the computation stage, one JS process executes the data code of the pages and components and immediately counts the expression of the templates. Go gets the values ready, compares them with the saved ones and records only the differences.

**Why not.**
- Astro-style data code makes variables visible to the template. Among them are functions, dates, `Map`. If there is Go between loading and expressions, all this needs to be serialized, and functions cannot be serialized.
- There was no benefit from the split. Data is born in JS as objects. To give them to Go, all the data would have to be turned into JSON, and then the changed parts would be disassembled into JS back. The values of the expressions in 2 are times more compact than the input data, and they still need to be transmitted.
- The very calculation of expressions in the prototype took 2–5% step time. There is almost nothing to save it by skipping unchanged blocks.
- The compiler has become much easier: it no longer needs to parse the expressions and output which fields each block reads.

**What's lost.** Each update counts the expressions of all pages, not just those that have changed. The update time depends on the size of the site, not the size of the change: on the stand it is 0.4 s on 10,000 pages and 3.2–3.7 s on 100,000. Exact figures are in [README booth](../examples/catalog/README.md).

**About WASM for comparison.** It is not needed. Comparison is a hash of each entry on the side of Go. On 100,000 pages it takes fractions of a second and goes at the same time as the work of JS.

**What's left.** Record only changed. The header is stored once. After changing the price of one product, one page and one shared card are changed. Rantime collects pages from the saved and does not execute the project code.

## 2. Values are stored by content and shared blocks by name

**Changed by the decision of the author of the project 21 November 2026 year:** value tapes lie inside page records and shared blocks, rather than a separate table under its hash, [Storage](../docs/storage.md#decisions). Without a copy of the site in memory, the server reads a page from SQLite for each request, and time determines the number of searches: with tapes inside they are half as large ([](../docs/runtime.md#sqlite-read-performance)). Shared blocks are still stored by name.

*With 22 November 2026 year tape values are not: templates render Svelte, and the records are ready HTML with holes — [Storage](../docs/storage.md).*

**What was done.** Each block had a value tape. It was stored under the hash of itself, so the same tapes were lying in storage once. Page entry - a list of its blocks with links to the tapes. The shared block is stored as a separate entry under a name from the component file and parameters, and the page links to it by that name.

**Why do we have common blocks by name?** This is the answer to the question about the header. In the prototype, the page stored the hash of each of its blocks, including the cap. The header has changed its hash has changed the record of each of the 100,000 pages needs to be rewritten. In addition, these caps were in the data of each page, and all pages had to be re-read. Now the page stores the block number, not its content. The header has changed one recording has been rewritten, the pages have not been touched.

**“The Significance of the Entry Hash”** from the prototype meant: the block result was stored under the hash of the data that the block reads. This is not: the hash is taken from the result.

## 3. Which blocks are shared

**Approved by the author of the project 22 November 2026 year** along with a warning when the common component shares almost nothing is [Components](components.md#decisions). Warning thresholds are selected without the author; the author left them as is and postponed the statement (22 November 2026 years). They are below, in "Warning".

**What's done.** The component is calculated and stored once if both conditions are met:
- neither he nor the modules he imports take `page` or `paginate` from the `shugo` module (before 22 November 2026 years — did not read `Shugo.url` and `Shugo.params`);
- it is called with simple parameters: lines, numbers, `true`, `false`, `null` or without parameters.

The name of the shared block is composed of the file path and parameters: `components/ProductCard.svelte{"id":"p7"}`.

*C 22 November 2026 years when templates render Svelte, conditions are greater: component does not take context SvelteIt doesn't call `$props.id()`It doesn’t show a snippet inside. `<select>` and does not receive `bind:` ([42](#42-shared-components-do-not-use-context-or-propsid)). Snippets without parameters, written inside its tag, are common do not interfere ([43](#43-render-shared-block-snippets-separately)). The path in the name is from the root of the project, and the names of snippets are after `|`: `src/components/ProductCard.svelte{"id":"p7"|children}`.*

**Why not.** The agent does not need to mark anything. The header without parameters is general by itself. The card to which the product number was transferred is common for all pages with this product; the card to which the object of the goods was transferred is considered on each page anew.

**Price.** Components like `<Price value={n} />` It works, but storage is growing.

**Warning.** When the entire site is computed, the build counts for each component of its shared blocks and the places where they are shown. If 100 blocks or more, and on average each is shown in less than one and a half places, a warning is printed with the advice to transfer an object to the component then it is calculated as part of the page. Layouts are not weighted: A layout that reads a page is stored for each page on purpose. With a regular data update, nothing counts: counting goes on all common blocks, about 14 ms on 10,000.

**Why such thresholds?** Less 100 blocks are almost worthless, and on the developer's small data, the warning would be noise. One and a half places on average means that almost every set of parameters is different. In the store from the example, the product card is shown on average in 5 places, the icon is in 1375, so there is no warning there.

## 4. The key in `<g-for>` is not entered

**Approved 21 November 2026 year:** is not required key, cycle is `{#each}` from Svelte. Key in parentheses, `{#each items as item (item.id)}`, is accepted as in Svelte, and on static page does not affect anything.

**Why is the key not needed?** Key is needed when you compare the input data: the block recognizes the "own" element. Shugo compares the results. If you remove the fifth product from the list, the tapes of the others do not change and are not rewritten - without keys.

*22 November 2026 year tapes are not: in the page entry is HTML, and the page with the list is rewritten as a whole. Common blocks of other products are not calculated and not rewritten - still without keys.*

## 5. The framework of the entire project is one file, the rantime is common

**The approach is approved by 21 November 2026 year:** frame instead of Go-code project. The name "frame" instead of "pattern program" approved 22 November 2026 year; in the code is a package `skeleton`.

**What's done.** The compiler writes `_build/site.json`: templates of all files and routes. When calculating this frame is put in the storage next to the values. Rantime only needs a storage file and static files. Go code is not generated.

**Why not.** Answer to the question "page code or the whole project": the entire project, one file that the rantime reads once. The framework and values change with one transaction, so the server never sees new patterns with old values. The framework is data, not code, so anything that runs Go is safe in itself: the worst thing that can happen is the wrong HTML.

**That's postponed.** Go-code generation as optional acceleration. The page assembly now takes microseconds, the win would be 12–15% from them.

*With 22 November 2026 year templates in the frame no: HTML writes Svelte when calculating, and records keep it ready. In the frame remained files, routes, the shell of `src/document.html`, a link to island styles and programs, 8 format. In storage, it still lies with one transaction with records. Generate Go-code is no longer a thing: the server sews ready pieces of HTML.*

## 6. Components and functions are imported in data code, as in Astro

**Replaced by 21 November 2026 year:** files `.svelte` components Svelte 5The components are imported into `<script>`As in Svelte: `import Card from "../components/Card.svelte"`. The reasons for the previous decision remained in force: the path is visible in imports, the name is chosen by the one who imports, there are no autoimports (Nitro 3 They refused, in Nuxt 5 They are off the server.

## 7. Object `Shugo`

**Replaced by the decision of the author of the project 22 November 2026 year:** global object is not, `query`, `paginate` and `page` imported from the module `shugo`, immediately, without a transition time — [Templates](templates.md#file-structure). `Shugo.query` and `Astro.params` give an error with a hint of what to import.

**It was.** C 21 November 2026 the Year in the Facility `Shugo` remained `Shugo.query`, `Shugo.params`, `Shugo.url` and `Shugo.paginate`The parameters of the component were already taken from `$props()`.

*Since 4 December 2026 nothing hints at the global `Shugo`: the names of the first version are not looked for, and `Shugo` is unknown like any other name.*

## 8. Slots

**Replaced by 21 November 2026 year:** The marking is transmitted to the component by snippets, as in Svelte 5: `children` and `{#snippet name()}…{/snippet}` inside component tag, `{@render …}` in the component. `<g-slot>`, `<g-fragment>`, `<slot>` and `slot="…"` give an error with a hint. Detailed in [Components](components.md#snippets).

*Since 4 December 2026 only `<slot>` and `slot="…"`, which come from Svelte 4, give the hint; `<g-slot>` and `<g-fragment>` of the first version are ordinary custom elements.*

## 9. Layouts

**Changed to 21 on November 2026 of the year, pending approval.** Layout is a component of Svelte: the page it shows `{@render children()}`, the title and meta tags the page writes in `<svelte:head>`; this is the author's decision. The rest awaits approval:

- `+layout.svelte` in the folder wraps all pages of this folder and nested; the nested layout turns out to be **inside** external, as in SvelteKit, Next.js and PocketPages. Replaces only Nuxt, where the page has one named layout.
- The root layout was written by `<html>`, `<head>` and `<body>`. Replaced by the decision of the author 22 November 2026: the document is written in `src/site.html`, since 24 November 2026 `src/document.html`, the root layout is a normal component ([Layouts](layouts.md#the-document), [36](#36-the-srcsitehtml-shell), [62](#62-the-document-srcdocumenthtml-how-made)).

Reset Chain`+page@.svelte` the City of London SvelteKit) postponed. Resolved 22 November 2026 Year: The official name remains `+layout`, now `+layout.svelte`; data from layout to page, how `load` the City of London `+layout.ts` SvelteKit, no and will not; the layout is stored separately from the pages - one entry for the entire site or, if reading the address, with its entry for each page ([Blocks](../docs/blocks.md#layouts)).

## 10. Routes

**Waiting for approval.** The author asked to compare with SvelteKit — a comparison in [questions](open-questions.md).

**What's done.**

| File | Address |
| --- | --- |
| `src/pages/index.svelte` | `/` |
| `src/pages/about.svelte` | `/about` |
| `src/pages/blog/[slug].svelte` | `/blog/…`, one parameter |
| `src/pages/docs/[...path].svelte` | `/docs` and deeper |
| `src/pages/(shop)/cart.svelte` | `/cart`: folder in parentheses is not included |
| `src/pages/_parts/x.svelte`, `pages/_x.svelte` | no Page |
| `src/pages/404.svelte` | shown for addresses without page |

- Names with `+` are occupied by the framework. Now there is only `+layout.svelte`; any other is an assembly error.
- Part of the path is either text or one parameter. `post-[id]` is an error.
- When two routes give one address, the one that calls it more accurate wins: the text is stronger than the parameter, the parameter is stronger than the remainder of the path. Two files with the same type of address are assembly errors.
- The page has one address, without a slash at the end. `/about/` is redirected to `/about`.
- The redirects are given in `shugo.json`: `"redirects": {"/old": "/new"}`.

**Why not.** This is the common place Astro, SvelteKit, Next.js and Nuxt. There is no consent about slash: SvelteKit and Next.js remove it, Astro and Nuxt accept both options. One address per page is selected to avoid duplicates.

## 11. `getStaticPaths`

**Changed and approved.** Deleted page approved by 21 on November 2026 year. 22 November 2026 is decided: the route gives only addresses, `{ params }`, and `props` and `paginate(list)` are removed; the address that the list returned twice is one page, as in SvelteKit. `getStaticPaths` is in `<script module>` ([29](#29-script-module-and-export)).

**It was.** As in Astro: the function returned a list of `{ params, props }`, and all pages data could be retrieved with one request. But then it was impossible to calculate one page: its data was only in the list, and changing any read route of the line calculated all its pages.

**Like now.** Page takes its data by itself, by `page.params`: a line change calculates the page of this line. `paginate` in `getStaticPaths` receives the number of elements, and in the page cuts the query or array. With the 22 November 2026 year `getStaticPaths` gets nothing by argument: `query` and `paginate` are imported from the `shugo` module.

## 12. What outputs `{expression}` and `attribute={expression}`

**Replaced by 21 November 2026 year:** values are displayed as in Svelte - [Templates](templates.md#text). The previous rules (`false` - nothing, the list - in a row without a separator, attributes as in React) are removed.

## 13. Ready HTML — tag `<g-html>`

**Replaced by 21 November 2026 year:** `{@html …}` as in Svelte.

## 14. Addresses in links are checked

**22 November 2026 Year Cancelled:** addresses are displayed as is, as in Svelte. The statement from 21 November is withdrawn; below - as it was.

**What's done.** In `href`, `src`, `action`, `formaction`, `poster`, `cite`, the value from the expression is replaced by `about:invalid#blocked` if its circuit can execute the code (`javascript:` and the like). Relating addresses are allowed, `http`, `https`, `mailto`, `tel`, `sms`, `ftp` and pictures in `data:`.

**Why not.** The address often comes from data that was entered by visitors. So it was in the prototype.

## 15. Styles

**Approved 21 November 2026 year.**

**What's done.**
- `import "../styles/main.css"` in `<script>` connects the style file. All the connected files and the contents of all `<style>` tags are collected into one file with a hash in the name. A link to it is added before `</head>`.
- If styles have Tailwind directives, the file collects Tailwind from the `node_modules` project.
- `<style>` is only valid for it, as in Svelte: this is the author's decision from 21 on November 2026, in detail - in [Styles](styles.md).

## 16. `<script>` remains as written

**Approved 21 November 2026 year.** The basis for the code in the browser is Svelte.

**What's done.** The contents of `<script>` inside the markup are included in the page unchanged. The expressions in the parentheses inside it are not calculated. With the transition to Svelte, the top `<script>` file is component code, and the browser script is written inside the element or in `<svelte:head>`, as in Svelte.

**That's postponed.** Scripting Assembly: TypeScript, Imports, One File to Site. This is a separate document of ["Scripts on the Page"](scripts.md).

## 17. Strict analysis of markup

**Replaced by 21 November 2026 year:** The label is as well defined as Svelte: Unclosed or confused tag - error with place; `<li>`, `<p>`, `<td>` and others who HTML allows you not to close, close themselves, with a warning; the element that the browser would rearrange is an error or, through the block, a warning; comments are removed, spaces are compressed by the rules Svelte. Details — in [Templates](templates.md#markup-and-whitespace).

*With 22 November 2026 year markup parses and checks the Svelte itself. `<div><span>text</div>` is not an error for it, but a warning `element_implicitly_closed`: `</div>` closes and `<span>`. Error is a closing tag that has nothing to close, and the file is not closed.*

## 18. Project structure

**Replaced by 21 November 2026 year:** site code is in `src/` — the author's decision. Details that are waiting for approval — in [35](#35-folder-src) and in [Project Structure](project-structure.md).

## 19. Commands

**Waiting for approval.** The author asked how `dev` differs from other commands, the answer is in [Command Line](cli.md#command-behavior).

| Command | What does |
| --- | --- |
| `shugo build` | compilation and calculation of all pages |
| `shugo update` | re-write, write only changed |
| `shugo serve` | server: pages are collected on the fly from the storage |
| `shugo export` | site to files; only changed ones are written |
| `shugo dev` | assembly, server, reassembly when changing files, updating the page in the browser |

Report `build`, `update` and `export` can be obtained in JSON (`-json`). JS-runtime is selected as follows: `-runtime`, then `"runtime"` the City of London `shugo.json`, then BunIf it is installed, otherwise Node.

*Since 23 November 2026, `shugo status` tells how the site stands, in words or in JSON, and `shugo dev` gives the same answer at `/_shugo/status` ([61](#61-shugo-status-how-made)).*

## 20. Storage

**21 November 2026 Year Approved**, along with a strict failed update: the update that fell is considered completely failed. The driver of SQLite remains on the pure Go.

**What's done.** One file SQLite: records pages and shared blocks with ribbons inside, who is what common block shows who read what from the project database, missing pages, service data with the project framework - [Storage](../docs/storage.md#tables). The server reads the page entirely from one state. Update is one transaction.

*With 22 November 2026 year records lies HTML with holes, not value tapes: render templates Svelte. Table `page` is with rovid, storage layout is `8` ([45](#45-storage-page-table--with-rowid)).*

The driver is `modernc.org/sqlite`, without cgo. It is hidden behind the `store` package, you can replace it in one place.

**Failed update.** If the project code has fallen, the transaction is canceled, the storage remains the same, and the data log is not cleared: the next update will meet the same changes.

## 21. Export to files

**21 November 2026 Year Approved**, with file names like SvelteKit: `/about` is `about.html`.

**What's done.** Page `/about` is written in `about.html`, as in SvelteKit, page 404 is in `404.html`. File with previous content is not overwritten.

Export follows the previous one: in the folder, it leaves a list of which storage and which version the pages are written from and which files are copied. The next export from the same repository builds only pages that have changed the record or the record of the shared block they show, deletes missing page files and copies the changed files. Without a list, exports build everything and remove nothing. With a list from another repository or from the version before the full reassembly - builds everything and removes page files that the site does not have, without touching other files and folders whose name starts with a point. See also [Rantime](../docs/runtime.md#export).

**Why not.** Export, which after a change in one price collects all 104,202 pages, cost 7 s; by changes — 8 ms. To update nothing noted for export, the version is written along with the record, and the pages that show the changed common block, export finds itself: it builds them anyway. The export folder is considered to be an export folder: a file that has been manually corrected remains until its page changes.

## 22. Message Language

**Approved 21 November 2026 year.**

**Implementation.** The compiler, CLI, and specification use English.

**Why not.** Messages are read primarily by agents and searched for. Habits from Astro (`set:html`, `<slot>`, `Astro.props`, markup inside `{}`) the compiler recognizes and says what to write instead.

*22 November 2026 The author of the project decided: everything that was for Astro has been removed. Tips for his records — `---`, `<Fragment>`, `set:html`, `class:list`, `Astro.props` No more: they are answered. Svelte and JavaScriptlike any other markup and code. Your tips Shugo Stay where the message doesn’t say what to fix: slots Svelte 4The first syntax Shugo, `runes={false}`, marking inside `{…}`Type imported without `type`, import layout, component from package npm A component that shows itself infinitely.*

## 23. Small

**Waiting for approval**, except for calling himself.

- **The component can call itself.** *Replaced by 21 November 2026 year:* as in Svelte 5 — the component imports itself; `<svelte:self>` works with a warning. An endless call with the same parameters is caught with an understandable error. *With the 22 of November, the 2026 is year and the component that renders on-site ([51](#51-a-component-that-endlessly-shows-itself)).*
- **Module path Go** — `shugo`. Before publication, it must be replaced with the present one.
- **Author of commits** is the name of `itareo` and the owner's mail, specified only in this repository.
- **Page queue.** Pages are calculated one by one, in a row: there is nothing to wait for ([Data loading](data-loading.md#decisions)). The JS process is one.

## 24. Verification on agent

**Re-checking later**, the solution of 21 November 2026 year: we will check more later.

**What's done.** The individual agent was given only [memo](authoring.md) and the `shugo` commandno source, examples, or specificationand the task: a blog with a breakdown into pages, tag pages, nested layout, three components given in JSON, styles, and script.

**What happened.**
- The site from 25 pages was collected on the first try. There were no build errors, HTML is checked for shielding, links and nesting layouts.
- One real trap: the agent imported JSON with data like in Vite and Astro. The imported file becomes part of the code, and `shugo update` has not seen any changes to it. Fixed: `update` now notices himself that the project has changed, and compiles it again.
- The update report named three changed pages, and the export recorded six files: another three pages showed a changed card. Fixed: the report appeared the number of pages on which HTML changed.
- Spaces in the memo: addresses when broken down into pages, `page` fields, priority routes where to keep data files that types are not checked. Added.

**What it does not show.** The agent did not need error messages, so they were not checked on the agent. The task was one, the model one.

## 25. Service symbols in values are shielded

**Waiting for approval.**

**What's done.** JS transmits entries in Go messages in which characters with 0–3 codes serve as separators. The first version silently cut them out of meaning. Now JS shields them inside the value, and with them the 4 symbol, which it shields: the 4 symbol, then the symbol code plus 0x40. Go removes the shielding, and the corrupted shielding stops the upgrade. The attribute name from `{...attributes}` with this symbol is an error, as are other names that cannot be the attribute name.

*With 22 November 2026 year attributes writes Svelte: name from `{...attributes}` with space, quote, `/`, `=` or `>` it silently skips, and the control characters leave in the name. Screening on the way from JS to Go remains: now it is HTML blocks, not values.*

**Why not.** The value should reach the page as the project code gave it. The characters cut out changed the text imperceptibly.

## 26. Project without database

**Approved 21 November 2026 year.**

**What's done.** A project without a database `shugo update` does not calculate anything if the project itself has not changed. If it has changed, the project is compiled anew and everything is calculated. Previously, such an update always calculated everything.

**Why not.** The data of such a project is in its code, and the code changes only with the project. Everything that the page reads from other places is not tracked when working with the base: `shugo build` calculates everything and reads it again.

## 27. Commands

**Waiting for approval.**

- `shugo dev` updates the site in the same way as `shugo update`: after changing the source code compiles and calculates everything, after changing the database - what the changed lines read, after changing other files - nothing. Previously, any changed file calculated the entire site anew.
- The team refuses the option it does not use: `shugo export -check` is an error, not an option that was silently missed. `-runtime` is only taken by commands that execute the project code: `build`, `update`, `dev`.

*Since 23 November 2026, `status` takes `-runtime` too: when no development mode runs, it updates the site itself ([61](#61-shugo-status-how-made)).*

**Why not.** The agent who transmitted the option is waiting for action from it. Silence would hide the error.

## 28. HTML as in the server Svelte 5.59.1

**Waiting for approval.** Author's solution is to copy the behavior of Svelte templates. How it is done:

- Shugo is fixed on one version of Svelte, 5.59.1. The page matches what `render()` gives this version, bytes per byte, except for hydration tags and style class. Match check benchmarks from the real Svelte: 30 tasks in `test/svelte/`, template tests and random pages — [Shugo and Svelte](../docs/svelte.md).
- Svelte version update new benchmarks and correction of discrepancies.
- Derogations: hydration labels are not written, style class is placed on all elements ([32](#32-style-class-on-all-component-elements)), `<svelte:head>` - only in the page and layout ([30](#30-sveltehead-and-title)), there are no availability warnings, runes are not checked. Derogations are listed in [Templates](templates.md#how-shugo-differs-from-svelte).

*C 22 November 2026 the Year Templates Compiles and Renders Himself Svelte 5.59.1, sewn into Shugo (author's decision): page coincides with the conclusion Svelte Building and updating Svelte - means to replace the sewn compiler and server part and run tests ([40](#40-server-part-of-svelte-is-sewn-into-shugo)); c 23 November — change the version of the package dependence `shugo` ([57](#57-svelte-svelte-check-and-typescript--package-dependencies-shugo-how-to-make)). There are three differences: comments of hydration are cut ([44](#44-comments-of-hydration-are-cut-by-sight)The layout context does not reach the page ([42](#42-shared-components-do-not-use-context-or-propsid)), warnings about what is changing in the browser, pages do not have ([34](#34-checks-svelte)).*

**Why so strict.** The template should be transferred to Svelte And then there will be islands. Svelte. If only Shugo Repetitive Svelte "about", the agent could not count on any of the rules: gaps at the edges of the blocks, `false` in the text, `class` from the array.

## 29. `<script module>` and export

**Waiting for approval.** `getStaticPaths` is exported from `<script module>`. Export from regular `<script>` is a prompt error, `export let` is a prompt error about `$props()`.

**Why not.** In Svelte, `<script module>` is performed once per module, and `<script>` is executed every time a component is displayed. `getStaticPaths` is a route function, not a display function: in `<script>` it would see variables that are not present when it is called. `export let` in Svelte 5 is also an error. In SvelteKit, the list of pages is written in a separate file `+page.ts` (`entries`); in Shugo, it remains in the page file as before.

*C 22 November 2026 the Year of Compile Svelte. Error Shugo — only `getStaticPaths` the City of London `<script>`Other exports from `<script>` Svelte 5 Accept. `export let` The mistake itself Svelte, `legacy_export_invalid`: its text and prompts `$props()`.*

## 30. `<svelte:head>` and title

**Waiting for approval.**

- Contents `<svelte:head>` falls into place `%shugo.head%` of `src/document.html`, in the order of the document: external layouts, internal, page. `<title>` is one the last, and stands after the rest. This is what Svelte does. Since November 22 2026, the head assembles the server when it shows the page: `<svelte:head>` blocks lie in the record of the template that wrote them ([Blocks](../docs/blocks.md#page-head)).
- `<svelte:head>` works only in the page and in the layout. In the normal component, this is an error: the common component, which is calculated once per entire site, does not have a page in which `<head>` to write. Allow it in components that are not common, you can: the head of the page collects the server from the blocks of all the templates that he showed.

*With 22 November 2026 year `<svelte:head>` works in any component: its renderer Svelte. What gave the common component lies in its record, and the server puts this in the head of each page where this block is shown.*

## 31. Snippets and common blocks

The **Waiting for approval.** Snippet without parameters, written inside the component tag (`children` too), is calculated where written and stored in the caller's record. The component to which such snippets were transferred remains a common block. Therefore, the layout is stored by its own record, although each page passes it its `children`. The snippet with parameters is calculated where it is shown by `{@render}`, - [Blocks](../docs/blocks.md).

*22 November 2026 refined [43](#43-render-shared-block-snippets-separately): such a snippet Svelte renders separately, with its head and `<title>`, and a snippet that does not render so leaves the component in place.*

## 32. Style class on all component elements

**Deferred** is the author of the project 22 November 2026 year. *Closed the same day by the decision of the author of the project that the templates compiles Svelte: class puts itself Svelte, only on selected elements, and throws out extra selectors.* As it was: Svelte puts the class `svelte-…` only on the elements that selector selects, and throws selectors that do not choose anything. Shugo put a class on all components and left all selectors.

**Why not.** To select elements like Svelte, you need to parse selectors and match with a template, including blocks and dynamic classes, a noticeable part of the Svelte compiler. The page view does not change from this. The question is whether to do exactly in [Styles](styles.md#open-questions).

## 33. Extensions `.svelte` and `.island.svelte`

**Approved 22 November 2026 year.** Common templates have the extension `.svelte`. The suffix `.island.svelte` marks components that are hydrated when called from Shugo; the filename shows this in the editor, project tree and imports. Linking data from the address is specified in the call. [Svelte islands](scripts.md#svelte-islands)

The analysis of the usual templates is translated into the official parser Svelte 5.59.1. The assembly of Shugo still writes the framework and code that marks the reading of the data. TypeScript is written in `<script lang="ts">`, as in Svelte. *The same day, the author of the project decided that the templates and compiles Svelte: the template frame is no longer, data readings are marked the same way, and HTML Sd Svelte. TypeScript the City of London `<script lang="ts">` He also handles Sveltenot esbuild ([46](#46-typescript-in-templates-is-the-one-that-accepts-svelte)).*

**It was.** Before the 22 of November, 2026 files were called `.shugo`, parsed by their parser Shugo, and TypeScript was accepted in any `<script>`. The file extension says that the `Shugo.query` file is not a component of the Svelte file. With the `shugo` module and the official parser, this argument has disappeared. The `.shugo` template is now an assembly error with a hint on how to rename it.

*Since 4 December 2026 a `.shugo` file is no template, and the build says nothing of it.*

## 34. Checks Svelte

**Waiting for approval.** C 22 November 2026 the Year of Compile Svelte, so errors and warnings are his own, everything: nesting elements, confused tags, runes places, outdated `<svelte:self>` and `<svelte:component>`Availability (`a11y_…`), unused selectors. Message Svelte As it stands, citing his explanation: `https://svelte.dev/e/…`. Not only warnings about what is changing in the browser are displayed: `state_referenced_locally`, `non_reactive_update`, `binding_property_non_reactive`, `perf_avoid_inline_class`, `perf_avoid_nested_class`, `store_rune_conflict`. Static page is rendered once, and the island to which they are important, Svelte compiles for the browser and warns there. Its errors Shugo Adds to Errors Svelte: shell markup in template, island tags, first syntax tags Shugo, slots Svelte 4 (`<slot>`, `slot="…"`, `let:`, `<svelte:fragment>`), `getStaticPaths` the City of London `<script>` and `---` at the beginning of the file.

The *As it was before this day:* parsing errors were Svelte, and the rest was repeated by Shugo, without warnings about availability and rune site checks.

*Since 23 November 2026, Shugo also warns of what works only in a browser — event handlers, `$state`, `$effect`, `onMount` and the like — in a template that a static page shows, where Svelte says nothing of them ([60](#60-warnings-of-what-works-only-in-a-browser)).*

## 35. Folder `src`

**Waiting for approval.** Folder `src/` is the author's solution. Details:

- `src/` has `pages/`, `components/`, `lib/`, `styles/`; `shugo.json`, `data/` and `public/` at the root;
- `.svelte` files are only searched in `src/`; importing a `.svelte` file from another location is a prompt error;
- `@/` in import means `src/`, as is customary in Vite projects;
- the store stand scripts moved to `examples/catalog/scripts/`: only the site code remained in `src/lib/`.

## 36. The `src/site.html` shell

*Since 24 November 2026 the file is called `src/document.html`, by the decision of the author of the project: [62](#62-the-document-srcdocumenthtml-how-made). The rest is as it was.*

**Left as is, the approval is delayed** by the author of the project 22 November 2026. Separate file with places `%shugo.head%` and `%shugo.body%` and the name `site.html` - the author's decision. Details:

- No file - takes the shell of the framework: `<!doctype html>`, `<meta charset="utf-8">`, `<meta name="viewport" …>` and both places; `lang` is not in it.
- Each place stands exactly once, the head is before the body. Otherwise, the assembly stops with an error that says what is wrong.
- The shell is copied as written: there are no expressions in it, essences and gaps are not touched.
- The template that `<html>`, `<head>`, `<body>` or `<!doctype>` write is an assembly error, one per file, with a hint about the shell and `<svelte:head>`.
- In place of `%shugo.head%`, what the templates gave in `<svelte:head>` is followed by a link to styles; in place of `%shugo.body%`, a page is followed by, then, in development mode, a script reboot.
- Modify shell - change project: the next build calculates the site again, as after editing the template.

**Why not.** This is how `src/app.html` is arranged in SvelteKit, and the agent knows this technique. Error instead of silent `<html>` inside `<body>` says where to move the markup. Compute the site again after the shell is not necessary - pages do not depend on it - but any project revision is also arranged; a separate path for the shell can be done if this becomes noticeable.

## 37. Files not in HTML: module with `GET`

**Left as is, the approval is delayed** is the author of the project 22 November 2026 year. Module `src/pages/sitemap.xml.ts` with `GET` — the author's decision. Details:

- `GET` gets nothing and returns a string. `async`, promise, `Response` and object are a prompt error: for an object, `JSON.stringify`, for `Response`, return the text itself. `GET({ params })` is a prompt error about `page.params`.
- File type is an extension in the name before `.ts` or `.js`. Module without it (`data.ts`) - error: so in the page folder does not hide the code that does not give anything. A module whose name or folder starts with `_` is an import code; `.d.ts` is a type declaration, not a module.
- `index` in the module name is a common name: `blog/index.xml.ts` gives `/blog/index.xml`, not `/blog.xml`.
- Options and `getStaticPaths` are like a page; an address that has no name left before the extension is an error.
- There are no layouts and shell in the file: the text is written as is.
- The server responds with an extension type, just like for files from `public/`; the unknown extension is `application/octet-stream`.
- When two routes name the same parts of an address, the first one is the one with the extension: `/[id].json` before `/[slug]`.

**Why not.** This is how Astro files are written.`src/pages/rss.xml.js` S `GET`) and SvelteKit (`+server.ts` S `GET`A line instead of `Response` Because the pages in Shugo It is not written without waiting, but text. `Response` is read only by waiting. The file is the same page for storage and analysis of changes: one entry from one block, so the update calculates it on the same lines read.

## 38. Exporting module files

**Left as is, the approval is delayed** is the author of the project 22 November 2026 year.

- The module file is written under its address: `/sitemap.xml` - `sitemap.xml`, `/api/jug.json` - `api/jug.json`.
- The repository remembers the route of the page that is missing, and the export deletes the file with the correct name: `api/jug.json`, not `api/jug.json.html`.
- Export list `.shugo-export.json` lists the files of the modules. Export, which builds all pages again, removes from them those that the site no longer has; it finds pages in HTML by extension `.html`, as before.

**Why not.** The page file name in HTML is output from the address, and the module file name is not: `/v1.2` can be both a `v1.2.html` page and a file. Without the route, exports would not know what to delete, and would leave an outdated file.

## 39. Stand `examples/islands` removed

**Waiting for approval.** The author agreed to leave one search, `search("table", { … })`, and transfer the stand `examples/islands` to it. It is impossible to translate it into one, so the stand is removed:

- Price and availability signatures, discounts and filter by size built an old search on Go according to the store scheme, with options from the second table. General search gives columns of one table, and the SSR program on the island server does not calculate the expression: signatures would have to be put in the table ready. After the translation, the stand would become a copy of the product page from `examples/search`.
- The islands without search — a counter and two islands on one page — went to `examples/search`, the `/counters` page.
- The experimental reportsthe methods, checks, measurements, and history examinedare compressed into [Svelte islands](../docs/islands.md); the full text and measurement scripts remain in the git history, in the `islands` branch.
- Old search tests that checked for common propertiesreader accuracy, route enumeration, module level search, write during calculationwere rewritten for general search.

**What's lost.** Old search changed price right in the index by journal; general builds the table index anew when its column changes: on 100,000 products near 1.2 s.

## 40. Server part of Svelte is sewn into Shugo

**Approved by the author of the project 22 November 2026 years:** “Svelt built-in version”, and the browser part too. Details below — as it was done.

**Changed by the decision of the author of the project 23 November 2026 year:** is not embroidered in `shugo`; Svelte is one version of the `shugo` package dependency, through which Shugo is put into the project ([57](#57-svelte-svelte-check-and-typescript--package-dependencies-shugo-how-to-make)). A copy of Svelte in `internal/svelte/vendor/` has been deleted.

Compiler Svelte 5.59.1 was sewn into Shugo and before. Now its server part is also nearby: modules `svelte`, `svelte/internal/server`, `svelte/server`, `svelte/store`, `svelte/reactivity`, `svelte/reactivity/window`, `svelte/easing`, `svelte/transition`, `svelte/animate`, `svelte/motion`, `svelte/events`, `svelte/attachments`. Each - one file, the common code - in the common pieces, 265 KB. They collect esbuild from package npm the same version of the script `internal/svelte/vendor/make.go`for the server and without code, which works only during development. The server part is sewn into `_build/eval.mjs`. Importing another module Sveltefor example `svelte/legacy`Error with the list of those that are available.

**Why not.** The code that the compiler issued only works with the server part of the same version. Taking it from the `node_modules` project would mean requiring `npm install svelte@5.59.1` to each project, even without islands, and check the version. *C 22 November 2026 the Year of Stitching and Browser Part - Modules `svelte`, `svelte/internal/client` and the same ones that the server has, which make sense in the browser, 403 KB, - and the islands compiles the same sewn compiler: the project with the islands does not need to put anything. Nearby lies acorn 8.19.0Parser JavaScriptwhich he works SvelteNo change: them Shugo Read the server code of the island linked to the request.*

## 41. Rune-only templates

**Waiting for approval.** Templates compile with `runes: true`: Svelte syntax 4 is `export let`, `$:`, `$$props` is a Svelte error. `<slot>` Svelte still accepts with a warning in this mode, and `slot="…"`, `let:` and `<svelte:fragment>` are silent; Shugo considers all this a mistake with a hint about snippets. `slot="…"` is a slot of Svelte 4 only when the item is directly in the component tag; elsewhere it is a common attribute, for example for a custom item.

*22 November 2026 year author of the project decided: `<svelte:options runes={false} />`, which includes the syntax Svelte 4, is also a bug, with a hint. Islands compile on runes as well ([49](#49-islands-only-on-runes)).*

**Why not.** One entry for all - fewer errors in the agent. Slots Svelte 4 Svelte transmits differently than the snippets, and the common block to which they were given could not show what was given to it.

## 42. Shared components do not use context or $props.id()

**Waiting for approval.** The rule of the common component ([3](#3-which-blocks-are-shared)) is added: renders on-site a component that itself or through what imports and shows,

- takes the context of Svelte — `getContext`, `setContext`, `hasContext`, `getAllContexts`, `createContext`;
- calls `$props.id()`;
- shows the snippet inside `<select>`;

and another component, which was transferred to `bind:`. The layout is rendered separately from the page, so its context does not reach the page, and the names of `$props.id()` in it begin with the number of his file: `b3-s1`.

**Changed by the decision of the author of the project 23 November 2026:** a component that takes the context of Svelte is rendered in place only where its place gives it a context or a snippet, and is shared elsewhere ([59](#59-a-component-that-takes-the-context-of-svelte-is-shared-where-its-place-gives-none)).

**Why not.** The shared block is rendered once, separately from the places where it stands. The context would give it components around — they are not with a separate render. `$props.id()` counts components that were previously rendered on the page there is no such account in the common block, and one name would appear on the page twice. The `<select>` value marks the selected `<option>`, and the `<option>` from the snippet is written elsewhere. Through `bind:`, the component writes to the one who showed it, and this will not happen with a separate render. Before Svelte, these funds were not in Shugo.

## 43. Render shared-block snippets separately

**Waiting for approval.** The snippet without parameters given to the common block is rendered separatelyby its render of Svelte, where written, with the context of this placeand stored in a place record along with what it gave to `<head>`, and by its `<title>`. The server shows it where the shared block shows it: the head and title go in the same order as Svelte, and the snippet, which the shared block did not show, does not give anything to the head. Snippet renders even if the shared block does not show it now: then the place record is ready when the shared block after changing its data begins to show it.

If the snippet cannot be rendered this way it falls or calls `$props.id()` the component is rendered on-site, along with its snippets, by the usual Svelte render. A snippet with parameters, even with default values for everyone, always leaves the component in place: the component shows it with its arguments. This is recognized by the source of the snippet function: such parameters are not included in the length of the JavaScript function.

The only difference from Svelte is that the layout context does not reach the page ([42](#42-shared-components-do-not-use-context-or-propsid)).

**Why not.** So the common block is calculated once, and the HTML pages are the same as the Svelte. The first version of the renderer snippet inside the render space, between labels: then the snippet under a condition that is in the common block false, dropped the assembly, its `<title>` played the title of the common block, and the `$props.id()` in the snippet shown twice gave two identical names. Each case is checked by `TestSvelteSemanticsAcrossBlocks`.

## 44. Comments of hydration are cut by sight

**Waiting for approval.** The author of the project decided to cut out comments Svelte everywhere except islands. Comments of the type that writes Svelte 5.59.1: `<!---->`, `<!--[-->`, `<!--[!-->`, `<!--[1-->`, `<!--[-1-->`, `<!--]-->`, `<!--$s1-->`hash components like `<!--1f5b1r6-->` and `<!>` At the end of “The Rich” `<select>`. `{@html}` output value by string, as y Sveltebut its function Shugo Replaces his: HTML Stands between the tags ShugoNot between comments. SvelteAnd the comments inside it remain, even the same kind.

**Why not.** Svelte can not help but write these comments: Svelte 5 does not have such a parameter. There are no other comments in the Svelte output — he does not display the template comments, except those brought by `{@html}`, and their Shugo does not touch. There is one possibility of error: the text `<!--[-->` inside `<script>` or `<style>`, written directly in the markup; this was not the case.

## 45. Storage page table — with rowid

**Waiting for approval.** Table `page` storage declared without `WITHOUT ROWID`; storage layout is `8`.

**Why not.** In a table without a rovid SQLite holds about a quarter of its volume on a file page, about 1,000 bytes, and takes the rest to a separate page, almost empty. Records with HTML — about 850 bytes on average and more on product pages — are often longer: on 10,000 of goods, the file was 32 MB, of which 13 MB is empty; with rovid, 20 MB. Price is another search for the index on the page query, the return from this has not slowed down.

## 46. TypeScript in templates is the one that accepts Svelte

**Waiting for approval.** `<script lang="ts">` compiles Svelte: it erases types, and `enum`, namespaces with values and other constructs that TypeScript converts into code, is a Svelte error. Previously, Shugo had been running the script through esbuild and `enum` was running. Instead of `enum`, it is a `as const` object and type from it. Import type without `type` Svelte leaves in the code, and assembly stops: `No matching export in "src/lib/types.ts" for import "Product"`. Therefore, type is imported via `import type`: `import type { Product } from "@/lib/types"`. Previously, such imports were removed by esbuild. The `.ts` modules are still being processed by the esbuild.

*With 22 November 2026 year to this message Shugo adds a hint if the module declared a type or interface with the following name: `Product is a type, and a type is imported with type, import type { Product } from …`.*

**Why not.** So in Svelte: SvelteKit by default also does not pass scripts through TypeScript. The agent who knows Svelte 5 knows this rule as well.

## 47. Posts by Svelte with reference

**Waiting for approval.** Errors and warnings Svelte are displayed in its text, in one line, with reference to the explanation: `` `</div>` attempted to close an element that was not open https://svelte.dev/e/element_invalid_closing_tag ``. Shugo messages are still in English, without references ([22](#22-message-language)). Two Svelte messages have been replaced by their own: about `await` in the Shugo component explains that the page is calculated without expectation, and about the markup inside `{…}` - what `{#if}` and `{#each}` are needed. The second is with the 22 of November 2026; it is recognized by the error of parsing JavaScript before `<` and by letter. Svelte's warning about the colon in the attribute name of `request:…` is not displayed: this is a Shugo entry for islands, and Shugo itself speaks about it.

**Why not.** The agent finds a rule and example of correction in Svelte.

## 48. Modules with runes

**Waiting for approval.** Modules `.svelte.js` and `.svelte.ts` compile Svelte, `compileModule`, as in SvelteKit: for pages for server, on the island for browser and for server. Svelte only reads JavaScript, so `.svelte.ts` first takes off the esbuild types; the Svelte source card is routed through the esbuild card, and the error shows a string in `.svelte.ts`.

**Why not.** So in Svelte 5 write the state, which is divided by components, and the islands need it in the browser. Before that, `$state` in such a module fell when calculating a page with an unknown error.

*22 November 2026 year the author of the project decided: such modules in `src/pages/` - code for import, not site files like `.d.ts` and files with `_`.*

## 49. Islands only on runes

**Waiting for approval.** Islands compile the same Svelte with `runes: true` as templates: `export let`, `$:` and `<svelte:options runes={false} />` in the island — errors. Previously, the island compiled the `svelte` package of the project, and Svelte solved by file, on the ru.

**Why not.** One entry for all `.svelte` files is less error for the agent. A normal component that stands in both the page and the island, otherwise it would compile in them differently.

## 50. Styles `css="injected"` — once per page

**Waiting for approval.** Svelte gives `<style>` a component with `<svelte:options css="injected" />` in the head of the page. Shugo puts it in a block record with a hole of its kind, `s`, and the server writes each such `<style>` to the page head once, no matter how many blocks page, layouts, shared blocks it did not give.

**Why not.** In one render, Svelte writes such a `<style>` once. The common block and layout are rendered separately from the page, and without this, the component shown on both the page and in the common block would give the head two identical `<style>`.

## 51. A component that endlessly shows itself

**Waiting for approval.** Components that are rendered on-site are considered: more 512 embedded in each other is a calculation error with a file chain, `src/components/Tree.svelte shows itself without end: src/components/Tree.svelte → src/components/Tree.svelte`. If there is no repetition in the chain, the error calls the deepest file.

**Why not.** Otherwise, JavaScript falls off `Maximum call stack size exceeded`, without a file and string, although [23](#23-small) promises a clear error. 512 is deeper than any real tree and smaller than the stack of Bun and Node holds.

## 52. How the assembly recognizes package components

**Waiting for approval.** The author of the project decided that the component Svelte from the package npm is still a bug with a hint. The assembly recognizes it as follows: the import path ends on `.svelte` or `package.json` packet in `node_modules` calls the components of Svelte a `"svelte"` field or a `"svelte"` condition in `"exports"`. So the component packages declare themselves for SvelteKit and Vite. The package that gives both components and ordinary code is also a mistake: what exactly is taken from it, the assembly does not disassemble.

**Changed by the decision of the author of the project 23 November 2026:** a page shows the components of packages, and nothing is told of them at the import ([58](#58-components-of-packages-in-pages-how-made)). Below — as it was.

**Why not.** The build package code does not compile, and such a component fell when calculating: on Bun - page, on Node - the whole process, without a hint.

*22 November 2026 year verification moved to where the assembler allows the import of the package: component is the path it found, on `.svelte`, or the package whose `package.json` names components. In the islands, the components of the packages work: the island compiles the same Svelte.*

## 53. Files of the package manager — source of the project

**Waiting for approval.** `package.json`, `bun.lock`, `package-lock.json`, `pnpm-lock.yaml` and `yarn.lock` are included in the source code of each project: after their change, `shugo update` collects the project again and calculates the site. They used to only enter when the project had islands. The build revision is 5, so the project assembled earlier is reassembling once.

**Why not.** The page code takes packages from `node_modules` when calculating, and the collector does not see them. Updating the package in the project without islands left the pages old, and no one talked about it. Editing files inside `node_modules` hands does not catch it.

*22 November 2026 Year-round packages are being assembled in `eval.mjs` ([Project structure](project-structure.md#decisions)), and each of their files in the assembly is a source with a hash: you can see and edit inside `node_modules`. The files of the package manager remained sources for what is taken from `node_modules` by the assembly, Tailwind.*

## 54. Site modules are not waiting at the top level

**Canceled by the author of the project 23 November 2026 year:** "let's return the use of await". Waiting at the top level of `<script module>` and site modules again works, checks are removed. Below - as it was.

The author of the project decided to intentionally ban `await` at the top level of `<script module>` to see where the wait is needed and track the data past the database. The ban applies to all site modules that calculate pages: `src/lib/`, modules with runes `.svelte.ts` and `.svelte.js`, modules among the pages. `await` and `for await` at their top level is an assembly error in its place: Shugo asks esbuild to assemble a module for the environment without such an expectation, and he calls the place. You can wait inside the function. Islands and modules that import only islands are code for the browser: they can wait. The memo no longer advises to prepare at the top of the module what is waiting, for example, code highlighting.

**Why not.** Without this prohibition in `<script module>` Transferring the waiting to `src/lib/`where he was advised to carry the memo, and the ban would not show anything.

## 55. Packages in `eval.mjs`: how made

**Waiting for approval.** The author of the project decided that the packages are put by the package manager of the project, and the page code is collected with them. Details:

- Importing a package first allows the assembler to itself, in the same way as it will then collect, and checks the package for its `package.json`. The error occurs at the point of import, including import from another package.
- Package is not in any `node_modules` around the file — error with the installation command. The command is on the project lock file: `bun.lock` — `bun add`, `package-lock.json` — `npm install`, `pnpm-lock.yaml` — `pnpm add`, `yarn.lock` — `yarn add`without it, in the form of an early time that calculates pages.
- Versions SvelteWhat the package calls `peerDependencies` or `dependencies`Checked by Library Go `github.com/Masterminds/semver`She understands the ranges npm. A record that is not a range, for example `workspace:*`He doesn't talk about anything.
- The package written for CommonJS, the framework library gives `require`, `__filename` and `__dirname` assembly through `globalThis`: it is performed first, before the site code. Their ads of these names in the modules do not face them.
- An error while the site code is loaded goes to Go just like a page error: it is caught by the `uncaughtException` handler, and Bun, and Node calls it for an error at the top of the module. Previously, the process was just completed, and Go wrote that it ended before the site is computed.
- The error `ENOENT`, whose innermost place is in the package, gets a hint: the package reads the file next to its code, and the code is now in `_build/`.
- esbuild's message about a file it can't assemble, `No loader is configured for ".node" files`, gets a prompt to take a packet on one JavaScript.
- In the islands, the same checks are made except for the components: the islands compile them. *Since 23 November 2026 the pages compile them too ([58](#58-components-of-packages-in-pages-how-made)).*
- Build revision - 6: A project assembled when packages were taken from `node_modules` when computed is reassembled once.

**Why not.** So there's only one page. Svelte: `getContext` the package sees the context of the page, and the package `svelte/store` works without package `svelte` in the project. The missing package is at the assembly, at the place of import, and not at calculation. Changes to packages are visible as accurately as changes to the project code. Checked on Bun and NodeCommonJS Package `require` and `__dirname`Package with `getContext` and `svelte/store` Next to a stranger `svelte` the City of London `node_modules`, missing package, package under Svelte 4, native code, reading your file.

## 56. Package npm `shugo`: how made

**Waiting for approval.** The author of the project decided that Shugo is always put into the project through `bun add shugo` to types come into the project themselves. Details:

- It is arranged like esbuild: the `shugo` package gives a command, and the ready program under the system lies in the `@shugo/<system>-<cPU>` package - an optional dependence with the `os` and `cpu` fields. System six: Linux, macOS and Windows, each on x64 and arm64. The program is assembled without cgo, so all six are assembled on the same machine, about one and a half minutes; each weighs 17–18 MB, in the archive - about 7 MB. There are no installation scripts: Bun defaults and does not run them.
- The package command is `bin/shugo.js` on Node or Bun: it finds the system program and runs it with the same arguments, and ends up just like the program. Without the system package, it says what to put.
- The `shugo` module types are `index.d.ts` packages. The `TestTypesOfTheModuleShugo` test checks them against what the `shugo` module exports.
- Svelte types are from the same version of the `svelte` package as the program: the `shugo` package puts it dependent. It does not take assembly. *With 23 November 2026 year assembly takes Svelte from it, and in the program Svelte is not ([57](#57-svelte-svelte-check-and-typescript--package-dependencies-shugo-how-to-make)).*
- `tsconfig.json` package settings with which Shugo collects: `moduleResolution: "bundler"`, `verbatimModuleSyntax`, `allowImportingTsExtensions`, strict verification, `@/` is `src/`. He writes the project paths through `${configDir}`, so `tsconfig.json` project is one line of `{ "extends": "shugo/tsconfig.json" }`; so can TypeScript with the version of 5.5. `ambient.d.ts` connects Svelte types with runes: `.svelte.ts` modules know `$state`.
- The version is put `npm/make.go`: in the package `shugo` it is written as `0.0.0` - and his own, and packages for the system.
- Packages license while `UNLICENSED`. *Until 23 November 2026 year in each package under the system lay and license Svelte: the program carried Svelte inside.*

**Why not.** So make the tools on Go and Rust, which are put from npm, - esbuild, Biome, Turborepo: the package manager himself chooses the program for the machine, and nothing is downloaded past it. 23 checked November 2026 on Linux: `bun add` put a command, the program of this system and Svelte, `bunx shugo build` put together a site, and TypeScript 5.9 and 7.0 and `svelte-check` found no other errors.

## 57. Svelte, `svelte-check` and TypeScript — package dependencies `shugo`: how to make

**Waiting for approval.** The author of the project decided that Svelte, `svelte-check` and TypeScript are simply dependencies of the `shugo` package and nothing is embroidered in the program. Details:

- Versions are accurate: Svelte 5.59.1 The one that was made Shugo (`Version` the City of London `internal/svelte/svelte.go`), `svelte-check` 4.7.8 and TypeScript 5.9.3: `svelte-check` 4 works with TypeScript 5 and 6but not with 7who no longer JavaScript.
- Where Svelte and `svelte-check` lie, the program is told by the `shugo` package command: it finds them as its dependencies and transfers them to `SHUGO_SVELTE` and `SHUGO_SVELTE_CHECK`. So they are at `pnpm`, and when the layout of Bun, where the packages are not nearby. Without these variables, the program searches for them in `node_modules` project and folders around — so work repository examples. Svelte is another version — an error indicating what to put.
- The compiler and acorn are downloaded from the `svelte` package as is. Server and browser parts of the assembler takes from the same package with the condition `production`; import `svelte` and `svelte/…` in the project code and in packages leads there, not in `node_modules` project. The list of modules that can be imported is checked only with the project code and packages: Svelte sources import Svelte by name.
- To find the file, import checker itself asks the assembler to allow the path; such a request all Shugo extensions omit (`svelte.Resolving`), otherwise the substitution of `svelte/internal/server` would refer to itself.
- `shugo check` runs `svelte-check` project runtime with `--tsconfig ./tsconfig.json`; errors are its text, 1 output code.
- Development of Shugo: `package.json` repository with the same versions, `bun install` before tests. Tests indicate Svelte and `svelte-check` from `node_modules` repository through the same variables.
- Build revision — 7: a project assembled by the insewable Svelte is reassembled once.

**Why not.** One copy Svelte for the project - the same for assembly, editor and type checking - and there is no other code in the program. The package manager in the project is always: through it is put herself Shugo. Verified 23 November 2026 Year: Shop Pages 10,000 goods matched byte per byte with those that were given by the program with stitched Svelte, all 10,452; first assembly of the store on 100,000 goods, the same 15 s; Linux program - 16.7 MB instead of 18.5. `bun add shugo` the Archives Svelte, `svelte-check` and TypeScript, `bunx shugo build` I have a website, and `bunx shugo check` Found a fake error and comes out with a code 1.

## 58. Components of packages in pages: how made

**Waiting for approval.** On 23 November 2026 the author of the project decided that a page shows the Svelte components of npm packages, as an island does, once the costs were laid out: "let's do it". The author also asked why the build would compile the 2,250 icons of `@lucide/svelte` to show one: the build compiles only the components the code uses. Details:

- The Svelte of the `shugo` package compiles a `.svelte` file of a package for the server as it compiles a template, with `css: "external"`. Svelte tells by the file whether it is written with runes, as `sv create` sets SvelteKit up: runes are forced on the project's own files alone. Shugo's checks of templates do not apply to the file, and Svelte's warnings about it are not shown: the site cannot change it. An island compiles the components of packages the same way, and one written for Svelte 4 turns on `svelte/internal/flags/legacy` in the browser.
- A component of a package is rendered in place, in the block of the component that shows it, and is never a shared block of its own. What Svelte reads of it counts for the component that shows it, as for a module it imports: `$props.id()` and a snippet inside `<select>` keep that component in place, and the context of Svelte keeps it in place where its place gives a context ([59](#59-a-component-that-takes-the-context-of-svelte-is-shared-where-its-place-gives-none)). Its styles go into the style sheet of the site.
- The bundler takes the exports of packages by the condition `svelte` too: the template of a package of SvelteKit gives its components by `svelte` alone, and Vite takes them so.
- Svelte compiles only the files of packages the code uses. esbuild loads every file that a module of a package names, `export { default as Star } from "./star.svelte"` 2,250 times over, and drops what the code does not use only afterwards. So a file of a package that Svelte compiles is first loaded as a module that takes all from an external one, and the `sideEffects` of its package tell esbuild whether to drop it, as they would of the compiled file. The build runs again with the files whose external modules the output kept, and with the files of their packages that they import by relative paths, until the output keeps none. The builds share one esbuild context, which keeps what it parsed. A package without `"sideEffects": false`, or a pattern that leaves its `.svelte` files out, keeps every component that is named, and they are all compiled, as before.
- A component the code does not use is not compiled: one that does not compile does not stop the build, and it is no source of the build.
- A mistake the bundler finds in the code compiled from a component of a package is told at its place in the `.svelte` file.
- An import of `$app/…`, `$env/…`, `$service-worker` or `$lib/…` is an error: Shugo is not SvelteKit. From a package, the error names the package as made for SvelteKit; in the project, `$lib/x` is told to be `@/lib/x`.
- `shugo update` hashes the sources of the build several at once: a package of icons brings thousands.
- The format of the skeleton is 9, see [59](#59-a-component-that-takes-the-context-of-svelte-is-shared-where-its-place-gives-none): a project built before is built again once.

**Why not.** A page could not show a component of a package while an island could: the ban only meant that this was not done yet ([52](#52-how-the-assembly-recognizes-package-components)). Measured on 23 November 2026 with `@lucide/svelte` 1.78.0 on Bun, on a machine under other load:

| | Every loaded component compiled | Only the used ones |
| --- | ---: | ---: |
| A page with `import { Star } from "@lucide/svelte"`, build | 3.5 s | 0.7–1.0 s |
| The same with `import Star from "@lucide/svelte/icons/star"` | 0.22 s | 0.25–0.5 s |
| An island with `import { Star } from "@lucide/svelte"`, build | 7.7 s | 1.2–1.3 s |
| `shugo update` with nothing changed, after the page with the first import | 70 ms, 4,600 sources | 23 ms, 2,500 sources |

Two components of the package are compiled for the page, the icon and the component it shows. What the first import still costs is two runs of esbuild over the 4,700 files the package names; the second import takes one run more than before, which finds that the icon is used.

## 59. A component that takes the context of Svelte is shared where its place gives none

**Waiting for approval.** On 23 November 2026 the author of the project decided it together with [58](#58-components-of-packages-in-pages-how-made): every icon of `@lucide/svelte` takes its defaults from the context of Svelte, which `setLucideProps` sets, and by [42](#42-shared-components-do-not-use-context-or-propsid) any component that showed an icon was rendered in place. The author asked why the context gets in the way. Details:

- The build marks as `contextual` in the skeleton a component that takes the context of Svelte, itself, through a component of a package it shows or through a module it imports, and that depends on its place by nothing else: neither `page` nor `$props.id()` nor a snippet inside `<select>`.
- At a call of such a component, the runtime keeps it apart as a shared block when the place has no context, `getAllContexts()` is empty, and gives it no snippet. Elsewhere it is rendered in place, as before.
- A shared block is rendered without a context, so a component that takes the context and is shown by a shared block where nothing set a context is a shared block of its own.

**Why not.** A shared block is rendered apart, without a context. Where the place has no context either, the component shows apart the HTML it shows in place. A snippet is left out because the component may set a context that the snippet reads: `<Tabs>` with `setContext` shows its `children`, and a `<Tab>` in them reads it, which a snippet rendered apart would not see. Measured on the catalog of 10,000 products, with a Lucide star on every product card:

| | Without the icon | The icon, by 42 | The icon, now |
| --- | ---: | ---: | ---: |
| Shared blocks | 10,009 | 8 | 10,009 |
| A change of one price computes | 1 page and 1 card | 7 pages | 1 page and 1 card |
| `store.db` | 17.4 MB | 55.4 MB | 25.5 MB |

The 8 MB the icon adds are its SVG in every card. With `setLucideProps({ size: 8 })` on a page, the card on that page is rendered in place, with the size from the context, as in Svelte. `TestContextIsSharedWhereThePlaceGivesNone` and `TestComponentsOfPackages` check both.

## 60. Warnings of what works only in a browser

**Waiting for approval.** On 23 November 2026 the author of the project asked that a build warn of `onclick` and `$state` on a regular page, where the page was built without a word and its button did nothing, and of the rest of what works only in a browser, by a mechanism that further checks can join. Details:

- The rules are a list, `browserOnly` in `internal/svelte/compile.mjs`. A rule has a code, the types of the nodes it looks at, in the markup and in the scripts, and a function that returns the message for one node, or nothing. They look at the tree that Svelte has already parsed for the build. A new check is one more rule, with its cases in `TestBrowserOnly`.
- The first rules:

  | Code | What | Where |
  | --- | --- | --- |
  | `static_event_handler` | `onclick={…}`: an attribute that starts with `on` and holds an expression, as Svelte tells an event attribute, which it leaves out of the HTML of a server; `on:click` of Svelte 4 | on an element, `<svelte:element>`, `<svelte:window>`, `<svelte:document>`, `<svelte:body>` |
  | `static_state` | `$state(…)`, `$state.raw(…)` | anywhere in `<script>` and `<script module>`, fields of classes too |
  | `static_effect` | `$effect`, `$effect.pre`, `$effect.root` | the same |
  | `static_mount` | `onMount(…)` of `svelte`, under any name it is imported by, and `svelte.onMount(…)` of `import * as svelte` | the same |
  | `static_binding` | `bind:…` | where handlers are; `bind:this` on a component too |
  | `static_action` | `use:…` | on an element |
  | `static_transition` | `transition:`, `in:`, `out:`, `animate:` | on an element |
  | `static_attachment` | `{@attach …}` | on an element or a component |
  | `static_window` | an import of `svelte/reactivity/window`, whose values are `undefined` on a server | in a script |

- A rule finds, the build decides. It warns of what the rules found in a template that a page shows: a page, its layouts and the templates they import through any chain of modules, as the bundler's graph of `eval.mjs` tells. The islands are bundled apart, so the graph of a page ends at an island. A template that an island shows too, directly or through other components and modules, as the bundles of the islands list their files, is not warned of, and an `.island.svelte` file is never looked at: there its handlers work, and a component that a page and an island share, such as a product card, is so on purpose. A template that nothing shows is not warned of either.
- A warning is written as the others are: file, line, column, what does nothing and why, and the advice to make the part that needs the browser an `.island.svelte` component: `src/pages/index.svelte:7:9: onclick does nothing on a static page: the page is rendered once, on the server, and Svelte leaves the handler out of its HTML; make the part that needs the browser an .island.svelte component`. The build goes on, and the page is what it was. The code of the rule is kept with the message, `svelte.Message.Code`, and is not printed.
- Not warned of: `$derived` and `$props`, computed on a server as in the browser; `$state(…)` and `$effect(…)` where the file declares `state` or `effect` itself otherwise than by a rune, or takes it from `$props()`, since Svelte reads them as a store then; `$bindable` and `bind:` on a component, which Svelte passes on a server too; `onDestroy`, which runs on a server; a function passed to a component as a prop, as `onclick={…}` on `<Card>`, since the element that gets it is checked in its own file; `<svelte:boundary>`, which is [open question 1](open-questions.md#1-svelteboundary-on-static-page); `{#await}`, whose branch for a promise is the same question; globals of the browser such as `window` at the top of a script, which stop the build when the page is computed; modules with runes, `.svelte.ts`, which an island may share with pages; and the components of packages, which the site cannot change ([58](#58-components-of-packages-in-pages-how-made)).

**Why not.** Svelte compiles a component for a server without a word of what only a browser does: the same file may be a part of an island. Shugo knows what Svelte does not: which files only a page shows. So it warns of these and keeps quiet of islands, where all of this works. The warnings of Svelte about what changes in the browser stay hidden for pages ([34](#34-checks-svelte)): those speak of reactivity, these of what never runs at all.

## 61. `shugo status`: how made

**Waiting for approval.** On 23 November 2026 the author of the project decided how editors and coding agents learn how a site stands. The page menu of the Creai editor needs every address of a site, those from `getStaticPaths` among them, with the file of each, and an error with its place rather than the last good site. For Astro, that list came from its internals, which break with its updates. The author turned down a command for every question and a status that grows with the site: one command, `shugo status`, tells what stops the site and what is worth knowing, flags add more to the same answer, `-pages` first, and `shugo dev` gives the same answer at `/_shugo/status`. Then: "let's do it". Details:

- The answer is about the files and the data as they are when it is asked. Before answering, the process that keeps the site brings it up to date if anything has changed since its latest update began: a file, by its size and its time of change, or the data, by its journal and by its file: a database put in the place of the one held open, as one restored from a copy, is another one, whatever the journal of the old one says. Updates go one at a time, whether the watcher or a question asks for them. A file of up to a megabyte that changed within two seconds before it is looked at is compared by its content too, as git does: within one tick of the clock of the file system, a file keeps its time of change, and its size too if one character replaces another.
- The compiled project is also checked against all its sources by their content, as `shugo update` does: packages and files linked from outside the project are sources too, and the watcher does not see them.
- While an update fails with an error of the project, a mistake the compiler finds or a failure of the project's code, its error is the answer until a file or the data changes again; the update is not run again for every question. Any other failure, such as a runtime that ended or a store that another command holds, may pass, and the next question tries again.
- What cannot be known is left out. While an error stops the site, the answer has no pages: the store holds the earlier site. The warnings of the compiler, those of what works only in a browser ([60](#60-warnings-of-what-works-only-in-a-browser)) among them, are kept with what it made, in `_build/warnings.json`, and those of the evaluation of the whole site in the store. Warnings have the fields of errors: `file`, `line`, `column`, `message`.
- `-pages TEXT` lists the pages whose address contains the text: for each route, its file, how many there are, and the first 100 in order. A shop of 100,000 products floods neither the menu of an editor nor the context of an agent.
- `shugo dev` writes its address, a random name and the folder of the project into `_build/dev.json` as soon as it listens, and removes the file when it is stopped. Until its first update ends, every request waits, pages too: a status asked meanwhile waits rather than computing the site beside it, and no page comes from the state the store held before. `shugo status` asks it only for the folder the note names, and takes the answer only from a server that gives that name in the `Shugo-Dev` header. With no development mode running, the command updates the site itself. Stopped by an interrupt or `SIGTERM`, development mode does not wait for an update under way.
- An error of the project's code has `stack`, the places in the files of the project it went through, the innermost first, and `shugo build` and `shugo update` print errors as status does.
- Found on the way: a failure in a file with brackets in its name, such as `[slug].svelte`, was placed in `%5Bslug%5D.svelte`, as the source map writes it, and its lines were not shown. The name is unescaped.

*Since 4 December 2026, development mode and status keep a site of their own in `_dev/`, and the note is `_dev/dev.json` ([64](#64-development-mode-keeps-a-site-of-its-own)).*

**Why not.** Every answer needs the errors, since a list or a page may be incomplete because of one: every question is the status and something more, and a command for each question would repeat them. A command that computed the list on its own would run the code of the project beside development mode, race it for `_build/`, and not know that development mode is compiling at that moment. Creai kept a bridge of 161 lines to `virtual:astro:routes` and `callGetStaticPaths` of Astro 7, with its own time limits and a limit of 50,000 addresses; for Shugo, it asks `/_shugo/status?pages=`. Next.js 16 answers agents at `/_next/mcp` in a similar way, but its `get_routes` gives the patterns of the routes only. The cost: after a code change, development mode computes the whole site, and the answer waits for it, about 15 s for 100,000 products. With pages computed on request, as the [Live Reload](../docs/proposals/live-reload.md) proposal has it, the list would wait for compilation and `getStaticPaths` alone.

## 62. The document `src/document.html`: how made

**Waiting for approval.** On 24 November 2026 the author of the project asked how `src/site.html` ([36](#36-the-srcsitehtml-shell)) could be called instead, `base.html` and `template.html` among others, and whether the document belongs in this file or in the root layout. The author decided: a file of its own, `src/document.html`, the root layout left as it was, and an error for the old name and for the name SvelteKit has. Details:

- `src/site.html` and `src/app.html` stop the build before anything is compiled, each with an error at the file. It says what the document is called, and to rename the file, or to remove it if the project has `src/document.html` too. *Since 4 December 2026 only `src/app.html` does: `src/site.html` was the name of the first days alone.*
- Until then, `src/app.html` was built without a word: nothing read it, the pages stood in the document of the framework, and `lang` was lost. After the renaming, a `src/site.html` left behind would have been lost the same way.
- Both count among the sources of the project, as files that are not there. One that appears later is a change of the project, so `shugo update`, `shugo dev` and `shugo status` tell of it.
- Other HTML files in `src/` are left alone.
- The sources of a compiled project have revision 8: a project compiled before is compiled again, and hears of its `src/site.html` at the first update.
- In the code, the shell is the document cut at its two places, as the skeleton keeps it. The format of the skeleton is the same.

**Why not.** The word `site` was taken twice: by the address in `shugo.json` and by the skeleton, `_build/site.json`. A document is what the file holds, in the words of HTML, and Shugo calls nothing else so. A template is any `.svelte` file, and `base` is the setting of a site in a subfolder, decided and not made yet.

The same day Claude Haiku 5.5, Sonnet 5.5 and Opus 5.5 were shown the file tree of a Svelte project, without documentation, in 132 short calls.

| Name | In how many of 12 lists of eight guesses | Average place | Header or footer put into the file, of 18 |
| --- | ---: | ---: | ---: |
| `app.html` | 12 | 1.0 | 2 |
| `template.html` | 12 | 3.1 | 3 |
| `document.html` | 12 | 4.1 | 0 |
| `base.html` | 5 | 5.4 | 2 |
| `layout.html` | 12 | 5.9 | 9 |
| `shell.html` | 11 | 6.3 | 0 |
| `root.html` | 12 | 6.6 | 3 |
| `site.html` | 0 | | 3 |

- Any name is understood once the file is there: all 96 answers put `<html lang>`, the class of `<body>` and the icon into it.
- A wrong guess costs one error, which names the file. Nothing tells of a footer in the document, so the last column counts more. It is about a tree without a layout: with `src/pages/+layout.svelte` in it, no model put a header or a footer into the file, whatever its name.
- `app.html` is what every model tries first, as in SvelteKit; the author did not take it on 22 November. The error covers the habit.
- The sample is small, and the models are of one family: 0 against 2 or 3 is a tendency.

The document stays out of the root layout. Of 24 answers to where `<html lang>` is set, 21 began with `src/app.html` and 3 with `+layout.svelte`. Svelte 5.59.1 renders the `<!doctype html>` of a component as `<!doctype html=""/>`, which puts a browser into quirks mode, so Shugo would have to write the doctype itself. A layout that reads the page for its `lang` would be kept for every page. And a layout that starts with the content of `<body>` moves between SvelteKit and Shugo as it is. What the file cannot do is change from page to page: there are no expressions in it, and the class of `<body>` is one for the whole site.

The harness and the answers are in `research/document-name` in thread storage.

## 63. SPAs: how made

On 24 November 2026 the project author chose `.island.svelte` for hydrated components and `.spa` for browser-rendered pages and sections. A folder suffix marks the entire section in the existing `src/pages/` tree. [SPA specification](spas.md) · [SPA architecture](../docs/spas.md)

- `.spa` is a suffix of the folder, `admin.spa/`, or of the page, `login.spa.svelte`, and not a part of the address. Inside, files are named as pages are.
- The layouts above an SPA wrap its document; those inside run in the browser. A shop and an admin share no layout when the shop lies in a group.
- The address of an SPA has no parameters, and all addresses below a folder belong to it. Pages there are build errors, and so is a dynamic page that gives such an address.
- There is no `getStaticPaths` in an SPA, and `query`, `search` and `paginate` are errors that say where data comes from instead. `page` works, and follows the address. A screen is made anew when its parameters change, and stays when the query alone does.
- The server knows the screens by the names of the files, and answers one document with 200 or 404. The table of screens is one for the server and the browser; a test compares how they read it.
- A section renders its `404.svelte` where no screen fits. A detail screen can also import that component when its data is missing.
- A click on an address of the SPA without a screen is left to the browser, which loads the document: a file of `public/` or a redirect may be there. What is shown is the same `404.svelte`.
- The document has `noindex`.
- `shugo export` writes the document for every screen whose address is known, and a script into `404.html` for the others.
- The document has a style sheet of its own in place of that of the pages. Until this was so, the fonts and widths of the shop reached the admin of the example.
- `eval.mjs` takes in the pages, layouts, modules and documents, and what they import. Until then it took in every component of `src/`, shown or not, and one that reads `window` at its top, itself or in a package, stopped the build. What SPAs alone show does not run on the server.
- Each warning is told once. A file that a page and an island share was warned of twice.
- `ssr` exported from `<script module>`, `$app/navigation`, `$app/state` and `+layout.spa.svelte` are errors that say what to write. An island that reaches for the browser as the server renders it is told of `onMount` and `$effect`.
- The sources of a compiled project have revision 9, and the skeleton format 10: a project compiled before is compiled again at the first update.

**Why not.** Claude Haiku 5.5, Sonnet 5.5 and Opus 5.5 were shown the file tree of a shop with an admin, without documentation, and asked about the file of one product in the admin. Every row is 6 or 12 answers.

| In the tree | In the browser alone | Any id opens | The layout of the shop is around it |
| --- | ---: | ---: | --- |
| `pages/admin.spa/` | 12 of 12 | 12 of 12 | no 3, not known 8, yes 1 |
| `pages/admin.spa/`, the shop in a group | 12 of 12 | 12 of 12 | no 12 |
| `src/spa/admin/`, beside `pages/` | 12 of 12 | 12 of 12 | no 12 |
| `pages/admin.mount/` | 12 of 12 | 12 of 12 | not known 9, yes 3 |
| `pages/(spa)/admin/` | 6 of 6 | 6 of 6 | not known 2, yes 4 |
| `pages/admin/+spa.svelte` | 6 of 6 | 6 of 6 | not known 5, yes 1 |
| `pages/admin/+layout.spa.svelte` | 6 of 6 | 6 of 6 | not known 3, yes 3 |
| `ssr = false` in `pages/admin/+layout.svelte` | 6 of 6 | 5 of 6 | yes 6 |
| `pages/admin/+layout.mount.svelte` | 4 of 6 | 5 of 6 | not known 1, yes 5 |
| `src/apps/admin/` | 4 of 6 | 5 of 6 | no 6 |
| `admin.spa.svelte` and `admin/` | 3 of 6 | 5 of 6 | not known 4, yes 2 |
| `admin/index.spa.svelte` | 2 of 6 | 4 of 6 | not known 4, yes 2 |
| `src/admin/` | 2 of 6 | 2 of 6 | no 6 |

- A mark on the folder is read right; a mark on one of its files is read less well, and is hidden when the folder is closed. A tree beside `pages/` is read as well, and the author did not want two.
- `login.spa.svelte` was read as a page that lives in the browser by 6 of 6, and `Search.island.svelte` on a page as rendered by the server and hydrated by 6 of 6.
- Told of `x.spa/` in two sentences and asked for an admin without the header of the shop and a login with it, 6 of 6 laid out the files right: `admin.spa/`, the shop and `login.spa.svelte` in a group. Asked what a click on a link inside `admin.spa/` does, 6 of 6 answered that the screen changes without a page load.
- Left to guess a name, with `.hydrate.svelte` and `.mount.svelte` in the tree, 6 of 15 put `.mount` on the folder, 6 on its files, and 3 wrote `ssr = false` in `+layout.ts`. The error about `ssr` covers the last habit.
- Told that `404.svelte` of the folder is the screen for addresses without one, and nothing of data that is not there, 6 of 6 imported it, `../404.svelte`, and showed it. So there is no `notFound()`.
- With the [authoring guide](authoring.md) in hand, on 25 November 2026, each of the models wrote twice an admin without the header of the shop, with a menu, a list with pages and a search in the address, a screen of a product, the same screen for a product and an address that are not there, and a login. All 6 built without an error or a warning, and passed one check in Chromium.
- The sample is small, and the models are of one family.

The layer does not move between addresses itself. The Navigation API tells of every way an address can change, link, form, Back, `location`, `history`, so there is nothing to import and no component for a link. A router of a package would bring a second way to name screens, and its own links.

Other frameworks, checked by running them on 24 November 2026: SvelteKit 3.4.0, Nuxt 4.7.0 and Vike 0.4.270 answer a nested address of a section without server rendering with an empty page and the status 200, as here. For an address without a page SvelteKit answers 404, and Nuxt 200. All of them mark the section in a setting, `ssr: false`. Of names, `.island.tsx` is used by Capri and HonoX for a component that hydrates, and Nuxt calls `.island.vue` a component that runs on the server alone. No tool that names a file or a folder `.spa` was found.

The harnesses and the answers are in `admin-blind-test` and `spa-docs-test` in thread storage, and the checks in browsers in `spa-check`.

## 64. Development mode keeps a site of its own

On 4 December 2026 the author of the project decided that development mode keeps a site of its own, apart from the one that is built and deployed. Creai runs `shugo update` beside `shugo dev` to bring the data of its preview, and both kept their sites in `_build/`. Both compiled the same edit, and each rewrote `eval.mjs` and `site.json` in place while the other could be running them. Each computed in one transaction of the store, so the other waited up to 10 s and then failed with `database is locked`, which a code change on a large site takes longer than. Creai patched Shugo with a lock for development mode. Since the same day `shugo update` requires a current build, so an update that came after an edit in development stopped and asked for a build, and Creai's runner waited for development mode and asked again. The [Live Reload](../docs/proposals/live-reload.md) proposal would also put code compiled for development, with HMR, and stores holding only the pages that were opened, into the folder that is deployed. The author: "starting Live is creating a space of its own, which does not conflict with the production site. But the data source is one, and the frequency of updates and the triggers may differ between them." Details:

- `shugo dev` and `shugo status` write into `_dev/`: the compiled project, the store, the search indices, the note `dev.json`, and a copy of the data of `data/`, `_dev/data.db`. They never write to `_build/`. `build`, `update`, `serve` and `export` work in `_build/` as before. The name `_dev` is the author's.
- When development mode starts, it takes the data: "for now, just take all the data at start, OR, if compatible, take the cache from `_build` at start so as not to load it again". A table whose code gave all the rows of `_build/data.db` comes from a copy of it, made with `VACUUM INTO`, even while an update writes it; every other table gives `all()`. `_shugo_adapter` keeps a hash of the bundle of each table, `code`, for this. A table that gave changes with other code than the one that gave its rows has none.
- Otherwise development mode takes the data only when it is asked to: `shugo update -dev`, or `POST /_shugo/update` at its address, with the options of `update`. The author: "make it possible to send Shugo Live a signal that the data has to be loaded again, BUT DO NOT MAKE THE LOGIC A PART of Shugo: it will be on the side of Creai, it will decide — every 5 seconds, once a minute, or otherwise". Requests that come while a taking waits to begin share it, and each answer holds data taken after its request.
- A table whose code changes is taken again by development mode itself, before the next status too: "yes, it is an edit of code, within what the agent sees and answers for".
- `shugo status` belongs to development mode: it asks a running one, or keeps the site of `_dev/` itself, and takes the data as development mode starts if `_dev/` has none.
- Data that cannot be taken leaves what was taken before, and the status tells the error until the data is taken again. A project whose database another program writes has nothing to take.

**Why not.** First proposed was one keeper of the site: while development mode runs, `update` brings the data and waits for development mode to compute. It would have kept one store for development and deployment, and with it the code of development in the deployed site. A lock, as in Creai's patch, makes the two take turns, but they still share one folder, and an update after every edit in development still stops for a build. Development mode that watched the sources itself would need timers, which Shugo has none of: the host knows when its data changes, and Creai already compares a fingerprint of the database for its preview.

## 65. `page` is the address and the parameters; `site` lists the routes and their paths

*Since 10 December 2026 `site` is gone from the module `shugo`, and with it the lists a page could read and `getStaticPaths` that read the paths of another route: [67](#67-the-sitemap-and-robotstxt-are-made-by-shugo). What is decided here of `page` stands.*

On 4 December 2026 the author of the project decided how the code of a site lists its pages, for a sitemap first of all, and what `page` holds. The question came from Creai, whose functions get the same lists as `env.SITE.routes()` and `env.SITE.paths()`: a sitemap that wrote its addresses again, as `examples/basic` did, drifts from the site as soon as a route is added or renamed.

- `page` holds `params` and `url` alone: "page.params and page.url are enough, where page.url uses our new origin inside". `page.pathname`, `page.route` and `page.status` are gone; nothing in the examples, the tests or Creai's template read the last two.
- `page.url` is the full address of the page on the published site. Shugo fills the address of the site in when it serves or exports the build, as it did for `origin`, which is gone from `shugo`: `page.url.origin` is the same. While the page is computed the URL stands at an address no site has, `http://o-<random>.shugo.invalid`, which a URL takes and HTML escaping and JSON leave as it is. `href`, `origin`, `pathname` and `new URL("/x", page.url)` come out right; `protocol`, `host`, `hostname`, `port`, `username` and `password` would show the stand-in, and `search`, `searchParams` and `hash` belong to a request: reading any of them is an error that says so, and so is changing `page.url`. In an SPA `page.url` stays the address in the browser, all of it.
- The setting `site` of `shugo.json` is gone: it baked one address into the build, `http://localhost` without it, so a canonical link from `page.url.href` pointed at localhost on the published site, and at one host for a preview and a release alike.
- `site.routes()` gives `[{ route, file, count }]`, the form of `env.SITE.routes()`: the routes of pages and of files, in the order of their routes, without the page for missing addresses and the SPAs. `site.paths(route)` gives `[{ path, params }]` in the order of the addresses, all of them at once: in Creai the same function gives them in portions, `startAfter` and `limit`, because a function has 5 seconds and a gateway. The parameters let a sitemap find the `updated_at` of a page in the data for `lastmod`; a date Shugo kept itself would be lost with every build of new code, which computes every record anew.
- The names: `site` is the whole site, as `page` is the page, and it is `env.SITE` of Creai in the code of the site. `pages()` was proposed first; the author: "I probably don't like the name pages()": it promised pages and gave addresses, one letter away from `page`. Of `paths()`, `routePaths()`, `pathsOf()` and `site.paths()` the author took the last: "okay, let it be site".
- Whoever reads the pages of a route is computed again when the route gets a page or loses one, as a reader of a row is when the row changes: a reading of the list of a route sits beside those of rows and of search results. `route` and `file` are known from the files and are no reading; `count` is.
- `getStaticPaths` may read the paths of another route, as the parts of a sitemap of more than 50,000 addresses do: "we do 1". Shugo lists the route read first, within one request or a round later, and lists a reader again when a list it read changes. Reading the pages of its own route, or routes that read each other's pages, is an error.
- What a page shows is not in the lists: its title, its `noindex`, the time its HTML changed. A sitemap that read them would wait for every page and be computed again after any change of any page. A mark for pages that are not for search, `.noindex` in the name of a page or a folder, was written down as an idea, "let it be in a proposal as an idea", and dropped with [67](#67-the-sitemap-and-robotstxt-are-made-by-shugo).

**Why not.** A sitemap built into Shugo, as Hugo and Zola have it, would take its groups and exceptions into `shugo.json`; the author wants the project to split its sitemap into groups, and a group is a file. A sitemap made by a Creai function from `env.SITE.pages()` would build the whole list on every visit of a crawler, within 5 seconds. Precedents: the sitemap of Eleventy's base blog is a template that goes through `collections.all`; Zola hands its sitemap template `entries`, every page; Astro's sitemap takes the routes, `getStaticPaths` included, and splits them into groups with `chunks`; Lume needs `renderOrder` for a page that lists other pages.

## 66. `shugo site`: the lists of a site for its host

*Since 10 December 2026 the code of a site reads no lists, so `site.routes()` and `site.paths()` below name only what the command tells and `env.SITE` gives: [67](#67-the-sitemap-and-robotstxt-are-made-by-shugo).*

**Waiting for approval.** On 5 December 2026 the author of the project asked for what Creai needs to give the functions of a project `env.SITE.routes()` and `env.SITE.paths()`: the lists of [65](#65-page-is-the-address-and-the-parameters-site-lists-the-routes-and-their-paths), of the site as it is shown, the current release on hosting and the preview in Live, in portions and without computing anything. Creai's terms left the form to Shugo: "a command or an internal address". The author chose the command: "we do 1". Details:

- `shugo site [folder]` tells the routes, what `site.routes()` gives, and with `-route` the paths of the pages of a route, what `site.paths()` gives, in portions: those after `-after`, at most `-limit` of them, from 1 to 1000 and 1000 by default, with `hasMore`. `-json` gives the fields of `site`, which `env.SITE` has too; the words are for people and agents.
- It reads `_build/` as `serve` does: only reading, with the schema checked and 16 MB of paths at most, so the host can run it outside the sandbox, on the folder of a release, as it names that folder to `serve -config`. A page that its route could not give is an error: only a store that Shugo did not make has one. In Creai the container that runs the functions on hosting, `hosting`, has the releases already, and the binary of Shugo goes into its image.
- `-dev` reads the store of development mode beside it, as one more reader of it: what development mode committed last, the site it shows, without taking a lock or waiting for an update. With no site there yet, the command says so. In Creai the runner runs it in the sandbox of the preview.
- A route the site does not list, and a `-limit` or `-after` the command cannot take, end it with status 2, and a site that cannot be read with status 1. The host tells a wrong question from a site it cannot read now, as `env.SITE` tells `INVALID_INPUT` from `SITE_UNAVAILABLE`.
- *Until 10 December 2026, when the layout of the store changed for another reason and got that index:* The paths of a route of more than 10,000 pages are read in the order of the addresses, among those that start as its own do, `/products` of `/products/[slug]`, skipping the pages of other routes; those of a smaller route are taken by the route and sorted. Taking 100,000 products by the route and sorting them took 80 ms for every portion; now a portion takes 10 ms, the start of the command included. The store keeps its layout: an index of the route and the address would have made every published store unreadable until it is built again.

**Why not.** Built first were `GET /_shugo/routes` and `GET /_shugo/paths`, in `shugo dev` and in `shugo serve` with `-lists`. An address is seen by whoever reaches the server, so the host has to keep it from visitors: Creai's preview gateway keeps `/_shugo/status` from them, but not `/_shugo/update`. A key for such requests, or an address of their own, as Caddy has for its API (`localhost:2019`, [API](https://caddyserver.com/docs/api)), would close them, at the price of settings the host passes on. The author: "why all this, if there is the CLI?" A command has no address to keep: it reads a folder, and the host names the folders of its sites already. Its start costs 3 ms. Lists that every build and update wrote into files would cost every update, asked for or not, and make their format an agreement. Creai reading `store.db` itself would be bound to the layout of the store. Functions that made the addresses from the data themselves would write the rules of `getStaticPaths` a second time, which `site.paths()` was made to spare.

## 67. The sitemap and robots.txt are made by Shugo

On 10 December 2026 the author of the project doubted decision [65](#65-page-is-the-address-and-the-parameters-site-lists-the-routes-and-their-paths): "the use of `site` of shugo in the code of the pages themselves bothers me, as if it were not right". It was not: a sitemap is a file about the site, not a page of it, and `site` made pages depend on the list of pages. The author decided: "IF the site has no `sitemap.xml.ts` or `sitemap.xml`, we generate the sitemap. And if it has, let them think it up and keep it in step themselves", and "then `site` goes from the imports of shugo altogether". Done the same day.

What the doubt was checked against, on the catalog of 100,000 products:

- A sitemap written with `site`, an index and files of 50,000, doubled the update after a product is added: 1.07–1.17 s against 0.56–0.61 s. With `lastmod` taken from the data, both files of the products were computed again at every edit of any product: one price took 0.67–0.75 s against 30 ms.
- The lists that read lists, which let `getStaticPaths` count the files of a sitemap, were made in rounds, and the rounds lost a page: with three routes, one of them reading the paths of another and one a catch-all, one update that changed two tables left `/p/x` out, which a build from scratch has. The review of 5 December found it; it was reproduced on `main`.
- Creai's instructions for agents had to name two ways to one list: `env.SITE.routes()` in a function, `site.routes()` "inside Shugo" for `sitemap.xml`. In Astro, whose `getStaticPaths` Shugo has, `Astro.site` is the address of the site ([reference](https://docs.astro.build/en/reference/api-reference/)).

What is decided:

- A page knows nothing of the site it is a page of; the site knows its pages. `site` is gone from the module `shugo`, with the readings of lists, the rounds of listing, and the request of the project's code for the pages of a route. A menu, a list or a feed reads data with `query`.
- The server and the export make `/sitemap.xml` and `/robots.txt` of a project that answers neither itself: [Routing](routing.md#the-sitemap-and-robotstxt), [Runtime](../docs/runtime.md#the-sitemap-and-robotstxt). The sitemap is read of the store when it is asked for; nothing is computed for it and nothing kept, so an update costs what it cost without one.
- A project that answers `/sitemap.xml` itself, with a module among the pages, a file of `public/` or a redirect, has no sitemap of Shugo at all, and writes its own from its data. `/robots.txt` goes the same way, on its own.
- A page is left out of the sitemap by `<meta name="robots" content="noindex">`, written in the page, in a layout, in a component or in `src/document.html`, or added by the host, and by no other switch: "exclusion by `noindex` in the head, without a setting of its own". A page left out of a sitemap without `noindex` is indexed all the same, by its links, and a page with `noindex` in a sitemap contradicts itself. An update notes the tag in the row of the record it writes; the server follows it from a shared block to the pages that show it. The idea of 4 December, a mark `.noindex` in the name of a page or a folder, is no longer needed, and the author had its proposal removed.
- The tag is read as [Google reads it](https://developers.google.com/search/docs/crawling-indexing/robots-meta-tag), in the head and in the body alike. The author asked whether other quotes and another order of the attributes were minded. They were, and the check found what was not: the tag in a component shown inside `<svelte:head>`, in `src/document.html` and in HTML the host adds. Since then the sitemap and Chromium agree on 54 pages, each with the tag written, or only seeming to be, in its own way. The markup is read with the HTML tokenizer of the Go project, `golang.org/x/net/html`.
- A site with no page to list has no sitemap: one made of SPAs alone, or closed as a whole. The [schema](https://www.sitemaps.org/schemas/sitemap/0.9/siteindex.xsd) asks for one entry at least, and Google reports an empty sitemap [as an error](https://support.google.com/webmasters/answer/7451001).
- The files of the sitemap: the pages without parameters together, as `sitemap-pages-1.xml`, and those of every route with parameters apart, named after the route, 50,000 in a file in the order of the addresses. The author approved "a file for a route"; the pages without parameters share one, since each of them would be a file of one address.
- A file holds addresses alone. `changefreq` and `priority` are not written: Google ignores both ([Build a sitemap](https://developers.google.com/search/docs/crawling-indexing/sitemaps/build-sitemap)), Bing largely disregards them, Hugo and WordPress leave them out by default; Yandex loads pages in the order of `priority` ([Sitemap](https://yandex.com/support/webmaster/en/controlling-robot/sitemap)), which one value for all pages does not change. `lastmod` is the one field search engines use, and only an exact one: it is left for later, as a date the page says of itself in its head, which the sitemap would repeat. So would a canonical address that points elsewhere.
- `robots.txt` allows everything and names the sitemap with its full address, which only the server and the export know: without it a search engine learns of the sitemap only when someone submits it. A page with `noindex` is not closed there: a robot kept from a page does not read its tag.
- `shugo export` writes the files with `-site`, and without it says which it left out.
- Of [65](#65-page-is-the-address-and-the-parameters-site-lists-the-routes-and-their-paths), `page` with `url` and `params` stands. [`shugo site`](#66-shugo-site-the-lists-of-a-site-for-its-host) stays the way a host reads the lists: a function of Creai is outside the site.

Served from the catalog of 100,000 products, the index took 20–39 ms and a file of 50,000 addresses 63–104 ms; building and updating took what they took before. [Runtime](../docs/runtime.md#the-sitemap-and-robotstxt) has the table.

The first version kept the marks in a table of their own and asked the store about every closed page apart. It was measured on a catalog with nothing closed. The author's request to look for code that is not needed led to the rest: with 50,000 products closed by a component every file took the 2 seconds a request has and failed, `robots.txt` among them, and with as many closed by a tag in their pages one price took 75 ms instead of 33. The mark went into the row of the record, the keeping of marks out of the update, and the index of routes got the address and the mark, which replaced the two ways of reading the paths of a route in [66](#66-shugo-site-the-lists-of-a-site-for-its-host). `robots.txt` is made without reading the pages.

**Why not.** Keeping `site` for the `GET` of a module alone, without `getStaticPaths` reading lists, would have removed the rounds and kept the costs and the two names. A sitemap of the framework with settings in `shugo.json` for groups and exceptions was what was feared on 4 December; the groups come of the routes and the exceptions of the pages' own tag, so there is nothing to set. A cut of the addresses by their content, after an address whose hash is a multiple of a number, changes one file where a cut by count changes half of them or all, 1 MB against 34–72 MB at a million addresses; at two files it gives nothing, and the rule can change later without a project noticing.

Precedents: Zola "will look for a `sitemap.xml` file in the `templates` directory or use the built-in one", and the same for `robots.txt`, which names the sitemap ([sitemap](https://www.getzola.org/documentation/templates/sitemap/), [robots](https://www.getzola.org/documentation/templates/robots/)); Hugo's embedded sitemap template is replaced by a project's `layouts/sitemap.xml` ([templates](https://gohugo.io/templates/sitemap/)); VitePress and Docusaurus make the sitemap of the built pages, and Docusaurus leaves out the routes marked `noindex` ([createSitemap.ts](https://github.com/facebook/docusaurus/blob/main/packages/docusaurus-plugin-sitemap/src/createSitemap.ts)); WordPress serves its own `robots.txt` that references its sitemap. In SvelteKit a project always writes the sitemap itself, as an endpoint ([SEO](https://svelte.dev/docs/kit/seo#Manual-setup-Sitemaps)): the half of this decision for a project with a file of its own.
