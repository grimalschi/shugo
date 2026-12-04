# File-based routing

The page addresses are specified by the location and file names in `src/pages/`.

## Decisions

- Routing is built on files, with modifiers in names.
- Files with `+` at the beginning of the name are service files, modeled on SvelteKit and PocketPages. There are no other files except `+layout` yet (21 decision of November 2026 year).
- When one address gives a page with an exact name and a page with a parameter, the exact name wins.
- The page is written in the same way as SvelteKit writes pages under the prerender: `/about` - `about.html`, `/` - `index.html` (21 solution November 2026 year). Details - in [Rantime](../docs/runtime.md).
- The site can be published in the subfolder of the domain: `base` setting in `shugo.json` (21 solution November 2026 year). Not done yet.
- The official name of the layout is `+layout`, as in SvelteKit: `+layout.svelte` (22 decision November 2026 year).
- Rune modules, `*.svelte.ts` and `*.svelte.js`, in `src/pages/` are import code, not site files like `.d.ts` and files with `_` (the decision of the author of the project 22 November 2026 year).
- A folder `admin.spa/` or a page `login.spa.svelte` among the pages is an SPA, which lives in the browser alone; `.spa` is not a part of the address (the decision of the author of the project 24 November 2026 year). See [SPAs](spas.md).
- Files not in HTML — `sitemap.xml`, `robots.txt`, RSS — writes a module on TypeScript among the pages: `src/pages/sitemap.xml.ts` with the function `GET`, which returns the text of the file. What he read from the database is tracked like a page; in the export folder it is written with the file `sitemap.xml` (the decision of 22 November 2026 year).

## Implemented, pending approval

| File | Address |
| --- | --- |
| `src/pages/index.svelte` | `/` |
| `src/pages/about.svelte` | `/about` |
| `src/pages/blog/index.svelte` | `/blog` |
| `src/pages/blog/[slug].svelte` | `/blog/…`: single parameter `slug` |
| `src/pages/docs/[...path].svelte` | `/docs`, `/docs/a`, `/docs/a/b`: parameter `path` — the rest of the way |
| `src/pages/(shop)/cart.svelte` | `/cart`: folder in brackets is not included |
| `src/pages/_parts/card.svelte`, `src/pages/blog/_draft.svelte` | no Page |
| `src/pages/shop/Catalog.island.svelte` | the island that imports the page |
| `src/pages/+layout.svelte` | layout, see [Layouts](layouts.md) |
| `src/pages/404.svelte` | page for addresses that do not have a page |
| `src/pages/login.spa.svelte` | `/login`: a page that lives in the browser alone |
| `src/pages/admin.spa/index.svelte` | `/admin`: a screen of an SPA, see [SPAs](spas.md) |
| `src/pages/admin.spa/products/[id].svelte` | `/admin/products/…`, any `id`: a screen too |

Rules:

- Page — any `.svelte` file in `src/pages/`, whose name does not start with `_` or `+`. The island, `*.island.svelte`, is not a page: it is imported by the page. The `.ts` module or `.js` also gives a file not in HTML.
- Names with `+` are occupied by the framework. Now there is only `+layout.svelte`; another name with `+` is an assembly error.
- Part of the path is either text or one parameter. `post-[id].svelte` is an assembly error.
- `[...path]` can only stand last.
- A static page with a parameter exports `getStaticPaths` from `<script module>`. An SPA screen matches its filename pattern at runtime. [Dynamic pages](dynamic-pages.md) · [SPA files and addresses](spas.md#files-and-addresses)
- A folder such as `admin.spa/` owns its base address and descendants. The build rejects routes that name the same base address, and routes or `getStaticPaths` entries below it. [SPA files and addresses](spas.md#files-and-addresses)
- Two files with the same address type (`a.svelte` and `a/index.svelte`, `[id].svelte` and `[slug].svelte`) are build errors.
- If the address is given two different routes, it gets the one that calls the address more accurately: the text is stronger than the parameter, the parameter is stronger than the remainder of the path. In the report, such addresses are considered separately.
- The page has one address, without a slash at the end, as default in SvelteKit. On `/about/`, the server responds by redirecting to `/about`.
- Redirects: `"redirects": {"/old": "/new"}` to `shugo.json`. Page at this address is stronger than redirect.

### Files not in HTML

The `.ts` or `.js` module in `src/pages/` gives the site file type which is in the name before `.ts`:

| File | Address |
| --- | --- |
| `src/pages/sitemap.xml.ts` | `/sitemap.xml` |
| `src/pages/robots.txt.ts` | `/robots.txt` |
| `src/pages/blog/rss.xml.ts` | `/blog/rss.xml` |
| `src/pages/api/[slug].json.ts` | `/api/jug.json`, `/api/cup.json`: parameter as in page |
| `src/pages/_feed.ts` | not file: code that others import |
| `src/pages/shop/cart.svelte.ts` | not file: module with runes, it imported components and islands |

```ts
// src/pages/sitemap.xml.ts
import { page, site } from "shugo"

export function GET() {
  const urls = site.routes()
    .filter((r) => r.file.endsWith(".svelte"))   // pages, not files such as robots.txt
    .flatMap((r) => site.paths(r.route))
    .map((p) => `<url><loc>${new URL(p.path, page.url).href.replaceAll("&", "&amp;")}</loc></url>`)
  return `<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">${urls.join("")}</urlset>`
}
```

- `GET` receives no arguments and returns the file text synchronously. Read data with `query`, and the pages of the site with `site.routes()` and `site.paths()`: see [The routes and paths of the site](authoring.md#the-routes-and-paths-of-the-site). `page.url` holds the address of the site, for absolute URLs: see [Writing absolute publication URLs](authoring.md#writing-absolute-publication-urls).
- What `GET` has read is tracked like a page: the file is calculated again when the lines it has read are changed, or a route whose pages it read gets a page or loses one. The site map above reads the pages, so a new price of a product does not calculate it, and a new product calculates.
- The file with the option exports `getStaticPaths` as a page.
- Shugo writes the returned text and fills the address of the site in where `page.url` put it. Escape interpolated XML values yourself.
- The server responds with an extension type, as for files from `public/`: `.xml` — `text/xml`, `.json` — `application/json`, `.txt` — `text/plain`. Export writes the file under its address: `sitemap.xml`, `api/jug.json`.
- The module without the type in the name, `data.ts`, is an assembly error: the code that is imported is put into `src/lib/` or called with `_`.
- There are no layouts in the file.

## Open questions

- The optional parameter `[[lang]]` is in [proposal for internationalization](../docs/proposals/i18n.md).
