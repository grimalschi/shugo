# SPAs

An SPA is a browser-rendered page or section under `src/pages/`. The server and exporter use its base document for all screens. [SPA specification](../spec/spas.md)

## Compilation

1. `Project.Spas` finds standalone `.spa.svelte` pages and `.spa/` directories. `route.ParseSpa` resolves the base address, and `route.ParseScreen` resolves each screen. The compiler orders the screens using the same route precedence as static pages.
2. Each SPA has its own esbuild browser bundle under its [asset URL prefix](../spec/spas.md#asset-urls). Each screen and browser layout has its own entry point. The document preloads the framework entry point's dependencies, and the runtime preloads the selected screen's dependencies as it imports that screen. Project Svelte components compile in runes mode. npm components use the mode their authors chose.
3. The compiler embeds a JSON route table in each document. It lists screen patterns, path segments, the ordered layout and screen modules, parameter names, module dependencies, and the fallback view. It also records matching addresses reserved for redirects and public files.
4. The server bundle contains a generated module for each SPA document, plus regular pages, layouts, file modules and the code they import. The generated module supplies the mount point, table, and startup script. A folder SPA with its own `document.html` uses that document and its browser layouts. Otherwise, the server layouts above the SPA wrap it during evaluation.
5. The compiler builds the SPA stylesheet from its browser graph and any enclosing server layouts' imports. Its link, module preloads and `noindex` tag are stored in the route's `spa.head`. SPA documents, files, dependencies, and relevant paths in `public/` are tracked as compilation inputs.

## Evaluation

Shugo evaluates and stores the base document at the SPA's base address. An address returned by a dynamic static page under an SPA is an evaluation error. The SPA's screen code runs in the browser.

## Requests

`Site.Spa` matches the request using URL-decoded path segments. `shugo serve` uses the matched section's base document for both 200 and 404 responses. It determines the status by matching the screen pattern. Stored pages, redirects, and public files take precedence over the fallback. A request to a section without an index screen can redirect from the base address.

## Browser

| File in `internal/jsrt/spa/` | Role |
| --- | --- |
| `start.js` | Starts the runtime and mounts the view |
| `state.svelte.js` | Loads browser modules, tracks navigation, and exposes `page` |
| `find.js` | Matches the URL against the screen table |
| `View.svelte` | Renders the selected layouts and screen with per-component error boundaries |
| `Missing.svelte`, `Failed.svelte` | Supply the default fallback and error messages |

The runtime intercepts eligible Navigation API events for current-SPA screens. The browser manages the URL, history, and navigation scroll and focus. Shugo keeps scroll and focus when a screen updates its own history entry. For browsers without the Navigation API, Shugo observes `popstate` and writes through the History API, and links and forms load a document.

The runtime keys each rendered part by its module, the values of the parameters named in its path, and its failure count. When code is loading, only the latest navigation can replace the view. A failed navigation load falls back to a document reload. If an initial module import fails, the runtime renders an error message at that part of the view.

## Export

Export writes the base document at its own path and at each fixed screen path. All copies are refreshed when the base document changes. The exported `404.html` can fetch the base document for the requested section and write it into the current document so the URL remains intact. On fetch failure the export shows the original 404 content. If the host uses a fallback provided in `public/404.html`, the project controls that file.

## Checks

`test/spa_test.go` covers compilation, source tracking, HTTP status, route matching in Go and JavaScript, and incremental export. The browser check runs against the shop and admin project. [Run the example](../examples/spa/README.md)
