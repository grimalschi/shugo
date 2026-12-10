# Runtime

The Go server assembles pages from records in the store.

## Decisions

- The runtime uses the site skeleton and persisted build output. For a request-bound search island, it queries the published index with the URL parameters and renders the island with the SSR program generated during the build. Go performs this rendering during the request. On November 22, 2026, the project adopted Svelte to compile and render the templates. The store now contains fragments of HTML rendered by Svelte, and the runtime assembles the page from those fragments.
- Pages and their data are determined during the build. Cookie-dependent pages, API routes, and form processing are outside the runtime's scope. Query parameters affect only request-bound search islands and the JSON search endpoint they use.
- The primary mode assembles each page on request. It can serve frequent data updates without regenerating thousands of HTML files in advance.
- The second mode exports the site as HTML files.
- The runtime always reads persisted output, regardless of when or how it was updated.
- Several processes can use one store. One updates the records and others serve pages. Each page is assembled from a single snapshot.
- The same runtime serves any project. With `shugo serve -config`, one process serves multiple built projects over HTTP and chooses the project by the request hostname. Each project has its own store and files. [Serving multiple sites](../spec/cli.md#serving-multiple-sites)
- The original runtime escaped stored values as it inserted them. Since the November 22, 2026 adoption of Svelte, Svelte escapes HTML during rendering, as in SvelteKit. The runtime still validates each record's structure. [Record validation](#record-validation)
- Development mode rebuilds when source files change and reloads the browser page. It keeps a site of its own in `_dev/`, with its own copy of the data, and never writes to `_build/`. [Live Reload proposal](proposals/live-reload.md)
- The November 20, 2026 decision requires the server to read only what the page needs from SQLite on each request. On November 21, this was confirmed even for a background-loaded cache of the full site. The design keeps per-project memory low for possible multi-project serving.
- On November 21, 2026, pages that disappeared from their route's list were marked for deletion. The server returns 404 for their URLs and export removes their files.
- Since the November 21, 2026 decision, subsequent exports write only changes. A manually edited file in the export directory stays until its page changes. Paths follow SvelteKit's prerendered output, with `/about` at `about.html`, `/` at `index.html`, and the fallback page at `404.html`.
- On November 22, 2026, compression and 304 responses for unchanged pages were approved.
- `href`, `src`, and similar URL attributes are rendered as written. The November 22, 2026 decision removed the previous substitution for `javascript:` URLs.
- On November 24, 2026, the author chose limits on what one request may take, inside the process of the server. Child processes that are killed may come later, as insurance against the process itself failing. [Limits of a request](#limits-of-a-request)
- On November 25, 2026, the author decided that `serve` opens the file of the store only for reading, and nothing beside it. [How a store is read](#how-a-store-is-read)
- On a host whose sites are not trusted, the code of a project runs in a sandbox and the server outside it, with rules of their own: [Runtime in a sandbox](runtime-sandbox.md).
- On December 10, 2026, the author decided that the server and the export make the sitemap and `robots.txt` of a site themselves, unless the project has its own, and that the code of the pages lists no pages. [The sitemap and robots.txt](#the-sitemap-and-robotstxt)

## Current implementation, awaiting approval

### Page assembly

The server reads the page records needed by each request.

1. Take a connection from the read pool and start a read transaction.
2. Read the build ID. Parse and cache the site skeleton, including the shell, routes, and island programs, once per build. Data updates use the same skeleton.
3. Look up the page record and its route number by URL with one key lookup. The HTML is inside the record.
4. Select the default shell or the SPA's own shell from the skeleton. Write its first fragment, remember the `%shugo.head%` insertion point, and write the next fragment up to `%shugo.body%`.
5. Write the root block's HTML and fill each placeholder as it is encountered. [Record format](storage.md#record)
6. Resolve a shared block placeholder with one lookup for its record. Reuse the record if the same page shows the block again.
7. Resolve a snippet placeholder inside a shared block with the blocks supplied by its caller. The reference to the shared block identifies those blocks.
8. At an island placeholder, write the stored HTML, hydration data, and browser module link. If a `request:` binding connects the island to search and the URL contains search parameters, read the index version in the same transaction. Query it with those parameters and render the island with its SSR program.
9. Write any framework markup for the body, such as the development reload script, then append the configured body fragments and the last shell fragment.
10. Insert the collected `<head>` fragments at `%shugo.head%` in render order. Keep only the last `<title>` and add the stylesheet link, or for the document of an SPA the markup its route has. Append the configured head fragments. [Page head](blocks.md#page-head)
11. Close the read transaction and return the connection to the pool.

A file route carries an extension. For example, `/feed.xml` comes from `src/pages/feed.xml.ts`. Its record contains a single block with the text returned by `GET`. While the site is computed, `page.url` stands at an address no site has, and the record keeps a placeholder where file-route text and static Svelte markup write its origin. The renderer fills those and the document's `%shugo.origin%` using the host's configured publication origin. [Publication origin](../spec/cli.md#publication-origin)

A site entry in the configuration file for `serve` or `dev` can supply trusted HTML fragments for the renderer. Rules match the document's compiled route pattern or `*` for all documents. The renderer adds matching fragments in configuration order at each insertion point. For a `200` response, the ETag reflects the complete HTML, including the inserted fragments. [Injecting HTML](../spec/cli.md#injecting-html)

The entire response uses one snapshot, even if an update commits while it is being assembled. The next request sees the committed state automatically.

The read pool has twice as many connections as CPU cores. Each connection has prepared statements for key lookups. The store file is memory-mapped with `mmap`, so SQLite can read the pages held by the operating system without copying them.

### HTTP responses

| Request | Response |
| --- | --- |
| Page URL | 200 with HTML, `Cache-Control: no-cache`, and `ETag` |
| URL produced by a file route such as `/feed.xml` | Same caching as a page, with a content type from `mime.TypeByExtension`, as for files in `public/`. Unknown extensions use `application/octet-stream`. |
| Page URL with a matching tag in `If-None-Match` | 304 with no body |
| Page URL with a trailing slash | 308 to the URL without the slash |
| URL in `redirects` | 301 |
| File from `public/` | The file |
| Address of an SPA, or one below it | Its document, 200 where a screen fits and 404 where none does. A page, a redirect and a file come first. [SPAs](spas.md#requests) |
| `/_assets/…` | A build asset with `Cache-Control: public, max-age=31536000, immutable`. The filename changes with the content. SPA assets use a [separate prefix per application](../spec/spas.md#asset-urls). |
| `/_islands/search/<search-id>?…` | JSON from `search(…)` using the published index. The build generates the search ID. |
| Page with a request-bound search island and search query parameters | 200 with filtered HTML, `X-Robots-Tag: noindex`, and a `rel="canonical"` link to the URL without parameters |
| `/sitemap.xml`, `/sitemap-<name>-<n>.xml`, `/robots.txt`, where the project answers none of its own | The [sitemap and `robots.txt`](#the-sitemap-and-robotstxt) the server makes, with the caching of a page. A page, a redirect, a file and an SPA come first. |
| Unmatched URL | 404 with `src/pages/404.svelte` if present |
| Method other than `GET` or `HEAD` | 405 |

The next request sees an update committed by another process.

### Compression and 304 responses

- A page's `ETag` is a CRC-64 checksum of its HTML. It is weak (`W/"…"`) because the same page can be sent compressed or uncompressed. A changed page receives a different tag. A matching `If-None-Match` returns 304 without a response body.
- HTML and text files such as `.css`, `.js`, `.svg`, `.json`, `.txt`, and `.xml` are gzip-compressed from 1 KB upward when the client accepts gzip. Smaller responses, images, fonts, and responses to `Range` requests are sent as-is.
- A response that can be compressed includes `Vary: Accept-Encoding`, so an upstream cache can keep the encodings separate.
- Gzip level 1 reduced a product page from 2.5 KB to 1.1 KB. The measured request time was 52 µs with gzip and 59 µs without it because less data crossed the connection. The benchmark used eight clients and 1,000 products (`go test ./test/ -run xxx -bench Serve`).
- The server does not retain compressed responses. Brotli usually compresses HTML better than gzip. It could be added through a pure Go package if needed because the Go standard library has no Brotli encoder.

### SQLite read performance

The first implementation kept a copy of every page record in memory and rebuilt it after each update. With 100,000 pages, the first request after every update waited another 0.2 s. The project author chose to serve pages from SQLite directly. The November 21, 2026 benchmark used a copy of the store for a 100,000-product shop while it still stored value tapes. It measured 20,000 sequential requests for random pages, with one read transaction per page. It compared the current pure Go driver with a C driver accessed through cgo.

| Read strategy | Go driver | C driver |
| --- | ---: | ---: |
| One query per record and per tape, with tapes in a separate table | 142–150 µs | 120 µs |
| Same, with the file mapped into memory (`mmap`) | 107–112 µs | 92–95 µs |
| Batch all shared blocks, then batch all tapes | 120–126 µs | 95–103 µs |
| One SQL query for the whole page | 124–142 µs | 92–121 µs |
| **Tapes inside records**, one query per record, with `mmap` | **61–65 µs** | **53–55 µs** |
| Same, without `mmap` | 74–76 µs | 66–69 µs |
| In-memory copy for comparison | 9 µs | — |

The number of key lookups dominated the time. Batching SQL queries did little to help. A shop page uses its own record and around 10 shared blocks. A separate tape table added about 15 lookups. The runtime therefore uses the Go driver, maps the file into memory, and keeps render data inside the records. The records have held HTML since November 22, 2026.

### Record validation

The evaluation stage runs project code and writes records. Svelte escapes `&` and `<` in text and also escapes `"` in attributes. `{@html}` inserts raw HTML. A file route stores the `GET` result verbatim as the file contents. The runtime uses the stored output and validates the record structure.

- The record decoder checks declared lengths. Before accepting a record, Go checks that its blocks form one tree and each has exactly one place in that tree. [Invalid records](storage.md#how-the-recording-can-not-come-together)
- Before accepting a request-bound island, Go checks that its SSR program produces the same bytes as Svelte for the stored props. Go also escapes island props and the HTML substitutions it renders during a request.
- An unknown placeholder type, a missing shared block, or a recursive reference to a shared block returns 500.
- Shared blocks can nest up to 256 levels. The page limit is 64 MB. What a request may take besides is in [Limits of a request](#limits-of-a-request).

The skeleton describes the site as data. An invalid skeleton or record can cause invalid HTML or an error.

### How a store is read

`serve` reads `_build/store.db` where it lies. Of a project it takes what is in `_build/` and `public/` and nothing else; `shugo.json` is not read.

- **Every file lies in the folder of the site.** Whoever starts `serve` gives the path of that folder, and everything below it is looked for from there whenever it is opened. A link that leads out of the folder is not followed, whether it stands for a file, for `public/`, for `_build/` or for a folder in them. A pipe and a folder are not opened. This holds for the store, the indices of searches, `public/` and `_build/assets/`, and for `public/` and `_dev/assets/` in development mode as well.
- **Nothing beside the file.** SQLite opens no journal and none of the files that it keeps with a database, takes no lock, does not map the file into memory, and sorts in memory.
- **An update is seen when it has ended.** An update puts everything into the file when it ends, so `update` needs no change. What an update that was killed had not put there is not seen.
- **A file that is changing is not read.** It changes page after page, and what is read meanwhile is not one state. It is opened when it has not changed for 50 ms, and what is read counts if it has not changed since it was opened; otherwise it is read again, with nothing left of the time before. A site whose file keeps changing for two seconds answers 503.
- **A replaced `_build/` folder is seen** after 50 ms at most. Ordinary `serve` also detects a replacement of the project directory. [Landlock](runtime-sandbox.md#landlock)
- **The schema is checked before SQLite sees the file.** It is compared with the one Shugo makes, statement for statement, in the pages of the file that hold it, and SQLite reads those pages as they were checked whatever has become of them. A file of another version, a view, a trigger and a generated column are refused: SQLite runs what a schema says whenever a table is read, and parses it however long it is. A search index is checked likewise, but for the columns that differ from site to site.
- **Values of more than 16 MB are not read into memory.**

Measured on November 25, 2026, with 10,000 products, every request for another page, on one machine together with the load, against the server before:

| | Before | With it |
| --- | --- | --- |
| One request at a time | 0.18–0.20 ms | 0.17–0.19 ms |
| 64 connections, processor time of a request | 0.25–0.26 ms | 0.29–0.31 ms |
| 64 connections, requests per second | 14,400–17,400 | 12,600–17,100 |
| Memory after that | 336 MB, the mapped file among it | 93 MB |

What it costs at full load is the cache of pages, which all connections of SQLite share behind one lock, and a map into memory goes around. 2,402,222 requests were made during 25 updates of the whole site and 10 of one price, in gVisor with both kinds of its file access: all were answered with 200, and the longest wait was 166 ms. The 13 updates that were looked for were seen at the first look after they had ended.

### Limits of a request

Records are data that the project made, and a record of the right form can ask for work without end: shared blocks that show one another twice on every level write nothing and double the work with each level. A request therefore has a budget, and gets 500 when it is spent.

| What | At most | What counts |
| --- | --- | --- |
| Steps | 100,000 | Every block, hole and snippet of a record that is read; every text of a block that is shown; every operation of an island. Going through long texts and JSON counts as a step for every 256 bytes. |
| Bytes of the store | 16 MB | The records of the page and of the shared blocks it shows. A longer value is not read into memory. |
| Time | 2 s | From the start of the request, looked at between steps and during the queries of a search; it is over when the visitor leaves. A lookup of one record in the store is not cut short: that cost a tenth of the requests per second. |
| A filter of a search | 10,000 values, 1 MB | The values there are to choose from. The same limit holds during an update, which fails with it. |
| The hits of a search | 16 MB | The hits of one page of results, and one value of the index. |

The pages of the examples take 145 steps at most. An export has none of these limits except those of a filter and of the hits.

Measured on November 25, 2026, one request to a store of the right form, with the server held to 3 GB of memory:

| What the store holds | Before | With the limits |
| --- | --- | --- |
| Shared blocks that show one another twice, 60 levels | no end in 12 s | 500 after 6 ms, 20 MB |
| A shared block that shows itself in its head | the server died after 7 s | 500 after 10 ms, 27 MB |
| A record of 57 MB, of ten million empty blocks | 200 after 1.7 s, 2.2 GB | 500 after 1 ms, 17 MB |
| A filter of two million values | 500 after 7.7 s, 1.9 GB | 500 after 0.6 s, 27 MB |
| An island that repeats nothing a thousand million times | no end in 12 s | 500 after 26 ms, 24 MB |

Ordinary pages are answered as fast as before: 15,700–16,200 requests per second against 13,900–16,700, on one machine together with the load.

### The sitemap and robots.txt

A sitemap is a file about the site, not a page of it, and so is `robots.txt`. A page is computed from its address and its data and knows nothing of the site it is a page of. The server and the export have what both files need, the pages in the store and the address of the publication, and make them themselves. What a project sees of it is in [Routing](../spec/routing.md#the-sitemap-and-robotstxt).

- **Where it answers.** After a page, a redirect and a file of `public/` at the address, and only at an address of no SPA. So a project's own `/sitemap.xml` or `/robots.txt` comes first, whatever it is made of. A file of the sitemap, `/sitemap-<name>-<n>.xml`, is answered only while the project has no `/sitemap.xml` of its own: the store is asked for a page at that address, the skeleton for a redirect, the folder for a file.
- **Which pages.** Those of the routes of pages, without the page for missing addresses and the SPAs, less the pages that ask search engines not to index them. The pages of the routes without parameters go into one group, `pages`; every route with parameters is a group of its own, named after the route. A group takes a file for every 50,000 pages, in the order of their addresses.
- **`noindex`.** When an update writes the record of a page or of a shared block, it reads the markup of the record for `<meta name="robots">` with `noindex` or `none`, and notes the answer in the same row. It reads the bodies of the blocks besides what they give the head: a component shown inside `<svelte:head>` gives its body to the head, and Google heeds the tag [in the body of a page too](https://developers.google.com/search/docs/crawling-indexing/robots-meta-tag). Markup without the word `robots` is passed over, at half a microsecond a record of the catalog; the rest is read with the tokenizer of `golang.org/x/net/html`.
- **What a layout or a component closes.** Both are shared blocks, kept once for all the pages that show them. The server starts from the shared blocks whose rows say `noindex` and walks `shows` up to the pages, however deep. What stands around the records of a page, `src/document.html` and the HTML the host adds to its route, is read at the request.
- **Nothing is kept.** The index counts the pages of every route, and a file takes the addresses of its own, both from the index `page_route` of the store, which has the route, the address and the mark of a page. No record is read. A file of the sitemap cannot differ from the site that the same state of the store shows, and an update costs what it cost without a sitemap.
- **`robots.txt`** is made without reading the pages: robots ask for it before anything else, and Google [stops crawling a site](https://developers.google.com/search/docs/crawling-indexing/robots/robots_txt) whose `robots.txt` answers with an error of the server. It names the sitemap when the site has routes of pages that neither the document nor the host closes. If the pages themselves or a layout close every one of them, the line stays, and `/sitemap.xml` answers 404.
- **Limits.** A request reads 16 MB of addresses at most and has the 2 seconds of any request. The addresses are escaped as addresses and then as XML. A page that its route could not give is an error: only a store that Shugo did not make has one.
- **Export.** With `-site`, the export writes the same files, each unless the project has its own, compares them with what is there, and lists them under `about` in `.shugo-export.json`; a file of the list that it no longer makes is removed. Without `-site` it writes none, removes those it wrote before, and reports under `unaddressed` which of `sitemap.xml` and `robots.txt` it left out.

Measured on December 10, 2026, on the catalog of 100,000 products, 104,202 pages, with `shugo serve` on the same machine as the load: the catalog as it is; with every second product closed by a tag in its page; and with the same products closed by a component that takes the title of the product, so that there is a shared block for each.

| Request | Nothing closed | 50,000 closed by the page | 50,000 closed by a component |
| --- | ---: | ---: | ---: |
| `/robots.txt` | 1 ms | 1 ms | 1 ms |
| `/sitemap.xml`, the index | 20–39 ms | 22–26 ms | 276–345 ms |
| `/sitemap-pages-1.xml`, 2 pages | 1 ms | 1 ms | 254–263 ms |
| `/sitemap-products-slug-1.xml`, 50,000 pages, 3.5 MB, 142 KB compressed | 63–65 ms | 99–135 ms | 351–405 ms |
| `/sitemap-products-slug-2.xml`, the next 50,000 | 98–104 ms | | |

A product page takes 0.9 ms. Building the site and updating it took what they took without the marks and the index: 19.8–20.3 s, 31–39 ms for one price. A product added took 0.51–0.61 s instead of 0.56–0.66 s: the pages of a route that is listed again are read from the same index. The store grew by 1.7%.

### Export

`shugo export` writes the site in the same layout as SvelteKit's prerendered pages. It writes `/about` to `about.html`, `/blog/2` to `blog/2.html`, `/` to `index.html`, and the fallback page to `404.html`. It includes files from `public/` and `_assets/` alongside them. Static hosts can serve `/about` from `about.html`. For nginx, use `try_files $uri $uri.html =404`. Module routes retain their file paths, so `/feed.xml` becomes `feed.xml` and `/api/jug.json` becomes `api/jug.json`. Export derives the output name from the route number stored with each record.

Export copies each SPA document to its fixed screen paths. When the host serves the exported `404.html` as its fallback, that page can open the SPA at a parameterized path. [SPA export](spas.md#export)

Export resumes from the previous run. Its `.shugo-export.json` manifest records the store and version exported, copied files with their source size and modification time, and the module-generated files in `files`. On the next export from the same store, it does the following.

- Regenerates pages whose own record changed after that version, as well as pages that use a changed shared block directly or indirectly. It finds them through the version indexes and the `shows` table.
- Deletes files for pages that disappeared after that version. The `gone` table retains each removed page's URL and route, so export can delete the correct path, such as `about.html` or `feed.xml`.
- Copies only assets whose source size or modification time changed.

The work scales with the changes. Updates already write a version with every changed record, which supplies the information export needs.

With no manifest, export writes all pages and leaves existing files in place. If the manifest refers to a different store or predates a full rebuild, export regenerates all pages. It deletes `.html` files that are neither site pages nor copied files, along with previously exported file routes the site no longer produces. It leaves other files and dot-prefixed directories alone and skips rewriting files whose contents are unchanged.

The November 22, 2026 benchmark used Bun and ext4 with 100,000 products and 104,202 pages. It ran `shugo update` and then `shugo export` after each change.

| Change | Pages with changed HTML | Update | Export |
| --- | ---: | ---: | ---: |
| First export to an empty directory | All | — | 3.5 s |
| No changes | 0 | 28 ms | 6 ms |
| One product price | 7 | 31 ms | 7 ms |
| Prices of 20 products | 70 | 37 ms | 14 ms |
| Delete the last product and remove its file | 88 | 0.43 s | 23 ms |
| Rename the featured product in the shared header | All | 0.13 s | 4.4 s |
| Add a product and update the navigation counts | All | 0.49 s | 4.5 s |

On November 21, 2026, pages were still assembled from value tapes using the template skeleton. Initial export took 5.0 s and export after a header change took 8.2 s. Assembling rendered HTML fragments almost halves the export time after that header change.

After 21 changes, the incrementally exported directory matched an export of the same database into an empty directory file for file.

Before November 21, 2026, export generated all pages to compare the HTML with files on disk. That took 7 s after any change.

- A change visible on every page rewrites every file in about 4.5 s. `shugo serve` shows the same change on the next request.

### Development mode

`shugo dev` keeps a site of its own in `_dev/`: the compiled project, the store, the search indices, and a copy of the data of `data/`. It brings that site up to date with the project files and its data, starts the server, and watches for changes. It never writes to `_build/`, so the site that is built stays as it was, and `shugo build` and `shugo update` may run beside it. A change to project sources, including the default document and SPA documents, recompiles the project and evaluates all pages. A database change evaluates the readers of the changed data. Other changes, such as changes in `public/`, require no evaluation. After each update, open browser pages reload. The server inserts a script after the page content at `%shugo.body%`, and the script listens on `/_shugo/live` with `EventSource`. If a build fails, the server reports the error and continues serving the last successful build.

The server also answers at `/_shugo/status` with the [status](../spec/cli.md#status) of the site as JSON: the errors and warnings at their places in the files, and the pages and SPA screen patterns on request. Before it answers, it brings the site up to date with the files and the data as they are at that moment. Updates requested by the watcher and by status requests run one at a time. The server compares each file of the project by its size and modification time, and also by its content if it is small and changed within the last two seconds. It checks the compiled project against all its sources by content, including packages and files outside the project folder. It checks data through the change log, and a database file put in place of the one it holds open counts as changed data. If nothing has changed since an update failed with an error of the project, it returns that error without running the update again; other failures are retried. `shugo status` finds the server through `_dev/dev.json`. The server listens from the start, and every request waits until the first update ends.

Development mode takes its data itself when it starts and when the code of a table changes. Otherwise it takes it when it is asked to at `POST /_shugo/update`, which `shugo update -dev` does: the host that runs development mode decides when. [Data of development mode](../spec/cli.md#data-of-development-mode)

The [Live Reload proposal](proposals/live-reload.md) describes how development mode is to compile only what an edit touches, compute pages on request, and update open pages in place instead of reloading them.

### Performance

The November 22, 2026 benchmark used 100,000 products. The product page was 2.5 KB of HTML.

| Measurement | Result |
| --- | ---: |
| Assemble a product page from the store | 64 µs |
| Full HTTP request, eight clients in the same process, eight CPU cores | About 16,000 requests per second |
| Export all 104,202 pages | 3.5 s |

On November 21, 2026, the server delivered 16,000–18,000 requests per second with value tapes inside the records. An in-memory copy of the site delivered 33,000–39,000 requests per second before it was removed on November 20, 2026. [Catalog benchmark](../examples/catalog/README.md)

## Open questions

- For throughput beyond 16,000 requests per second, a cache in front of the server could store assembled HTML and invalidate URLs from the update report's list of changed pages.
