# Command line and development mode

## Decisions

- Development mode rebuilds after file changes and reloads open pages.
- A project source change reevaluates the site. True Live Reload is a separate [proposal](../docs/proposals/live-reload.md), as decided on November 21, 2026.
- CLI messages and the specification use English so agents and readers can search for the same terms. This was decided on November 21, 2026.
- The proposed `shugo init` command creates a sample project with `tsconfig.json`, editor types, and an authoring guide. It has been planned since November 21, 2026.
- Every `shugo build` calls `all()` on every adapter table in `data/` before compiling the site. `shugo update` requires a current, compatible build and never compiles the site. It can limit the sync with `-since` or `-table`. Shugo leaves update scheduling to callers. Development mode takes a copy of the data of its own: see the decision of December 4 below. [Data from sources](data-loading.md#data-from-sources-data)
- The `shugo check` command checks types and component props. The November 22 decision used bundled tooling. The November 23 decision made `svelte-check` and TypeScript dependencies of the `shugo` npm package.
- The November 22 distribution plan covered GitHub releases, npm packages with platform binaries, and Homebrew. The November 23 decision standardized on an npm project dependency that ships with the module types. The packages are built locally. See [the Shugo npm package](#the-shugo-npm-package).
- One command, `shugo status`, tells editors, coding agents, and people how the site stands: what stops it and what is worth knowing. Flags add more to the same answer, starting with the list of pages. `shugo dev` gives the same answer at `/_shugo/status`. This was decided on November 23, 2026, so that an editor's page menu and error banner do not depend on the internals of a framework. See [Status](#status) and [decision 61](decisions.md#61-shugo-status-how-made).
- Development mode keeps a site of its own in `_dev/`, with its own copy of the data of `data/`, and never touches `_build/`. It takes the data when it starts, again for a table whose code changes, and otherwise when `shugo update -dev` asks it to. When and how often to ask is decided outside Shugo. `shugo status` belongs to development mode. Decided on December 4, 2026, and done the same day. See [Data of development mode](#data-of-development-mode) and [decision 64](decisions.md#64-development-mode-keeps-a-site-of-its-own).
- `shugo site` tells the host of a site its routes and the paths of their pages, the paths in portions. It reads the site as it is, the built one or with `-dev` that of development mode, and computes nothing. Creai gives them to the functions of a project as `env.SITE`. Decided on December 5, 2026, waiting for approval. See [The routes and paths of a site](#the-routes-and-paths-of-a-site) and [decision 66](decisions.md#66-shugo-site-the-lists-of-a-site-for-its-host).

## Implemented, pending approval

```text
shugo build  [directory]    sync all adapter tables, then compile and evaluate all pages
shugo update [directory]    sync the tables of data/ and reevaluate affected content in an existing build
shugo update -dev [dir]     have the running dev take the data again into its own site
shugo serve  [directory]    serve pages on request
shugo serve  -config FILE   serve multiple built sites over HTTP
shugo export [directory]    write site files, keeping later exports incremental
shugo dev    [directory]    keep a site of its own in _dev/, serve it, and rebuild when files change
shugo status [directory]    update the site of dev, then report errors and warnings; list pages on request
shugo site   [directory]    tell the routes of the built site, or the paths of the pages of one; -dev for the site of dev
```

The directory is the site project. It defaults to the current directory.

| Option | Behavior |
| --- | --- |
| `-json` | Print a JSON report for `build`, `update`, or `export`, the status, or the routes and paths of `site` as JSON. |
| `-check` | With `update`, reevaluate everything and report which pages changed despite reading no changed rows. |
| `-since last` or `-since moment` | With `update`, call `since()` where supported, using the moment Shugo remembers for each table or the supplied moment in ISO 8601 or seconds of Unix time. By default, each selected table runs `all()`. |
| `-table names` | With `update`, sync only these tables of `data/`, by commas or by repeating the option. |
| `-dev` | With `update`, ask the running `shugo dev` to sync data and reevaluate affected pages in `_dev/`. [Data of development mode](#data-of-development-mode) With `site`, read the site of development mode in `_dev/`. |
| `-route route` | With `site`, tell the paths of the pages of the route, named as `shugo site` names the routes: `-route '/products/[slug]'`. |
| `-after path` | With `site -route`, tell the paths after this one. |
| `-limit n` | With `site -route`, tell at most `n` paths, from 1 to 1000. The default is 1000. |
| `-pages text` | With `status`, list page addresses and SPA screen patterns that contain the text. `-pages /` matches all of them. |
| `-runtime bun` or `-runtime node` | Choose the JavaScript runtime for Svelte and project code in `build`, `update`, `dev`, and `status`. The fallback order is the `runtime` setting in `shugo.json`, then Bun if installed, then Node. |
| `-addr address` | Set the listen address for `serve` and `dev`. The default is `localhost:4321`. |
| `-site origin` | Set the [publication origin](#publication-origin) in single-project `serve`, `dev`, or `export`. |
| `-sandbox` | With single-project `serve`, restrict the process to read-only access to the project using Linux Landlock. Startup fails if the policy cannot be applied. [Runtime in a sandbox](../docs/runtime-sandbox.md#landlock) |
| `-config file` | Read the [sites for `serve`](#serving-multiple-sites) or the [site for `dev`](#development-configuration) from a JSON file. |
| `-out directory` | Set the export directory. The default is `_build/dist`. |

A command reports options it cannot use as errors. See [decision 27](decisions.md#27-commands).

### Command behavior

| Command | Calls `data/` | Compiles the site | Evaluates | Output | Watches files |
| --- | --- | --- | --- | --- | --- |
| `build` | `all()` on every table | Yes | All pages | Store records | No |
| `update` | Yes, with optional table and time filters | Never | Affected pages and blocks | Store records | No |
| `serve` | No | No | No | Pages from the store | The site list when started with `-config` |
| `export` | No | No | No | Files | No |
| `dev` | When it starts, for a table whose code changes, and when `update -dev` asks | On startup if needed and after source changes | Affected pages and blocks | Pages from its own store in `_dev/` | Yes, with browser reload |
| `status` | When `_dev/` has no data yet | If the source manifest of `_dev/` is missing, stale, or incompatible | Affected pages and blocks | The status of the site in `_dev/` | No; while `dev` runs, `dev` answers |
| `site` | No | No | No | The routes and paths of the site in `_build/`, or in `_dev/` with `-dev` | No |

`dev` serves a site of its own, in `_dev/`, watches for changes to project sources, and asks open browser tabs to reload. It compiles there itself after a source change, so it needs no build first. An adapter-backed project needs none either: `dev` takes its data when it starts. `build`, `update`, `serve` and `export` work in `_build/`, and `dev` and `status` never write there. The [Live Reload proposal](../docs/proposals/live-reload.md) describes computing pages on request and updating open pages in place.

### Publication origin

Set the origin when serving or exporting a build. The same build can supply absolute URLs for several domains: pages write them with `page.url`, and Shugo fills the origin in. An origin consists of `http://` or `https://`, a hostname, and an optional port.

```sh
shugo serve -site https://shop.example.com ./shop
shugo export -site https://shop.example.com ./shop
```

Without `-config`, `serve` and `dev` use their local HTTP listener address by default. With `-config`, a project uses its configured `origin` or `site`. `export` requires `-site` when the output contains publication URLs. An incremental export updates those URLs when the supplied origin changes. The [sitemap and `robots.txt`](routing.md#the-sitemap-and-robotstxt) that Shugo makes hold the origin too: `export` writes them only with `-site`, and without it says which of them it left out. See [Writing absolute publication URLs](authoring.md#writing-absolute-publication-urls).

### Serving multiple sites

```sh
shugo serve -config ./serve.json
```

```json
{
  "sites": [
    {
      "folder": "./shop",
      "site": "http://shop.internal",
      "origin": "https://shop.example.com",
      "inject": [
        { "route": "*", "body": "<script src=\"/analytics.js\" defer></script>" },
        { "route": "/admin", "head": "<script src=\"/admin-navigation.js\"></script>" }
      ]
    },
    { "folder": "./journal", "site": "http://journal.example.net" }
  ]
}
```

Each folder must contain an existing build. Relative folders are resolved from the directory containing the configuration file. Use `-config` in place of the positional project folder. The `-sandbox` option requires single-project serving.

The server uses the hostname in the HTTP `Host` header to choose a site. Each hostname must be unique, and unknown hosts receive `404`. All sites share the listener set by `-addr`. For direct requests, the hostname resolves to the listener's machine. A reverse proxy can send the configured hostname in `Host`.

Set `origin` to the public address when it differs from the `site` used to route requests. Omit it to use `site` as the publication origin. Two hostnames can use the same build with different origins. Editing only `origin` updates publication URLs while the server runs.

Shugo watches the configuration file and applies a valid replacement in one step. If the file is unavailable or a new configuration is invalid, Shugo logs the error and keeps serving the previous sites. An empty `sites` array removes every site and leaves the listener running.

Shugo opens new releases independently at startup and on configuration changes. If a build cannot be opened, Shugo logs the hostname and folder and continues serving the other sites. The affected host keeps its previous release when one exists. A configured host without an active release returns `503`. To retry after repairing a build, save the configuration file again.

### Development configuration

Use the same configuration file with exactly one site entry to develop a project. The file supplies the project folder and its rendering settings. Pass the file in place of the positional project folder and `-site`. The listener still comes from `-addr` and serves the project on any request host. Development mode reads the configuration at startup. For example, run it with a `serve.json` containing just the `shop` entry above.

```sh
shugo dev -config ./serve.json
```

### Injecting HTML

Set `inject` on a site entry to add trusted HTML to rendered documents. Set `route` to `*` for every rendered document or use the exact, case-sensitive [compiled route pattern](#the-routes-and-paths-of-a-site). For example, `/products/[slug]` matches every rendered product page and `/admin` matches the SPA document at its base route and screens, including its `404` response for a missing screen. A rule can name a route that is absent from the build.

Supply HTML in `head`, `body`, or both, with at least one nonempty string. Shugo appends matching fragments as written at each document placeholder in array order. `head` follows the assembled head content at `%shugo.head%` and `body` follows the page and framework content at `%shugo.body%`. A robots tag with `noindex` takes the pages it is added to out of the [sitemap](routing.md#the-sitemap-and-robotstxt).

Shugo serves public files and generated file routes, including `.html` files, directly from their file content. With `serve -config`, changes to `inject` apply to existing builds on configuration reload.

### The routes and paths of a site

`shugo site` tells the routes of the built site and the paths of their pages. They are for the host of a site, which gives them to code of its own: Creai gives them to the functions of a project as `env.SITE`. The code of the site itself does not read them; the [sitemap](routing.md#the-sitemap-and-robotstxt) Shugo makes of the same pages.

```text
$ shugo site
104202 pages in 4 routes
  /                                 src/pages/index.svelte
  /about                            src/pages/about.svelte
  /categories/[category]/[...page]  src/pages/categories/[category]/[...page].svelte, 4200 pages
  /products/[slug]                  src/pages/products/[slug].svelte, 100000 pages

$ shugo site -route '/products/[slug]' -after /products/cup -limit 2
/products/jug
/products/pot
and more: -after /products/pot
```

With `-json`, the routes are a list of `{ route, file, count }`, and the paths are an object of `paths`, each `{ path, params }`, and `hasMore`:

```json
{
  "paths": [
    { "path": "/products/jug", "params": { "slug": "jug" } },
    { "path": "/products/pot", "params": { "slug": "pot" } }
  ],
  "hasMore": true
}
```

- The command reads the site as it is: the built one in `_build/`, or with `-dev` the one development mode shows, in `_dev/`. It runs no code of the project and computes nothing. It does not wait for an update either: one under way is seen once it ends.
- The routes are those of pages and of files, in the order of their routes, without the page for missing addresses and the SPAs. The paths of the route `-route` go in the order of their addresses: those after `-after`, at most `-limit` of them. The next portion starts after the last path.
- It reads `_build/` as `serve` does, and needs nothing else of the project. So a host can run it outside the sandbox the site was built in, on the folder of a release, as it names that folder to `serve -config`. [Runtime in a sandbox](../docs/runtime-sandbox.md)
- A route the site does not have or does not list, and a `-limit` or `-after` it cannot take, end the command with exit status 2 and the reason. A site that cannot be read ends it with status 1: before the first build, or with `-dev` before development mode has computed a site.

Measured on December 5, 2026, on a shop of 100,000 products, the start of the command included: the routes in 16 ms, a portion of 1,000 paths in 10 ms, and all 100,000 paths of the products in 100 portions in 1.2 s.

### Choosing a command

- Run `shugo build` for the first build and after changing project sources. Each run loads the full dataset for every adapter table, then compiles and evaluates the entire site. It uses the existing SQLite database for projects that manage their data without adapters.
- Run `shugo update` when site data changes after a successful build. It checks the build inputs, artifacts, and site store before syncing the tables. It reuses the compiled JavaScript to evaluate affected pages and blocks. `-check` or unavailable journal history can cause a full evaluation using that same build.
- Builds and updates for the same project share a lock and run one at a time.
- `shugo serve` sees each completed update on the next request.
- Run `shugo status` to learn whether the site of development mode is up to date and what stops it. Editors and agents read it with `-json`.
- Run `shugo update -dev` to have a running `shugo dev` take the data again. `shugo update` without it touches only `_build/`.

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
| `2` | Shugo rejected the command line, including a route that `shugo site -route` does not list. |
| `3` | `shugo update` requires a current, compatible build when run without `-dev`. |

A regular `shugo update` checks for a missing, stale, or incompatible build before running adapters. It writes the reason and a `shugo build` hint to standard error. The exit statuses also apply with `-json`.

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

`shugo status` brings the site of development mode, in `_dev/`, up to date with the project files and its data. It recompiles when project sources change, then reports what stops the site and what is worth knowing, each at its place in a file. It exits with status 1 when there are errors.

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
pages: 7 in 5 routes
  /                 src/pages/index.svelte
  /404              src/pages/404.svelte
  /about            src/pages/about.svelte
  /products.json    src/pages/products.json.ts
  /products/[slug]  src/pages/products/[slug].svelte, 3 pages
    /products/cup
    /products/jug
    /products/tray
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

The answer describes the files and the data as they are when the status is requested. Nothing in it comes from an earlier state. While an error stops the site from being updated, the store still holds the earlier site and the answer omits `pages` and `spaScreens`.

An error in the project's files or data is given again without a new update until a file or the data changes. Any other failure, such as a JavaScript runtime that ended or a store that another command holds, is retried at the next request.

`shugo status` tells how the site of development mode stands, the one in `_dev/`. While `shugo dev` runs for the project, `shugo status` asks it instead of updating the site itself. Without it, the command keeps that site itself, and takes its data as development mode does when it starts if `_dev/` has none yet. `shugo dev` gives the same answer at `/_shugo/status`, where `?pages=text` stands for `-pages text`. Before it answers, it brings the site up to date with the files and the data as they are at that moment, so a file written just before the request is included even if the watcher has not reported it yet. Sources outside the project folder count too, such as a package linked from elsewhere, which the watcher does not see. A data database put in place of the old one, as when it is restored from a copy, counts as changed data.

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

`shugo dev` keeps a site of its own in `_dev/`: the compiled project, the store, the search indices, and its own copy of the data of `data/`. It watches the project, skipping `_build`, `_dev`, `node_modules`, and hidden files; a database another program writes, named by `database` in `shugo.json`, is watched wherever it lies. Source changes recompile and reevaluate the site. Database changes reevaluate the readers of changed rows. Other file changes reload open pages without reevaluation. See the [Live Reload proposal](../docs/proposals/live-reload.md) for potential improvements.

`shugo dev` never writes to `_build/`, so the site that is built and deployed is never left with a half-made state of development, and `shugo update` can run beside it. `shugo serve` and `shugo export` show the site of `_build/`, not the one of development mode.

`shugo dev` answers at `/_shugo/status` with the [status](#status) of the site. While it runs, it keeps its address and the project folder in `_dev/dev.json` for `shugo status` and `shugo update -dev`, and it removes the file when it stops. It listens from the start, but every request waits until the first update ends, so a page never comes from the state the store held before. On an interrupt or `SIGTERM`, it stops without waiting for an update in progress.

### Data of development mode

The tables of `data/` give development mode its own copy of the data, `_dev/data.db`. Development mode takes it itself only at these moments:

- **When it starts.** A table whose code is the code that gave the rows of `_build/data.db` comes from a copy of that database. Every other table gives `all()`. A project that was never built or published has no `_build/data.db`, so every table gives `all()`, and `_build/` is not made. If a source does not answer while there is no data yet, the pages that read its table fail until the data is taken, and the status tells why.
- **When the code of a table changes.** An edit of `data/` is an edit of code: development mode calls `all()` of every table whose bundled code is not the code that gave its rows, and drops the tables whose files are gone. It does so before it answers the next status as well.

Everything else comes when development mode is asked to take the data again. Shugo has no timers: whoever runs development mode decides when and how often to ask, every few seconds, once a minute, after a write, or on a schedule.

```sh
shugo update -dev                    # every table gives all()
shugo update -dev -since last        # tables with since() give their changes
shugo update -dev -table products    # one table
```

`shugo update -dev` finds the `shugo dev` that runs for the project by `_dev/dev.json`, asks it, and waits for the answer. Without a running `shugo dev`, it is an error, and nothing is taken. The same is `POST /_shugo/update` at the address of `shugo dev`, with `?since=` and `?table=` for the options. Both answer with the report of `shugo update`, with `sync` for what the tables gave, as `-json` prints it, and with `errors`, as the status gives them, when something stopped the update. The HTTP answer has the status 500 then, and 400 for a `since` it cannot read. When the tables gave nothing new, the answer has no report, and the command says that development mode had nothing to compute.

Requests that come while the data is being taken do not pile up: those that ask for the same while a taking waits to begin share it. Each answer holds data taken after its request. While the tables give their rows, development mode answers pages and the status as its site stands: a slow source holds up only those who asked for the data.

A source that does not answer leaves the data as it was: the site of development mode shows what was taken before, and the status tells the error until the data is taken again. A project whose database another program writes, named by `database` in `shugo.json`, has nothing to take: development mode reads that database and watches it.

A host that shows development mode to the outside, such as Creai's preview gateway, keeps `/_shugo/update` closed to visitors, as it keeps `/_shugo/status`.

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
