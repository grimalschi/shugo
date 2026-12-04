# Command line and development mode

## Decisions

- Development mode rebuilds after file changes and reloads open pages.
- A project source change reevaluates the site. True Live Reload is a separate [proposal](../docs/proposals/live-reload.md), as decided on November 21, 2026.
- CLI messages and the specification use English so agents and readers can search for the same terms. This was decided on November 21, 2026.
- The proposed `shugo init` command creates a sample project with `tsconfig.json`, editor types, and an authoring guide. It has been planned since November 21, 2026.
- Every `shugo build` calls `all()` on every adapter table in `data/` before compiling the site. `shugo update` requires a current, compatible build and never compiles the site. It can limit the sync with `-since` or `-table`. Shugo leaves update scheduling to callers. [Data from sources](data-loading.md#data-from-sources-data)
- The `shugo check` command checks types and component props. The November 22 decision used bundled tooling. The November 23 decision made `svelte-check` and TypeScript dependencies of the `shugo` npm package.
- The November 22 distribution plan covered GitHub releases, npm packages with platform binaries, and Homebrew. The November 23 decision standardized on an npm project dependency that ships with the module types. The packages are built locally. See [the Shugo npm package](#the-shugo-npm-package).
- One command, `shugo status`, tells editors, coding agents, and people how the site stands: what stops it and what is worth knowing. Flags add more to the same answer, starting with the list of pages. `shugo dev` gives the same answer at `/_shugo/status`. This was decided on November 23, 2026, so that an editor's page menu and error banner do not depend on the internals of a framework. See [Status](#status) and [decision 61](decisions.md#61-shugo-status-how-made).

## Implemented, pending approval

```text
shugo build  [directory]    sync all adapter tables, then compile and evaluate all pages
shugo update [directory]    sync the tables of data/ and reevaluate affected content in an existing build
shugo serve  [directory]    serve pages on request
shugo serve  -config FILE   serve multiple built sites over HTTP
shugo export [directory]    write site files, keeping later exports incremental
shugo dev    [directory]    update, serve, and rebuild when files change
shugo status [directory]    update, then report errors and warnings; list pages on request
```

The directory is the site project. It defaults to the current directory.

| Option | Behavior |
| --- | --- |
| `-json` | Print a JSON report for `build`, `update`, or `export`, or the status as JSON. |
| `-check` | With `update`, reevaluate everything and report which pages changed despite reading no changed rows. |
| `-since last` or `-since moment` | With `update`, call `since()` where supported, using the moment Shugo remembers for each table or the supplied moment in ISO 8601 or seconds of Unix time. By default, each selected table runs `all()`. |
| `-table names` | With `update`, sync only these tables of `data/`, by commas or by repeating the option. |
| `-allow-removal` | With `build` or `update`, let `all()` of a table remove more than ten rows and more than half its rows. |
| `-pages text` | With `status`, list page addresses and SPA screen patterns that contain the text. `-pages /` matches all of them. |
| `-runtime bun` or `-runtime node` | Choose the JavaScript runtime for Svelte and project code in `build`, `update`, `dev`, and `status`. The fallback order is the `runtime` setting in `shugo.json`, then Bun if installed, then Node. |
| `-addr address` | Set the listen address for `serve` and `dev`. The default is `localhost:4321`. |
| `-site origin` | Set the [publication origin](#publication-origin) in single-project `serve`, `dev`, or `export`. |
| `-sandbox` | With single-project `serve`, restrict the process to read-only access to the project using Linux Landlock. Startup fails if the policy cannot be applied. [Runtime in a sandbox](../docs/runtime-sandbox.md#landlock) |
| `-config file` | With `serve`, read the list of built sites to serve from a JSON file. |
| `-out directory` | Set the export directory. The default is `_build/dist`. |

A command reports options it cannot use as errors. See [decision 27](decisions.md#27-commands).

### Command behavior

| Command | Calls `data/` | Compiles the site | Evaluates | Output | Watches files |
| --- | --- | --- | --- | --- | --- |
| `build` | `all()` on every table | Yes | All pages | Store records | No |
| `update` | Yes, with optional table and time filters | Never | Affected pages and blocks | Store records | No |
| `serve` | No | No | No | Pages from the store | The site list when started with `-config` |
| `export` | No | No | No | Files | No |
| `dev` | No | On startup if needed and after source changes | Affected pages and blocks | Pages from the store | Yes, with browser reload |
| `status` | No | If the source manifest is missing, stale, or incompatible | Affected pages and blocks | The status | No; while `dev` runs, `dev` answers |

`dev` serves the site, watches for changes to project sources and data, and asks open browser tabs to reload. It can recompile after a source change. For an adapter-backed project, run `shugo build` to populate the database before using `dev` or `status`. The [Live Reload proposal](../docs/proposals/live-reload.md) describes computing pages on request and updating open pages in place.

### Publication origin

Set the origin when serving or exporting a build. The same build can supply absolute URLs for several domains. An origin consists of `http://` or `https://`, a hostname, and an optional port.

```sh
shugo serve -site https://shop.example.com ./shop
shugo export -site https://shop.example.com ./shop
```

Single-project `serve` and `dev` use their local HTTP listener address by default. `export` requires `-site` when the output contains publication URLs. An incremental export updates those URLs when the supplied origin changes. Use `-config` with an origin per site for multi-site serving. See [Writing absolute publication URLs](authoring.md#writing-absolute-publication-urls).

### Serving multiple sites

```sh
shugo serve -config ./serve.json
```

```json
{
  "sites": [
    { "folder": "./shop", "site": "http://shop.internal", "origin": "https://shop.example.com" },
    { "folder": "./journal", "site": "http://journal.example.net" }
  ]
}
```

Each folder must contain an existing build. Relative folders are resolved from the directory containing the configuration file. Use `-config` in place of the positional project folder. The `-sandbox` option requires single-project serving.

The server uses the hostname in the HTTP `Host` header to choose a site. Each hostname must be unique, and unknown hosts receive `404`. All sites share the listener set by `-addr`. For direct requests, the hostname resolves to the listener's machine. A reverse proxy can send the configured hostname in `Host`.

Set `origin` to the public address when it differs from the `site` used to route requests. Omit it to use `site` as the publication origin. Two hostnames can use the same build with different origins. Editing only `origin` updates publication URLs while the server runs.

Shugo watches the configuration file and applies a valid replacement in one step. If the file is unavailable or a new configuration is invalid, Shugo logs the error and keeps serving the previous sites. An empty `sites` array removes every site and leaves the listener running.

Shugo opens new releases independently at startup and on configuration changes. If a build cannot be opened, Shugo logs the hostname and folder and continues serving the other sites. The affected host keeps its previous release when one exists. A configured host without an active release returns `503`. To retry after repairing a build, save the configuration file again.

### Choosing a command

- Run `shugo build` for the first build and after changing project sources. Each run loads the full dataset for every adapter table, then compiles and evaluates the entire site. It uses the existing SQLite database for projects that manage their data without adapters.
- Run `shugo update` when site data changes after a successful build. It checks the build inputs, artifacts, and site store before syncing the tables. It reuses the compiled JavaScript to evaluate affected pages and blocks. `-check` or unavailable journal history can cause a full evaluation using that same build.
- Builds and updates for the same project share a lock and run one at a time.
- `shugo serve` sees each completed update on the next request.
- Run `shugo status` to learn whether the site is up to date and what stops it. Editors and agents read it with `-json`.

### Reports

This November 22, 2026 benchmark changed one product price in a shop with 100,000 products.

```text
$ shugo update
updated in 31 ms: 104202 pages, 100009 shared blocks
  computed 1 pages and 1 shared blocks, 9 blocks in all
  1 rows of the data have changed
  pages: 0 added, 1 changed, 0 removed
    changed: /products/product-5
  shared blocks: 0 added, 1 changed, 0 removed
    changed: src/components/ProductCard.svelte{"id":"p5"}
  the HTML differs on 7 pages: they show a shared block that has changed
```

One page record changed. Seven pages have different HTML because the product card is a shared block. The six other pages that display it keep their own records.

JSON includes the same counts and step durations in milliseconds.

```json
{
  "build": "7e2a9db7a114efe7bddf2f8b9ea84dbe",
  "rebuilt": false,
  "data": { "whole": false, "rows": 1, "routes": 0, "position": 5060 },
  "computed": { "pages": 1, "shared": 1 },
  "blocks": 9,
  "pages": { "total": 104202, "added": 0, "changed": 1, "removed": 0, "changedNames": ["/products/product-5"] },
  "shared": { "total": 100009, "added": 0, "changed": 1, "removed": 0, "changedNames": ["src/components/ProductCard.svelte{\"id\":\"p5\"}"] },
  "render": 7,
  "renderNames": ["/", "/categories/c5", "/products/product-5", "…"],
  "shadowed": 0,
  "time": { "open": 0.3, "data": 3.7, "list": 0.1, "compute": 24.0, "save": 0.2, "total": 28 }
}
```

- `data` reports changed rows, route lists reread, and the change log position processed. A true `whole` means Shugo reevaluated the whole site. During a data update, this can happen when the journal cannot identify individual changes.
- `render` counts the pages whose final HTML changed. It includes pages displaying a changed shared block. The corresponding names can be used to invalidate an upstream cache.
- Each name list is limited to one thousand entries.
- `rebuilt` means Shugo replaced records from a different build. `time.compile` records time spent compiling when the command compiled the project.
- Successful `build -json` and `update -json` reports include `sync` when adapter tables ran. It records the sync duration in milliseconds in `sync.time`, the method and row counts for each table in `sync.tables`, and any dropped tables in `sync.dropped`.
- `shadowed` counts dynamic addresses taken by pages with literal filenames.
- `warnings` lists what the evaluation warns about. Each warning has the fields of a [status](#status) warning.

### Errors

| Exit status | Meaning |
| --- | --- |
| `0` | The command succeeded. |
| `1` | The command failed, for example because a data source returned an error. |
| `2` | Shugo rejected the command line. |
| `3` | `shugo update` requires a current, compatible build. |

`shugo update` checks for a missing, stale, or incompatible build before running adapters. It writes the reason and a `shugo build` hint to standard error. The exit statuses also apply with `-json`.

```text
$ shugo update
error: the project has no compiled source manifest. Run `shugo build` for this project
```

Shugo reports project errors at the source location and includes the relevant line. Svelte compiler errors and warnings include Svelte's message and documentation link.

```text
error: src/pages/about.svelte:4:15: `</div>` attempted to close an element that was not open https://svelte.dev/e/element_invalid_closing_tag
     3 | <section>
     4 |   <p>words</p></div>
       |               ^
```

Warnings are printed on one line during compilation and the build continues.

```text
warning: src/pages/about.svelte:3:1: `<img>` element should have an alt attribute https://svelte.dev/e/a11y_missing_attribute
```

Shugo's own warnings have no link. One example is a feature that works only in the browser on a static page. See [Browser-only features](templates.md#browser-only-features).

```text
warning: src/pages/index.svelte:7:9: onclick does nothing on a static page: the page is rendered once, on the server, and Svelte leaves the handler out of its HTML; make the part that needs the browser an .island.svelte component
```

Evaluation errors name the page and point back to the project source.

```text
error: Cannot read properties of undefined (reading 'title')
  while computing the page /about (src/pages/about.svelte)
  at src/pages/about.svelte:5:21
     4 | const first = products[10]
     5 | const title = first.title.toUpperCase()
       |                     ^
```

Node reports the precise location. Bun sometimes reports a neighboring line because it transforms the code before running it.

### Status

`shugo status` brings the site up to date with the project files and the existing database. It recompiles when project sources change, then reports what stops the site and what is worth knowing, each at its place in a file. It exits with status 1 when there are errors.

```text
$ shugo status
error: undefined is not an object (evaluating 'product.seo.slug')
  while computing getStaticPaths of src/pages/products/[slug].svelte
  at src/pages/products/[slug].svelte:6:65
     5 |   export function getStaticPaths() {
     6 |     return products.map((product) => ({ params: { slug: product.seo.slug } }))
       |                                                                 ^
```

With `-json`, the same answer is an object. An error or a warning has `file`, `line`, `column`, and `message` when Shugo knows them. An error in project code also has `while`, which names what was being computed, and `stack`, the places in project files the failure went through, innermost first. Other commands print errors the same way.

```json
{
  "errors": [
    {
      "file": "src/pages/products/[slug].svelte",
      "line": 6,
      "column": 65,
      "message": "undefined is not an object (evaluating 'product.seo.slug')",
      "while": "getStaticPaths of src/pages/products/[slug].svelte",
      "stack": [{ "file": "src/pages/products/[slug].svelte", "line": 6, "column": 65 }]
    }
  ],
  "warnings": []
}
```

Without errors, the command prints `ok` and the warnings. The warnings come from the compiler for the current files and from the latest evaluation of the whole site, such as the check of [shared components](components.md#shared-components).

`-pages text` adds the pages whose address contains the text. For each route, the answer gives its file, the number of matching pages, and up to 100 of their addresses in order. `-pages /` covers every page. On a site with 100,000 products, a narrower text finds the rest.

```text
$ shugo status -pages /
ok
pages: 8 in 6 routes
  /                 src/pages/index.svelte
  /404              src/pages/404.svelte
  /about            src/pages/about.svelte
  /products/[slug]  src/pages/products/[slug].svelte, 3 pages
    /products/cup
    /products/jug
    /products/tray
  /robots.txt       src/pages/robots.txt.ts
  /sitemap.xml      src/pages/sitemap.xml.ts
```

With `-json`, `-pages /products/` gives the products alone.

```json
{
  "errors": [],
  "warnings": [],
  "pages": [
    {
      "route": "/products/[slug]",
      "file": "src/pages/products/[slug].svelte",
      "count": 3,
      "paths": ["/products/cup", "/products/jug", "/products/tray"]
    }
  ]
}
```

The answer describes the files and the data as they are when the status is requested. Nothing in it comes from an earlier state. While an error stops the site from being updated, the answer has no `pages`, because the store still holds the earlier site.

An error in the project's files or data is given again without a new update until a file or the data changes. Any other failure, such as a JavaScript runtime that ended or a store that another command holds, is retried at the next request.

While `shugo dev` runs for the project, `shugo status` asks it instead of updating the site itself. `shugo dev` gives the same answer at `/_shugo/status`, where `?pages=text` stands for `-pages text`. Before it answers, it brings the site up to date with the files and the data as they are at that moment, so a file written just before the request is included even if the watcher has not reported it yet. Sources outside the project folder count too, such as a package linked from elsewhere, which the watcher does not see. A data database put in place of the old one, as when it is restored from a copy, counts as changed data.

After a code change, `shugo dev` evaluates the whole site, and the answer waits for that evaluation: about 15 seconds for 100,000 products. The [Live Reload proposal](../docs/proposals/live-reload.md) computes each page on request. With it, the list of pages would need only compilation and `getStaticPaths`.

#### SPA screens

With `-pages TEXT`, status also lists SPA screens whose route patterns contain `TEXT`, using a case-sensitive match. Run `shugo status -json -pages /` to read all screen patterns and their asset prefixes. The JSON field `spaScreens` is present when screens match and lists them in route order. The development status endpoint uses the same fields.

```json
{
  "spaScreens": [
    {
      "file": "src/pages/admin.spa/products/[id].svelte",
      "route": "/admin/products/[id]",
      "spa": "/admin",
      "assetsPrefix": "/_assets/spa/admin/"
    }
  ]
}
```

Use `spa` for the base route and `assetsPrefix` for the [asset URL prefix](spas.md#asset-urls). The screen `route` keeps parameter names as written.

### Development mode

`shugo dev` watches the project, skipping `node_modules`, hidden files, and `_build` apart from the data database. Source changes recompile and reevaluate the site. Database changes reevaluate the readers of changed rows. Other file changes reload open pages without reevaluation. See the [Live Reload proposal](../docs/proposals/live-reload.md) for potential improvements.

`shugo dev` answers at `/_shugo/status` with the [status](#status) of the site. While it runs, it keeps its address and the project folder in `_build/dev.json` for `shugo status`, and it removes the file when it stops. It listens from the start, but every request waits until the first update ends, so a page never comes from the state the store held before. On an interrupt or `SIGTERM`, it stops without waiting for an update in progress.

### The Shugo npm package

Shugo is installed as a project dependency, like Vite or SvelteKit. After publication, install and run it using the package manager.

```sh
bun add shugo                  # or npm install shugo
bunx shugo build               # or npx shugo build
```

The `shugo` package provides the CLI, module types, and TypeScript configuration. It depends on Svelte 5.59.1, `svelte-check` 4.7.8, and TypeScript 5.9.3. Packages such as `@shugo/linux-x64` and `@shugo/darwin-arm64` carry the platform executables. The package manager installs the suitable one, and the CLI forwards arguments to it.

A project's `tsconfig.json` can extend the package configuration.

```json
{ "extends": "shugo/tsconfig.json" }
```

The configuration maps `@/` to `src/` and checks `src/` using the same conventions as the build. It excludes `_build/` and `node_modules/`. The package supplies `shugo` types, and its pinned Svelte dependency supplies types for `svelte`, `svelte/store`, and runes. The CLI passes the dependency paths to the executable through `SHUGO_SVELTE` and `SHUGO_SVELTE_CHECK`. Tests on November 23, 2026 checked TypeScript 5.9 and 7.0 and `svelte-check` against valid and invalid uses of `query`, `page`, and `svelte/store`.

See [npm packages](../npm/README.md) for packaging and publication.

## Open questions

- Publishing requires an npm organization for the `@shugo` scope and a project license in place of `UNLICENSED`.
