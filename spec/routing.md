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
- Files not in HTML, such as an RSS feed or a JSON file, are written by a module on TypeScript among the pages: `src/pages/feed.xml.ts` with the function `GET`, which returns the text of the file. What it read from the database is tracked like a page; in the export folder it is written as the file `feed.xml` (the decision of 22 November 2026).
- The sitemap and `robots.txt` are files about the site, not pages of it: Shugo makes them itself, of the pages as they are served, unless the project takes their addresses. A page is kept out of the sitemap by `noindex`, the tag a search engine reads. The code of the pages does not list the pages of the site (the decision of the author of the project of 10 December 2026, [67](decisions.md#67-the-sitemap-and-robotstxt-are-made-by-shugo)). See [The sitemap and robots.txt](#the-sitemap-and-robotstxt).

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
| `src/pages/feed.xml.ts` | `/feed.xml` |
| `src/pages/humans.txt.ts` | `/humans.txt` |
| `src/pages/blog/rss.xml.ts` | `/blog/rss.xml` |
| `src/pages/api/[slug].json.ts` | `/api/jug.json`, `/api/cup.json`: parameter as in page |
| `src/pages/_feed.ts` | not file: code that others import |
| `src/pages/shop/cart.svelte.ts` | not file: module with runes, it imported components and islands |

```ts
// src/pages/feed.xml.ts
import { page, query } from "shugo"

const xml = (text: string) => text.replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll(">", "&gt;")

export function GET() {
  const posts = query("posts").select("slug", "title").order("date", "desc").limit(20).all()
  const items = posts.map((p) => `<item><title>${xml(p.title)}</title><link>${xml(new URL("/blog/" + encodeURIComponent(p.slug), page.url).href)}</link></item>`)
  return `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel><title>Blog</title><link>${page.url.origin}</link>${items.join("")}</channel></rss>`
}
```

- `GET` receives no arguments and returns the file text synchronously. Read data with `query`. `page.url` holds the address of the site, for absolute URLs: see [Writing absolute publication URLs](authoring.md#writing-absolute-publication-urls).
- What `GET` has read from the database is tracked like a page: the file is calculated again when the lines it has read are changed. The feed above reads the addresses and the titles of the posts, so a new text of a post does not calculate it, and a new post calculates.
- The file with the option exports `getStaticPaths` as a page.
- Shugo writes the returned text and fills the address of the site in where `page.url` put it. Escape interpolated XML values yourself.
- The server responds with an extension type, as for files from `public/`: `.xml` — `text/xml`, `.json` — `application/json`, `.txt` — `text/plain`. Export writes the file under its address: `feed.xml`, `api/jug.json`.
- The module without the type in the name, `data.ts`, is an assembly error: the code that is imported is put into `src/lib/` or called with `_`.
- There are no layouts in the file.

### The sitemap and robots.txt

Shugo answers these addresses itself, with the files of a site that writes none:

| Address | What is there |
| --- | --- |
| `/sitemap.xml` | the index of the sitemap: the files below |
| `/sitemap-pages-1.xml` | the pages whose files have no parameters, such as `/` and `/about` |
| `/sitemap-products-slug-1.xml`, `/sitemap-products-slug-2.xml`, … | the pages of `src/pages/products/[slug].svelte`: 50,000 in a file, the limit of the [protocol](https://www.sitemaps.org/protocol.html), in the order of their addresses |
| `/robots.txt` | `User-agent: *`, `Allow: /` and `Sitemap:` with the full address of the sitemap |

- The sitemap lists the pages a search engine may index, as the site has them when the file is asked for. Nothing is computed for it and nothing kept: it is read of the site as it is served, so it cannot differ from the site.
- Not listed are the page for missing addresses, SPAs, whose documents say `noindex`, the files of modules, and every page with the tag `<meta name="robots" content="noindex">`, wherever it comes from: the page itself, a layout around it, a component it shows, however deep, `src/document.html`, which closes the whole site, or [HTML the host adds](cli.md#injecting-html).
- The tag is read [as Google reads it](https://developers.google.com/search/docs/crawling-indexing/robots-meta-tag): in any letter case, quotes and order of attributes, with `noindex` among other rules or with `none`, which says the same. A tag for one robot, such as `name="googlebot"`, does not take the page out. A header `X-Robots-Tag` that a proxy in front of Shugo adds is not seen.
- A file is named after its route: the text of the segments and the names of the parameters, joined by `-`, then the number of the file from 1. Of two routes that would be named alike, the later one gets a number of its own, as in `sitemap-a-b-2-1.xml`. A route keeps its name while it has no page to list.
- The files hold the address of the site, the [publication origin](cli.md#publication-origin): `shugo export` without `-site` writes none of them and says so, and removes those an earlier export wrote.
- A project that answers `/sitemap.xml` itself, with a module among the pages, a file of `public/` or a redirect, has no sitemap of Shugo at all, neither the index nor its files: it keeps its own in step with its pages by itself, from its data. The same goes for `/robots.txt`, each on its own. The `robots.txt` of Shugo names the sitemap when the site has one, the project's too.
- A site made of SPAs alone, or closed as a whole by `src/document.html` or by the host, has no sitemap, and its `robots.txt` names none. A site whose pages are all closed in another way has no sitemap either: the [schema](https://www.sitemaps.org/schemas/sitemap/0.9/siteindex.xsd) of a sitemap asks for one entry at least, and Google reports an empty one [as an error](https://support.google.com/webmasters/answer/7451001).

## Open questions

- The optional parameter `[[lang]]` is in [proposal for internationalization](../docs/proposals/i18n.md).
