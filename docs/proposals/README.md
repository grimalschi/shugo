# Proposals

Here lies what Shugo does not have yet: proposals that are waiting for the decision of the author of the project, and postponed. When the proposal is accepted and made, his decisions go to [specification](../../spec/README.md) - how to use Shugo - and [description of device](../README.md).

| Proposal | About what | Status |
| --- | --- | --- |
| [Image cache](image-cache.md) | Own project folder outside `_build/`, hash names, write without half files, clean | decided, waiting for pictures |
| [Live Reload](live-reload.md) | Development mode compiles only what an edit touches and computes a page when it is asked for; an open page takes an edit in place, styles without a reload, islands and SPAs by HMR; a mistake is shown over the page | pages on request and styles decided 22 November 2026; in-place updates and the island rule decided 26 November 2026; a prototype of warm compilation, in-place updates, and HMR passed eleven edits in a browser the same day; HMR inside islands, with two measures against bugs of Svelte 5.59.1, decided the same day, and Shugo's fix of Svelte is to be removed sooner or later; warm compilation and HMR for SPAs waiting for approval; mistakes over the page waiting for a decision; not done |
| [Data adapter](data-adapter.md) | How data from any source gets into the project database: every file of `data/`, beside `src/`, named `*.table.ts` is a table, its `all()` gives all the rows and its `since(moment)` only those changed after the moment, with `deleted_at` on deleted ones, as a list or one at a time; libraries that can only wait | the scheme and the command are decided, and the sync is done, 23 November 2026; a table gives a list or its rows one at a time, accepted the same day: [Data loading](../../spec/data-loading.md#data-from-sources-data), [Data adapter](../data-adapter.md); still to do: the types of `query`, values given back as they were, forgetting a table's moment when its code changes |
| [Pictures](images.md) | Built-in compression with WebP and, optionally, libvips for speed and AVIF; format, addresses, export | two modes, format, image component and export addresses are solved; the rest is waiting for the decision |
| [Internationalization](i18n.md) | One page for all languages, lines in the database, addresses `/about` and `/en/about`, optional parameter `[[lang]]` | lines in the database and `t` in modules are solved; the rest is waiting for the solution |
| [The project's code in a sandbox](sandbox.md) | Serving sites built in a sandbox | read-only serving, request limits, and Landlock in `serve -sandbox` implemented |
| [Multiple JS processes for first build](parallel-build.md) | First Assembly Divides Calculation Between Processes by Number of Cores | postponed |
| [Comparisons and windows in readings](range-queries.md) | Accurate update of comparison queries and `limit`: Reading boundaries and R*Tree index | postponed |
| [Pages that are not for search](noindex.md) | `.noindex` in the name of a page or a folder: Shugo writes `noindex` into the page, and the list of pages tells it, so a sitemap leaves the page out | an idea, put here 4 December 2026 |

Accepted and done 22 November 2026 years, so we left this folder: `query`, `paginate` and `page` from module `shugo` the National Museum [Templates](../../spec/templates.md#file-structure); document `src/document.html`, then called `src/site.html`, - in [Layouts](../../spec/layouts.md#the-document); packages npm: they are put by the package project manager, and the code of the pages is collected with them, - in [Project Structure](../../spec/project-structure.md#decisions)How it is done in [55](../../spec/decisions.md#55-packages-in-evalmjs-how-made). Closed on the same day: compatibility with Svelte templates `.svelte` compile and render itself Svelte 5.59.1, TypeScript Written with `lang="ts"`And that little that Shugo does around Svelte In its own way, it is listed in [Templates](../../spec/templates.md#how-shugo-differs-from-svelte).

## Done and waiting for approval later

These solutions are already working; the author of the project postponed their approval of 22 on November 2026.

- **Breakdown into pages.** `paginate(number)` in `getStaticPaths` says what pages there are, `paginate(request)` in the page takes part of it; addresses `/blog`, `/blog/2` are [Dynamic pages](../../spec/dynamic-pages.md#pagination).
- **Service symbols in meanings.** Symbols with codes 0–4 in that JS Translate Go, c 22 November 2026 the Year HTML records screened, not cut; text reaches the page as it was [25](../../spec/decisions.md#25-service-symbols-in-values-are-shielded).
- **Details of the document, then `src/site.html`, files from modules and their export** — [36–38](../../spec/decisions.md#36-the-srcsitehtml-shell).
- **Warning thresholds for the common component**, which shares almost nothing: 100 blocks and one and a half places on average [3](../../spec/decisions.md#3-which-blocks-are-shared).
