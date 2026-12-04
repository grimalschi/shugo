# Live Reload: Development Mode

How `shugo dev` is to show an edit in the browser: what it compiles again, what it computes, and what an open page does with the change. None of it is in Shugo yet. On November 26, 2026, a prototype of warm compilation, in-place updates, and HMR ran in `shugo dev` on `examples/spa` and passed eleven edits in a browser ([Prototype](#prototype)).

The model in one sentence: development mode keeps its work warm and redoes only what an edit touches, and an open page takes the change in place, without a reload.

| An edit of | Development mode | An open page |
| --- | --- | --- |
| A page, a layout, a static component, or a module they import | compiles that file, bundles `eval.mjs` again, and computes the open pages | changes in place what differs; a page whose HTML stayed the same is left alone |
| Styles alone: a `.css` file, or `<style>` when Svelte's code for the template stays the same | builds the stylesheet | takes the new stylesheet without a reload |
| A component or a module of an island | compiles that file when the page asks for it | Svelte swaps the component in place (HMR), and the island's other components keep their state |
| A component or a module of an SPA | compiles that file when the page asks for it | Svelte swaps the component in place (HMR) |
| The props a page gives an island | computes the open pages | the island is created anew with its new props |
| Data | computes the open pages that read the changed rows | changes in place what differs |
| `src/document.html` or a file of `public/` | reads the document again, or nothing | reloads |
| `shugo.json`, `package.json`, or a lockfile | compiles the whole project, as now | reloads |
| Anything, with a mistake | prints the mistake | shows it over the page |

| Part | State |
| --- | --- |
| [Pages on request](#pages-on-request) | decided on November 22, 2026 |
| [Styles without a reload](#styles-alone) | decided on November 22, 2026 |
| [In-place updates](#in-place-updates) and the island rule | decided on November 26, 2026; passed in the prototype |
| [Warm compilation](#warm-compilation) | in the proposal since November 26, 2026; measured in the prototype; the design waits for approval |
| [HMR for SPAs](#hmr-for-islands-and-spas) | in the proposal since November 26, 2026; passed in the prototype; the design waits for approval |
| [HMR inside islands](#hmr-inside-islands) | decided on November 26, 2026, with two measures against bugs of Svelte 5.59.1; passed in the prototype; Shugo's fix of Svelte is to be removed sooner or later |
| [Mistakes over the page](#mistakes-over-the-page) | waits for a decision |
| A site of its own in `_dev/`, with its own data | decided and done on December 4, 2026: [decision 64](../../spec/decisions.md#64-development-mode-keeps-a-site-of-its-own) |

## Decisions

- **November 21, 2026.** Development mode is needed: it compiles again when files change and refreshes the page in the browser ([Command line](../../spec/cli.md)). A change of the project's code computes the whole site anew, and it should. Live reload for development is made apart, in this proposal. The words of the author of the project.
- **November 22, 2026.** Development mode computes a page when it is asked for, as SvelteKit and Astro do, not the whole site. A mistake in a page nobody opened is found by `shugo build`.
- **November 22, 2026.** Editing `<style>` of a template changes the styles without reloading the page when the code Svelte makes of the template stays the same. Otherwise it is a change of the code.
- **November 26, 2026.** The author of the project asked whether Vite could make rebuilds instant and give HMR. After the measurements in [Like now](#like-now) and the answer in [Why not Vite](#why-not-vite), the author decided to rewrite this proposal around four parts: warm compilation, pages on request, HMR for islands and SPAs, and in-place updates of static pages. Decided with it:
  - An open static page is updated in place, not reloaded: it takes its new HTML from the server and changes only what differs.
  - An island whose code and props are the same is left as it lives. Otherwise it is created anew.

  *Found the same day by the prototype: Svelte 5.59.1 has two bugs of HMR in hydrated components, and islands are hydrated. With two measures of development mode, HMR works inside islands as it does in SPAs; without them an island is created anew, by the rule above.*
- **November 26, 2026.** HMR inside islands, with both measures: in development mode the server's code of islands is compiled with `hmr` too, and the runtime of Svelte that development mode serves has Shugo's fix of `dev/hmr.js`. Where they cannot work, an island is created anew, by the island rule. The author of the project accepted it the same day. [HMR inside islands](#hmr-inside-islands)
- **November 26, 2026.** Shugo's fix of Svelte for HMR inside islands is temporary: it has to be removed sooner or later. The words of the author of the project. How: [The fix of Svelte is temporary](#the-fix-of-svelte-is-temporary).
- **December 4, 2026.** Development mode keeps a site of its own in `_dev/`, with its own copy of the data, and never writes to `_build/`: code compiled for development, with HMR, and a store holding only the pages that were opened stay out of the site that is deployed. It takes the data when it starts, a copy of `_build/data.db` where the code of a table is the same, again for a table whose code changes, and otherwise when `shugo update -dev` asks it to: when to ask is the host's to decide. Done the same day: [Data of development mode](../../spec/cli.md#data-of-development-mode), [decision 64](../../spec/decisions.md#64-development-mode-keeps-a-site-of-its-own).

## Like now

`shugo dev` is `shugo update`, a server, and a watcher together:

1. It watches every file of the project but `_build/`, `_dev/`, `node_modules/`, and hidden ones. After a change it waits 80 ms, since editors write a file in several steps.
2. It does what `shugo update` does. A change of the code compiles the whole project and computes every page. A change of the data computes what read the changed rows. A change of other files, such as those of `public/`, computes nothing.
3. Every page gets a short script after `%shugo.body%`. It listens on `/_shugo/live` with `EventSource` and calls `location.reload()` at the server's word.
4. After every successful update, every open page reloads.
5. A mistake does not stop development. It is printed in the terminal, and the server shows the last good site until the next change. Since November 23, 2026, editors and agents read the mistake at its place from `shugo status` and `/_shugo/status` ([Status](../../spec/cli.md#status)).

Measured on November 26, 2026, on `examples/spa` with 5 pages and Bun 1.4.4: any edit, of a page, a component, an island, a screen of an SPA, or a stylesheet, reached the reload in about 580 ms.

| Step | Time |
| --- | ---: |
| The wait after the save | 80 ms |
| Starting the Svelte compiler | 75 ms |
| 17 compilations by a compiler whose JIT is still cold | 265 ms |
| Four builds of esbuild | 150 ms |
| Computing the pages | 20 ms |

A warm compiler takes about 1 ms for a file, and up to 5 ms for one file in twenty. The time goes to starting cold and redoing everything after every edit. On the shop of 100,000 products, computing every page after a change of the code adds about 15 s, while one page is being looked at.

What is missing:

- **Everything is compiled from nothing** after every edit: the compiler starts again, and every file is compiled again.
- **The whole site is computed** after a change of the code. The page in the browser reloads only when all pages are computed.
- **Every open page reloads**, changed or not. A reload loses what was typed and the state of islands, and the scroll when the page changes its height or loads slowly.
- **Styles alone reload the page**, and the whole site is computed first: the stylesheet is part of the compiled project, and a change of it counts as a change of the code.
- **A mistake is seen only in the terminal and in the status.** The browser keeps the old page, and it is easy to miss that the edit did not arrive.

## Why not Vite

Vite is fast because it keeps its work in memory and transforms only the file that changed. In development it serves source files to the browser one by one, and its HMR replaces a changed module in the running page ([Why Vite](https://vite.dev/guide/why)). The same ideas, applied to Shugo's own compilation, make this proposal. Vite itself fits Shugo badly:

- **HMR swaps components that run in the browser.** A static component of Shugo ran on the server, and the browser has only its HTML: there is nothing to swap. SvelteKit, built on Vite, says the same of a page without JavaScript: with `csr = false`, "Hot Module Replacement (HMR) will be disabled" ([page options](https://svelte.dev/docs/kit/page-options#csr), SvelteKit 3.4). Static pages get [in-place updates](#in-place-updates) instead.
- **Vite would take the place of Shugo's compilation.** That is about 3,400 lines in `internal/compile`: shared blocks, the graph of what each page depends on, compiling only the package components the output uses, and the programs of islands for Go. Either development and the build would bundle differently, or the build would be rewritten on Vite. The evaluation, the store, and the Go server have no counterpart in Vite and would stay.
- **A large dependency**, Vite with Rolldown and the Svelte plugin, for what development mode can do itself.

The one part of Vite that Shugo needs is its protocol of HMR in the browser, `import.meta.hot`, which Svelte's compiler expects. Shugo gives it itself, and the prototype did so in 35 lines: [HMR](#hmr-for-islands-and-spas).

## Proposal

### Warm compilation

*In the proposal since November 26, 2026; measured in the prototype; the design waits for approval.*

- The Svelte compilers start with development mode and live as long as it does. Shugo keeps every answer of theirs by its request, the content of the file included, so an edit compiles that file alone.
- A bundle of islands or of SPAs is kept while the files it took in, and the files that take it in, stay the same. Even with every file compiled already, such a build cost esbuild 55–125 ms in the prototype, against 31–35 ms for `eval.mjs`, which is bundled again after every change of the code. The browser code of islands and SPAs itself is not bundled in development mode: see [HMR](#hmr-for-islands-and-spas).
- After a change of the code, a new JavaScript process takes the new `eval.mjs`: 20–24 ms on Bun, 80–90 ms on Node ([Change tracking](../change-tracking.md)).
- A change of `shugo.json`, `package.json`, or a lockfile compiles the whole project, as now.

Measured in the prototype on `examples/spa`: after an edit of a page, a rebuild took 107–128 ms, against 504–505 ms without warm compilation; after the other edits of the test, 79–196 ms. The Svelte compiler took 12–15 ms of it, against about 340 ms with its start. From the save to the change on screen, a static edit took 170–270 ms, against 580 ms now. What remains is the wait of 80 ms after the save, bundling `eval.mjs`, starting the process, and reading the kept bundles' files to see that they are the same.

### Pages on request

*Decided on November 22, 2026.*

- `shugo dev` compiles the project and keeps a JavaScript process running. It does not compute the whole site.
- A requested page is computed with the current code and the current data and sent. Its record, with what it read, stays in the store of development mode.
- The next request for the page is answered from the store if neither the code nor the rows the page read have changed since. Otherwise the page is computed again. No page is stale: it is either checked or computed anew.
- Whether there is a page at an address is told by `getStaticPaths` of its route. It is computed when an address of the route is first asked for, and kept the same way until what it read changes.
- The cost is small: in a running process a record takes tens of microseconds. On November 21, 2026, the first build computed 204,000 page records and shared blocks in 9.1 s, about 45 µs each, and rendering by Svelte, since November 22, kept the first build at 14.6 s against 14.5 s. What costs is starting the process, 20–24 ms on Bun, once per change of the code.
- A mistake in a page nobody opened is not shown by development mode. `shugo build` finds it before the site is deployed.
- `shugo status` gets its list of pages after compilation and `getStaticPaths` alone, not after the whole site, which takes 15 s for 100,000 products today ([61](../../spec/decisions.md#61-shugo-status-how-made)). What it tells of errors is an [open question](#open-questions).

The prototype did not compute pages on request: on `examples/spa`, computing all five pages took about 20 ms.

### Open pages

- The page script names its address when it connects: `/_shugo/live?path=/products/jug`. Development mode knows which pages are open.
- After an edit, or after a change of the data such as `shugo update` in another terminal, development mode computes the open pages again and compares each with what it was. Only the tabs whose page changed are told. An edit of a component that the open page does not show touches nothing.

### In-place updates

*Decided on November 26, 2026; passed in the [prototype](#prototype).*

- Told that its page changed, the page takes its new HTML from the server and changes only the nodes that differ. It does so with [idiomorph](https://github.com/bigskysoftware/idiomorph) 0.8, under the 0BSD license and 3.8 KB in gzip, which only the pages of development mode get. The scroll, the focus, and what was typed stay. In the prototype the browser spent 1–4 ms on taking the HTML and under 4 ms on changing the page.
- **The island rule.** An island whose code and props are the same is left as it lives. Its HTML from the server is not compared with the page, since the island has changed it in the browser. An island whose props changed is created anew with them, and its state starts again. A change of its code is taken by [HMR](#hmr-inside-islands): the changed components are created anew, and the island's other components keep their state. Where HMR cannot work, as with a new Svelte that the fix does not fit, the island is created anew for a change of its code too. Either way the modules it imports that did not change keep their state: in the prototype a store in a `.svelte.js` file kept its count through edits of the components around it.
- The place of an SPA is left alone too: the SPA renders it in the browser, and the server's HTML has it empty.
- A form field whose HTML is the same keeps what was typed in it.
- The title is taken from the new HTML. A new stylesheet is added, and the old one is removed once the new one has loaded, so the page does not flash.
- The update neither runs nor removes scripts. The page script loads the code of an island that the update adds.

Others do the same. Hotwire Spark, the live reload of Rails, on a change of HTML "fetches the new document body and updates the current body with morphing", with idiomorph ([How it works](https://github.com/hotwired/spark#how-it-works), version 0.1.13, with import maps). The development server of Eleventy updates a page in place by default, with morphdom in version 2.1.2 and with idiomorph in 3.0.0-alpha.17. In 3.0.0-alpha.17 it also tells `changed: false` when a rebuild did not touch the page, and keeps what the page's scripts changed ([Client API](https://github.com/11ty/eleventy-dev-server#client-api)).

Set aside:

- **Hydrating whole pages in development**, as SvelteKit advises for HMR with `export const csr = dev`. Development mode would then differ from the build: an `onclick` in a static component would work in development and not after the build, the very thing the build warns of ([60](../../spec/decisions.md#60-warnings-of-what-works-only-in-a-browser)).
- **Sending only the shared blocks that changed.** The whole page is compared in a few milliseconds.
- **Swapping modules inside the JavaScript process**, as Vite does for server rendering. A new process costs 20–24 ms on Bun.

### Styles alone

*Decided on November 22, 2026.*

All styles of the site are in one file with a hash in its name. The framework puts its link into `<head>` of every page as it assembles the page's HTML, and the records of the pages know nothing of the file. A change of styles alone therefore needs no page computed: open pages get the word `css` with the new address and replace the `<link>`, as Vite does. The documents of SPAs, which have stylesheets of their own, replace theirs the same way.

Today a change of a `.css` file changes the ID of the build, and everything is computed anew, because the link to the styles is part of the site skeleton. The link has to be counted apart from the ID of the build.

An edit of `<style>` in a template may change its HTML too. Svelte puts the `svelte-…` class only on the elements that a selector of the component chooses: a new selector adds the class to the markup, and a removed one takes it away. The name of the class is a hash of the file's path and does not depend on the styles. So it is easy to tell: the template is compiled again, and if the code Svelte makes is the same, only the styles changed. Otherwise it is a change of the code, and the open pages are computed again and updated in place. Checked on Svelte 5.59.1 on November 22, 2026: another color in `h1 { … }` gives the same code, and a new selector `p { … }` puts the class on `<p>`.

In the prototype, a change of a `.css` file still computed the pages, and the in-place update took the new stylesheet: 170 ms from the save, the page and its islands as they were.

### HMR for islands and SPAs

*In the proposal since November 26, 2026; passed in the prototype; the design waits for approval.*

Svelte 5.59.1 does HMR itself. Compiled with `hmr: true`, a component gets a few lines that, under `import.meta.hot`, wrap it and accept its next version, and Svelte's runtime swaps the component in place ([hmr.js](https://github.com/sveltejs/svelte/blob/svelte%405.59.1/packages/svelte/src/internal/client/dev/hmr.js)). From the bundler it needs only `import.meta.hot.accept` and the next version of the file in the browser. Shugo's page script gives both.

**SPAs** take HMR as Svelte gives it. In the prototype, an edit of a screen showed in 109 ms, of a `.ts` module that the screen imports in 94 ms, and of the SPA's layout in 149 ms, without a reload. What stays and what is lost:

- The page stays, with the other components, the scroll, what was typed, the address of the SPA, and the state its unchanged modules keep. A note typed into the layout stayed while the screen was swapped.
- The changed component is created anew with the same props, and its own `$state` starts again: the same note was lost when the layout itself was edited. Vite does the same with Svelte 5: "Preservation of local component state after JS updates is disabled to avoid unpredictable and error-prone behavior" ([vite-plugin-svelte FAQ](https://github.com/sveltejs/vite-plugin-svelte/blob/main/docs/faq.md#why-is-component-state-reset-on-hmr-update), version 7.3).
- A changed file that does not accept its next version itself, such as a `.ts` or a `.svelte.js` module, is taken again by the components that import it, and those are created anew. Its own state starts again. Where no component takes it, the page loads again.

How the next version comes:

- In development mode, the browser code of islands and SPAs is served file by file, as Vite serves it. Every file of the project is a module of its own, compiled when the browser asks for it. Svelte's browser modules are bundled once, so that every module takes the same runtime; the framework's own modules of SPAs are served one by one, as the project's are. A changed file is served again under a new address, and what had it takes the new version. `shugo build` bundles as it does now.
- Why not bundles: esbuild joins modules into chunks and leaves no table of modules in the browser. The island of the prototype's project builds into one file of 56 KB, with its two components, the store, and Svelte's runtime. Loading it again would bring a second runtime of Svelte and a new, empty store. Vite serves files one by one in development for this reason too, and explores bundling in development only now that Rolldown has HMR ("Full bundle mode" in [Why Vite](https://vite.dev/guide/why)).
- The cost: this is the one place where development mode runs code otherwise than the build does. The build checks its bundles as it does now.
- The HTML of an island on the server changes with its code. The open page is computed again, and the in-place update leaves the island alone, since its props are the same.
- After an edit, islands bound to a request get new programs for Go, as now.

#### HMR inside islands

*Decided on November 26, 2026, with both measures; passed in the prototype.*

Islands are hydrated, and SPAs are mounted. Svelte 5.59.1 has two bugs of HMR in hydrated components, which the prototype found and which were then reproduced without Shugo, with Svelte's compiler, `render`, `hydrate`, and calls of HMR:

1. **A component compiled with `hmr` that stands alone does not hydrate**: alone in its parent, or alone in `{#if}`. With `hmr`, the browser's code waits for comments around such a component that the server's code, compiled without `hmr`, does not write. It is [sveltejs/svelte#19094](https://github.com/sveltejs/svelte/issues/19094), open since October 25, 2026; its triage found that the comments match when the server's code is compiled with `hmr` too.
2. **Swapping a parent after the child it starts with leaves the parent's old markup** beside the new one. The parent's DOM still begins at the child's removed node, since Svelte's HMR moves the bounds of its own block alone. No issue of Svelte told of it on November 26, 2026.

Two measures of development mode, against one bug each:

- **The server's code of islands is compiled with `hmr` too**, so the server writes the comments that the browser's code waits for. Hydration then checks the island's HTML as it does in the build, with a few more comments.
- **Shugo's patch of 12 lines to `dev/hmr.js`** of Svelte 5.59.1, in the runtime that development mode serves: when a component is swapped, the effects around it whose DOM began or ended at its old nodes begin or end at the new ones. The patch is made for the file of the pinned version.

| A child component, then its parent, swapped | Hydrated, as is | The server's code with `hmr` | With it and the patch | Mounted |
| --- | --- | --- | --- | --- |
| The child is the parent's first node | old markup stays | old markup stays | right | right |
| The child is all the parent shows | does not hydrate | old markup stays | right | right |
| The child is all `{#if}` shows | does not hydrate | right | right | right |
| Three levels, each the first node of the one above | old markup stays | old markup stays | right | right |
| The child is the parent's last node | right | right | right | right |
| The child is the first node of every item of `{#each}` | right | right | right | right |

The patch alone mends the first and the fourth rows; the second and the third still do not hydrate. In the prototype, with both measures, the child of an island was swapped in 104 ms while its parent kept its count, the root after it left one copy of the island, and an island that is one component hydrated and took both of its edits.

##### The fix of Svelte is temporary

It has to be removed sooner or later: the words of the author of the project, November 26, 2026. The patch is made for one file of one version of Svelte, and while it stays, development mode runs a Svelte of its own. How it goes away:

- With every upgrade of Svelte, the six shapes of the table run against the new version without the patch. Once Svelte passes them alone, the patch is removed.
- A version whose `dev/hmr.js` differs from the file the patch is made for gets no patch: development mode says so and creates islands anew until the patch is removed or made for the new file.
- The fix can go to Svelte as well, which brings that day nearer.
- Compiling the server's code of islands with `hmr` is removed the same way once [sveltejs/svelte#19094](https://github.com/sveltejs/svelte/issues/19094) is closed.

Where the measures cannot work, an island is created anew on every change of its code, as the island rule has it. That passed too, in the first run of the prototype: 116–133 ms from the save, and the store that did not change kept its count.

### Mistakes over the page

*Waits for a decision.*

A mistake of compilation or of computation is shown over the open page, with the same text as in the terminal: the place in the file and the lines of code around it. Once it is fixed, the message goes, and the page is updated in place. Vite and SvelteKit do so. A page opened while the project is broken shows the message too, not quietly an old version.

### When a page still reloads

A page reloads when the change lies outside its `<body>` or outside what an update can carry: `src/document.html` changed, a `<script>` outside the islands changed, the page answered with an error or no longer exists, a file of `public/` changed, `shugo.json` or a package changed, or a changed module of an SPA reaches no component. Before the reload, the page script keeps the scroll in `sessionStorage` and restores it after the load. What was typed is not kept.

## Prototype

On November 26, 2026, the proposal was tried in `shugo dev` itself, apart from the repository. `SHUGO_WARM=1` kept the compilers, their answers, and the bundles of islands and SPAs. `SHUGO_HMR=1` served the browser code of islands and SPAs file by file, gave pages the script of in-place updates and HMR, and took both measures for HMR inside islands. It did not compute pages on request, did not tell only the tabs whose page changed, did not swap styles without computing the pages, and showed mistakes only in the terminal.

The project was `examples/spa` with an island made of a root, a child component, and a store in a `.svelte.js` file, a second island that shows one component and nothing else, a text field, and a tall page. A script drove headless Chromium over the DevTools protocol. Before the edits on the shop's page, the island's button was pressed twice, text was typed into the field, and the page was scrolled 1,500 px down. Every edit loaded no document, and what was seen did not move on the screen: when content above the view grew, the browser moved the scroll itself.

| Edit | From the save | What stayed |
| --- | ---: | --- |
| The island's child component | 104 ms | the count of its parent, the store, the field |
| The island's root, after its child | 138 ms | one copy of the island; the store, the field |
| The island's store | 92 ms | the root taken again, with a new store; the field |
| The child of the island that is one component | 107 ms | the other island, the field |
| That island's root, after its child | 102 ms | one copy of the island; the other island, the field |
| `<h1>` of the page | 197 ms | both islands with their state, the field |
| The markup of the static component `Price.svelte` | 278 ms | both islands with their state, the field |
| `shop.css` | 198 ms | both islands with their state, the field |
| A screen of the SPA | 110 ms | the address, the note typed into the layout |
| A `.ts` module the screen imports | 98 ms | the address, the note |
| The layout of the SPA | 166 ms | the address and the screen; the note was lost, as expected |

The console showed no errors.

Found on the way:

- **Two bugs of Svelte's HMR in hydrated components**, as told in [HMR inside islands](#hmr-inside-islands). The first run swapped the components of islands by HMR without the measures, and after the child was edited, the next edit of the root left two copies of the island.
- **A test of the scroll looks at what is seen, not at `scrollY`.** When content above the view grows, the browser moves `scrollY` itself, so that what is seen stays where it was.
- **The place of an SPA has to be left alone** by the in-place update. Its HTML from the server is empty, and the update would take away what the SPA rendered.
- **The entry of an island** hydrates every island of its module when it runs. Loaded again for an island that the update added, it would hydrate the others a second time, so it skips islands already hydrated.
- **idiomorph is given the new body for the old body**, with `morphStyle: "outerHTML"`. Given the new `<body>` as the content of the old one, it put a second `<body>` inside the first.
- **The renderer takes islands only from `/_assets/`**, a guard of `shugo serve` for records it does not trust. Development mode serves islands elsewhere and has to tell the renderer so.

## Beyond the box

- Keeping the own state of a changed component: Svelte 5 does not keep it, and neither does Vite.
- Live reload in `shugo serve`, which is a server for visitors.

## Open questions

- A mistake: over the last good page, or a page of its own in its place.
- The wait after a save, 80 ms now: how short editors allow it to be.
- `shugo status` in development mode, with pages on request: whether its errors are those of compilation, of the lists of pages, and of the pages computed so far, or whether it computes every page for them, as it does now.
