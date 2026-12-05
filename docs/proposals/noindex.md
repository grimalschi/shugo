# Pages that are not for search

An idea for marking pages that search engines should not index, so that the page and the sitemap say it in one place. None of this has been done; the author of the project put it here as an idea on 4 December 2026.

## Decisions

Nothing yet.

## As it is now

- A page that is not for search, such as a cart or a checkout, writes `<meta name="robots" content="noindex">` in its own `<svelte:head>`.
- A sitemap module has to leave the same page out by itself, for example with a list of routes. The same decision stands in two places. When they drift apart, Google reports "Submitted URL marked 'noindex'".
- Shugo already marks one kind of page by itself: the document of an SPA gets `noindex` ([SPAs](../../spec/spas.md)).
- Reading `noindex` from the head a page renders does not fit: a sitemap would wait for every page and be computed again after any change of any page.

## Proposal

`.noindex` in the name of a page or a folder, as `.spa` is written:

```
src/pages/cart.noindex.svelte              /cart
src/pages/checkout.noindex.svelte          /checkout
src/pages/account.noindex/orders.svelte    /account/orders, as every page in the folder
```

- `.noindex` is not a part of the address.
- Shugo adds `<meta name="robots" content="noindex">` to the head of such a page itself, as it does for the document of an SPA.
- The list of routes that a sitemap reads, `site.routes()` from `shugo`, would tell `noindex: true` for such a route, so the sitemap leaves it out without a list of its own:

  ```ts
  site.routes().filter((r) => r.file.endsWith(".svelte") && !r.noindex)
  ```

- Shugo knows the mark from the name of the file when it compiles the project: nothing waits for pages to be computed.

**Why a name and not an export.** The author turned `export const ssr = false` of SvelteKit into the suffix `.spa`, and an exported `ssr` is an error that says so. A mark in the path is seen in the tree of files.

**Later, if needed.** A page that is not for search because of its data, such as a product taken off sale, cannot be marked by its file. `getStaticPaths` could give `{ params, noindex: true }` for it; Shugo would know that before the page is computed too.

## Elsewhere

Static site generators mark such pages in the page itself, and their sitemaps follow the mark. None of them adds the robots tag by itself.

- Jekyll: `sitemap: false` in the front matter leaves a page out of [jekyll-sitemap](https://github.com/jekyll/jekyll-sitemap).
- Hugo: `sitemap: { disable: true }` in the front matter leaves a page out of the built-in sitemap ([configuration](https://gohugo.io/configuration/sitemap/)).
- Lume: the sitemap plugin takes the pages not marked `unlisted` ([sitemap plugin](https://lume.land/plugins/sitemap/)).

## Open questions

- Can a route group carry the mark, `(service).noindex/`, so that `/cart` and `/checkout` share it without a folder in the address?
- `.noindex` together with `.spa`: an error, since an SPA is not for search already, or allowed?
- The meta tag or the `X-Robots-Tag` header, which also covers files that are not HTML?
