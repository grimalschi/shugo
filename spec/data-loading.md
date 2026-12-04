# Data loading

The document describes where the data for pages comes from and when they are loaded.

## Decisions

- Data gets code on TypeScript in `<script>` files `.svelte`.
- Your data can load pages, layouts and components.
- The framework is not tied to a data source: it can be a database, file or someone else's API. What has changed is determined by comparison, not tracking the source.
- While each update, the process starts anew and loads all the data; then the result is compared to the past. *Replaced by solutions from 20 November 2026 year:* update recognizes changes from the database log and calculates only what they touched - [Change tracking](../docs/change-tracking.md#decisions).
- Updating part of the data on signals from sources is a good idea for the future. *Updated 21 November 2026 year:* point data changes bring adapter — [proposal](../docs/proposals/data-adapter.md). *Changed on 23 November 2026:* a table of `data/` with a function `since(moment)` returns only the rows changed after the moment, and deleted rows with `deleted_at`.
- The framework stores a copy of the project data in SQLite; data from the source brings an adapter to it: [Data adapter](../docs/proposals/data-adapter.md). *23 November 2026:* the adapter is the folder `data/` beside `src/`; every file in it is a table named after the file, its `all()` returns the rows, and `shugo update` writes them before it computes the pages. Done the same day: [Data from sources](#data-from-sources-data). The decisions and how the day went are in the [proposal](../docs/proposals/data-adapter.md#decisions).
- A table returns its rows as a list, which is enough for most tables, or gives them one at a time when it is too large to hold: an async generator that reads its source page by page, a generator, or anything else `for await` walks. `shugo update` writes every row as it comes and reads the journal a batch at a time, so an update of any size takes the memory of a few rows, not of its tables. Decided and accepted by the author of the project on 23 November 2026: [Data from sources](#data-from-sources-data); measured with a gigabyte in [Data adapter](../docs/data-adapter.md#memory).
- An `all()` that would remove more than ten rows and more than half of its table stops the update before anything is written, and the site stays as it was: a source that answered with nothing, or with its first page only, is likelier than one that lost its records. `-allow-removal` lets such a removal through. Rows that `since()` gives with `deleted_at` are removed without the check. Kept as it was by the decision of the author of the project on 23 November 2026.
- Pages are calculated without waiting: `await`, `getStaticPaths` synchronous is not in the code of pages and components. The wait is left from the first version, where the code itself loaded data over the network. 21 solved on November 2026 year.
- `await` at the top level `<script module>` is also prohibited - intentionally, until you see where the wait is needed: so are the data that go past the base (the decision of the author of the project 22 November 2026 years). *Cancelled by the decision of the author of the project 23 November 2026 year: at the top level `<script module>` and site modules `await` again works.*
- The query constructor remains as it is; a new one is added as needed, and the first in line is to track the links between tables (21 solution of November 2026 year).

## Implemented, pending approval

### Data comes from the project database

Pages, layouts, components, `getStaticPaths` and `GET` modules functions among pages read data only from the SQLite database of the project: `_build/data.db`, which the tables of `data/` fill, or the database that a program writes and `shugo.json` names: `{ "database": "site.db" }`. Read via `query` from the `shugo` module: `import { query } from "shugo"`. The request responds immediately: SQLite works in the same process, and in Bun, and in Node its interface is synchronous.

Each answer line remembers which columns are read in the page code, in the template, in the functions to which it was passed, in the components. It depends on what is calculated after changing the line: [Change tracking](../docs/change-tracking.md).

The page renders Svelte in the same process JS, where its code and queries are executed. In Go, only the finished HTML, sliced into blocks, leaves only: [Blocks](../docs/blocks.md).

### Where to ask

| What you need | Where to ask |
| --- | --- |
| Single page data | in the page code, according to its parameters from the address |
| Data that shows many pages, such as a product card | in a component with simple parameter: `<ProductCard id={row.id} />`. It is calculated once for each product |
| Data shared across all pages: menus, settings | in a component without parameters: it is calculated once |
| Route pages list | in `getStaticPaths`; it is better to return only `params`, and the page will take the data itself |

The function from the module in `src/lib/` can also ask the base: `query` is imported from the module `shugo` in any file. The query belongs to what is being calculated, a page or common component that called the function. At the top level of the module, the request is an error: nothing is calculated there yet.

### Data from sources: `data/`

The data of a site usually lives somewhere else: in a CMS, an API, files, the database of a shop. The folder `data/`, beside `src/`, syncs it: every file of `data/` whose name ends with `.table.ts` is a table of the data database, named after the file, and reads its source. The site and the sync are two contours: `src/` is compiled, computed and served; `data/` only runs in `shugo update`, in a process of its own.

```ts
// data/products.table.ts: the table products
import { cms } from "./cms"

const row = (p) => ({ id: p.id, slug: p.slug, title: p.title, price: p.price_cents, updated_at: p.updated_at, deleted_at: p.deleted_at })

// All the products.
export async function all() {
  return (await cms("/api/products")).map(row)
}

// The products changed or deleted after the moment.
export async function since(moment: Date) {
  return (await cms("/api/products", { updated_after: moment, with_deleted: true })).map(row)
}
```

- `all()` is required: it returns every row the source has. `since(moment)` may be left out: it returns the rows changed after `moment`, a `Date`. A file exports these two and types only; anything else is an error, so that a misspelt `sinse` does not pass.
- The rows come as a list, which is enough for most tables, or one at a time, which a table too large to hold needs: an async generator, `async function* all()`, yields them as the source gives them, page by page, and so may a generator or anything else `for await` walks, such as a stream or `iterate()` of SQLite. `shugo update` writes every row as it comes, so a table of millions of rows takes the memory of a page of its source; a list lies in memory whole.
- A row is a plain object with an `id`, a text or a number, unique in the table. Its fields are the columns: text, numbers, `true` and `false`, `Date`, objects and lists. A column holds one kind of value in all rows; a row without a field leaves the column empty. No schema is written: the kinds come from the values.
- A row with `deleted_at` is a row the source deleted: the table loses it, and the column `deleted_at` is not kept. In a table with `since()`, every row of both functions has `updated_at`.
- A table is a file named `*.table.ts` or `*.table.js`, anywhere in `data/`; two files of one table are an error. Everything else there is the tables' own: the code they share, under any name, `data/cms.ts`, and the files they read, beside them. Folders group them as the project likes, by source or otherwise. Two tables that come from one request share a module: it runs once per update. The pages never import `data/`; they read the tables with `query`.
- A JSON file beside its table is simply imported, `import products from "./products.json"`: the update bundles the tables anew every time, so the import reads the file as it is then, and only the rows that differ reach the database.
- The files run in Bun or Node, the `runtime` of the project, in a process of their own and in the folder of the project, so `readFileSync("source/items.json")` reads a file beside it. They may wait: `await fetch(…)` is at home here. Keys of a source come from the environment.

A table too large to hold yields its rows:

```ts
// data/orders.table.ts: every order, a page of the API at a time
export async function* all() {
  for (let page = 1; ; page++) {
    const orders = await api("/orders", { page })
    if (orders.length === 0) return
    yield* orders.map(row)
  }
}
```

`shugo update` calls the tables first, then computes the pages:

```
shugo update                                     all() of every table; then the site
shugo update -since last                         since() where a table has it: what changed since the last update
shugo update -since 2026-11-23T12:00:00Z         since() from this moment, or -since 1795435200 in seconds of Unix time
shugo update -table products,categories          only these tables, by commas or by repeating the option
```

- Without `-since`, every table gives all its rows: new ones are added, changed ones changed, and a row it does not give is removed. With `-since`, a table that has `since()` gives only its changes; a table without it, or one never synced, gives all its rows.
- `-since last` is the latest `updated_at` or `deleted_at` the table has given, less a minute, by the clock of the source: a row that comes again unchanged changes nothing. A moment given to `-since` goes to the tables as it is, for repairs.
- Only the rows that differ from what the data database holds are written, in one transaction, so the journal gets exactly the changes and the update computes only what read them. A failure of a table, or a row that breaks the rules, leaves the data and the site as they were.
- An `all()` that would remove more than ten rows and more than half of a table stops the update: a source that answered with nothing is likelier than one that lost its records. `-allow-removal` lets it.
- A file of `data/` that is removed takes its table with it at the next update of every table.
- `shugo build` does not call the tables: it computes the site from the database as it is.
- `shugo dev` keeps a site of its own in `_dev/`, with its own copy of the data, `_dev/data.db`. When it starts, a table whose code gave the rows of `_build/data.db` is copied from there, and every other table gives `all()`. A table whose code changes gives `all()` again. Otherwise `shugo update -dev`, or `POST /_shugo/update` at its address, has it take the data again, with the options of `shugo update`. `shugo status` tells how that site stands. [Data of development mode](cli.md#data-of-development-mode)
- When to update is decided outside Shugo: cron, CI, a receiver of webhooks or a person runs `shugo update`, or `shugo update -dev` for development mode. An update that starts while another runs waits for it.

The tables write into `_build/data.db`, the data database of the project, Shugo's own as the store is: only `shugo update` writes it, and when it is lost, the next update fills it again from the sources. Development mode writes its own copy, `_dev/data.db`. A project whose database another program writes names it in `shugo.json`, `{ "database": "site.db" }`: its changes reach the pages through the journal the same way, and tables of `data/` may write into it too, as long as the program leaves their tables to `shugo update`. How the update syncs is in [Data adapter](../docs/data-adapter.md).

### Data from other locations

What was read from outside the database -- a file at the time of computing, a network, a value that the module stored between pages -- does not track changes: `shugo update` will not notice them. `shugo build` will compute and reread them, and `shugo update -check` will name the pages that depend on them.

The file can be imported: `import posts from "../../data/posts.json"`. Then it becomes part of the compiled code, and after changing it, the project is compiled again. `shugo update` does it himself. A table of `data/` that reads the file is the better way for data: then a change of it computes only what read the changed rows.

### Without waiting

Svelte compiles templates without `experimental.async`: page render is synchronous. Pages and common blocks are calculated one at a time. `await` in a `<script>` page or component is an assembly error: instead of reporting Svelte about `experimental.async`, Shugo explains that the page is computed without waiting. Asynchronous `getStaticPaths` or `GET` is also a hint error.

What is expected and done once, for example, creating a code highlight, is expected at the top level of `<script module>` or a module from `src/lib/`, and the page calls ready in synchronous. The code waits for one time when it loads, until the first page. The data received in this way over the network is a reading past the database: updating them does not track them.

What it gave:

- reading past the base via `await fetch(…)` in the page is an assembly error, not a page that silently becomes obsolete;
- the line left in the module can always be caught: pages do not interleave;
- first store assembly on 100,000 products, measured 21 November 2026 year: calculation on Bun 7.41–7.44 s instead of 7.50–7.75 s, on Node 9.66–9.82 s instead of 10.88–11.46 s; on updates from several pages of difference is not visible
- the framework code is simpler: there is no pool of 32 pages and `AsyncLocalStorage`.

What is lost: a library without a synchronous option cannot be called for each page. Its place is a table of `data/`, the [data adapter](../docs/proposals/data-adapter.md), which prepares the data before the pages are computed, or the top of a module.

### What is worth knowing

- Page code is executed for each page, component code is executed for each display. Exceptions are common blocks and layouts: a common block is executed once for each set of parameters, a layout is executed once per site or, if reading the address, for each page.
- Modules from `src/lib/` and `<script module>` are performed once per calculation.
- Creating `Intl.NumberFormat` and similar objects is expensive. You need to create them once in the module, not every call: at the stand, this accelerated the calculation threefold.

- Time and random numbers (`Date.now()`, `Math.random()`) do not calculate anything themselves: a page is calculated only when what it read from the database has changed. But when it is calculated for another reason, the value is different and the page is considered changed, and neighboring pages show the time of their calculation. Whether to take time from the data, decides the author of the site: Shugo does not prohibit this (the decision of 22 November 2026 year).

## Open questions

- Libraries without a synchronous version: whether the top of the module and adapter is enough is postponed in [proposal for an adapter](../docs/proposals/data-adapter.md#libraries-without-synchronous-option). There is also postponed waiting in the page itself - Svelte render with `experimental.async` (the decision of the author of the project 23 November 2026 year).
