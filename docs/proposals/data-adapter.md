# Data adapter

How data from any source — a CMS, an API, files, another database — gets into the project database. The author of the project decided the scheme on 23 November 2026, and its core was done the same day: [Data loading](../../spec/data-loading.md#data-from-sources-data) says how to use it, and [Data adapter](../data-adapter.md) how it works. This proposal keeps the decisions and what is still to do.

Today any program fills the project database with plain SQL, as the catalog stand does, and Shugo does the rest itself: its triggers keep a journal of every row added, changed and removed, an update computes only what read the changed rows ([Change tracking](../change-tracking.md)), and it builds the indexes the queries of the pages need. The adapter adds one way of keeping the database in line with a source that every project shares.

## Decisions

The decisions of the author of the project, 23 November 2026, describe the original commands. The current `shugo build` syncs all adapter tables before compiling, and `shugo update` requires an existing compatible build. See the [command-line reference](../../spec/cli.md#choosing-a-command).

- **A stage of its own.** Data gets into the project database in a stage of its own, and pages only read it with `query`. Templates do not fetch from sources: updates would then come from many places in formats that would have to agree, pages would not show one state of the data, and every page would send its own request to the source.
- **No long-lived process.** Shugo has no process that lives on to receive requests and write the database: such a process is open to the internet with the keys of the source and the right to write the data, and it defeats serverless hosting. A sync runs, finishes and exits.
- **The sync code does not touch the database.** The database belongs to Shugo, and its layout may change. Shugo calls the code and writes what the code returns.
- **Two contours, two folders.** The site and the sync of its data are two contours: `src/` is the site, which is compiled, computed and goes to Go; `data/`, beside it at the root of the project, holds the tables, which the original `shugo update` ran in a process of their own.
- **A table is marked.** A file of `data/` whose name ends with `.table.ts` or `.table.js` is a table named after it, at any depth, as `.island.svelte` marks an island: `data/products.table.ts` is the table `products`. Everything else in `data/` is the tables' own: the code they share, under any name, and the files they read, beside them; folders group them as the project likes. Two files of one table are an error. Two tables that come from one request share a module, which runs once per update. A JSON file beside its table is imported, and an update reads it anew, since it bundles the tables every time.
- **The database is Shugo's.** A project with tables keeps its data database in `_build/data.db`, as it keeps the store. The setting `data` of `shugo.json` is called `database` and names a database that another program writes; the old name is an error that says so.
- **`all` and `since`.** A file exports two functions. `all()` returns all the rows of the table and is required. `since(moment)` returns only the rows changed after `moment`, a `Date`, and is optional. Every row has an `id`. A file that exports anything else but types is an error, so that a misspelt `sinse` does not pass unnoticed.
- **A list, or rows one at a time.** `all()` and `since()` return a list, which is enough for most tables, or give their rows one at a time when the table is too large to hold: an async generator that reads its source page by page, a generator, or anything `for await` walks, such as a stream or `iterate()` of SQLite. The generator is not required. Shugo writes every row as it comes and reads the journal a batch at a time, so an update of any size takes the memory of a page of the source, not of the table: a gigabyte went through Bun in 84 MB and Go in 56 MB ([Memory](../data-adapter.md#memory)). *Decided later the same day, "generators are fine", and accepted once the gigabyte was measured.*
- **A table with `since` carries dates.** Every row that either function of such a table returns has `updated_at`: by it Shugo remembers where the table stands, after `all()` too.
- **`deleted_at` deletes.** A row with `deleted_at` is a deleted row, from either function: Shugo removes it, and the column `deleted_at` is not kept. The field is optional. When a source does not tell of deletions, the rows it deleted go away with the next `all()`.
- **No `created_at`.** Shugo tells a new row by its `id`, and creating a record sets its `updated_at`. A function may still return `created_at` as an ordinary field for pages that show it.
- **Where the moment comes from.** With `-since last` it is the latest `updated_at` or `deleted_at` that the table has returned, less a minute. It is read by the clock of the source, so the clocks of the source and of the server need not agree, and a row that comes again unchanged changes nothing. `since()` filters in its own request to the source: `updated_at > moment`, and also `deleted_at > moment` when deleting a record does not change its `updated_at`.
- **No schema.** Shugo reads the kind of every column from the values, and a column whose values are of different kinds stops the update. The types of `query` are the rows that `all()` gives, without `deleted_at`. TypeScript cannot list the files of a folder, so Shugo writes these types into a small file of its own, a line per table, and keeps it current in `update`, `dev` and `check`. A function may still check the answer of its source with a schema library.
- **Removed adapter files.** When at least one adapter table remains, the next `shugo build` or `shugo update` without `-table` drops the tables whose adapter files were removed. Only tables registered by the adapter are eligible for removal.

The command:

- **`shugo update` syncs all tables by default.** After verifying that the build is current and compatible, a plain `shugo update` calls `all()` on every adapter table. Shugo removes rows absent from the returned list and reevaluates the content that read changed data. A project without adapters uses the existing database journal.
- **`-since` asks for changes.** `shugo update -since last` calls `since()` of every table that has it, with the moment Shugo remembers for the table; a table without `since()`, or one that was never synced, gets `all()`. A moment, `-since 2026-11-23T12:00:00Z` or `-since 1795435200` in seconds of Unix time, is given as it is: for repairs, such as reading the products of the last day again.
- **`-table` chooses the tables.** `shugo update -table products` syncs only the table of `data/products.table.ts`; several tables are given with commas, `-table products,categories`, or by repeating the option. The other tables are not touched. A name without a file in `data/` is an error that lists the tables there.
- **Build originally used the stored database.** The November 23 design let `shugo build` compile the project without access to adapter sources. The current `shugo build` calls `all()` on every adapter table first. *Since December 4, 2026, development mode keeps its own copy of the data, which it takes when it starts, again for a table whose code changes, and when `shugo update -dev` asks: [Data of development mode](../../spec/cli.md#data-of-development-mode).*
- **Large removals require `-allow-removal`.** An `all()` that would remove more than ten rows and more than half of its table rolls back the sync unless `-allow-removal` is set on `shugo build` or `shugo update`. Rows that `since()` gives with `deleted_at` are removed without the check. *Made with the sync, and kept as it was by the author of the project the same day.*
- **When to sync is decided outside Shugo.** Cron, CI, a webhook receiver, or a person runs `shugo update`, and `shugo update -dev` for development mode. A build or update waits for any build or update already running for the project.

*How the day went. The adapter was first the file `src/data.ts`: every function it exported was a table, and a function that took a parameter was incremental. The sync was a command of its own, `shugo sync`, which gave `since` by default and dropped it with `--full`. Then a sync became full by default, with `-since` for the changes. Then `shugo update` took the sync over: a sync always ended with an update, and an update without a sync had almost nothing left to do. Then the file became the folder `src/data/`, with `all` and `since` in every file, so that many tables are many files and no rule guesses the mode from the parameters of a function, and the code the tables shared lay in `src/lib/`. Last the folder left `src/` for the root of the project, `data/`, since the site and the sync are two contours; the code the tables share moved into files of `data/` whose names start with `_`, and the database, which was `data/site.db` and named in `shugo.json`, into `_build/data.db`. Then the tables were marked instead of what is not a table: a table is a file named `*.table.ts`, the names on `_` went, and the files a table reads came into `data/` beside it.*

The words of the author of the project, 20 November 2026, and a decision of 21 November; what 23 November changed is marked.

- The framework stores a copy of the project data in SQLite. It is a part of the architecture: a new state is compared with the copy, and the links between the data and the pages are built on it.
- The capabilities of SQLite are used fully in Shugo's own work: the comparison, the links, the journal. What page queries may ask of the copy is discussed separately.
- The adapter connects the project to any source and gives the data in one form: lists of records with a key. Which field is the key and which holds the date of change is said in the settings of the adapter. *Changed on 23 November 2026: the key is `id`, the date of change is `updated_at`, and there are no settings.*
- The adapter is a class, and the project writes a subclass of it. *Replaced on 23 November 2026: the adapter is the folder `data/`, a file for every table.*
- **Main mode.** The adapter loads the whole new set of data; what was changed, created and deleted is found by comparing it with the copy. *Holds: `all()`.*
- **Additional mode.** After a full load, point changes can be handed over by hand: new rows, changed rows, keys of deleted rows. *Replaced on 23 November 2026: changes come from `since()`, and deletions as rows with `deleted_at`.*
- Nested data, such as the variants of a product, is laid out by the author of the project: as a table of its own or as one field. The framework imposes neither. *23 November 2026: in a table with `since` a nested list is best kept as a field of its row. It changes together with the row, while a table of its own could not learn which of its rows were deleted.*
- Changes of the copy are found from the journal that its triggers keep, not from an obligatory `updated_at`. *Holds: `updated_at` serves the request to the source, not the comparison.*
- The adapter most likely runs from the command line.
- Shugo lays out the tables of the copy. The adapter says what data will come — the fields and their types, as a schema in TypeScript, probably on Valibot or Zod — and Shugo chooses the types of SQLite from it. *Replaced on 23 November 2026: there is no schema; the kinds of the columns come from the values, and the types of `query` from what `all()` returns.*
- A date that the adapter sends is kept as a date in the copy.
- Shugo builds the indexes of the copy itself: it knows all the queries of the project and the columns they search. The author of the adapter does not describe indexes.
- 21 November 2026: changes of data come through the adapter; a separate mechanism of partial reloading is not made.

## How it looks

```
data/
  cms.ts                  code the tables share: the project's own reading of its source
  categories.table.ts     the table categories
  products.table.ts       the table products
src/                      the site, which reads the tables with query
```

```ts
// data/categories.table.ts
import { cms } from "./cms"

// All the categories, every time: one that is not in the list is removed.
export async function all() {
  return (await cms("/api/categories")).map((c) => ({ id: c.id, title: c.title, position: c.position }))
}
```

```ts
// data/products.table.ts
import { cms } from "./cms"

const row = (p) => ({
  id: p.id,
  slug: p.slug,
  title: p.title,
  price: p.price_cents,
  category: p.category_id,
  variants: p.variants,
  updated_at: p.updated_at,
  deleted_at: p.deleted_at,
})

// All the products.
export async function all() {
  return (await cms("/api/products")).map(row)
}

// The products changed or deleted after the moment.
export async function since(moment: Date) {
  return (await cms("/api/products", { updated_after: moment, with_deleted: true })).map(row)
}
```

`cms()` is the project's own reading of its source: `fetch` with its address and key, page by page, with the parameters it is given. `updated_at` and `deleted_at` are a `Date` or text in ISO 8601, as the source gives them. Several sources are several modules of `data/`, or folders of them. A table points at another by `id`, as `category` does here, and a page puts them together with `join`.

A page reads the tables as before:

```ts
const item = query("products").where({ slug: page.params.slug }).first()
```

`query("products")` knows the fields from what `all()` of `data/products.table.ts` returns: `item.titel` and `query("prodcts")` are type errors, and `item.deleted_at` is not there.

Run `shugo build` before the first update and when project sources change.

```
shugo build                                      all() of every table, then compile and evaluate the entire site
shugo update                                     all() of every table, then reevaluate affected content
shugo update -table products                     only data/products.table.ts, all rows
shugo update -since last                         since() where a table has it, since the last sync
shugo update -since 2026-11-23T12:00:00Z         since() from this moment
shugo update -since 1795435200 -table products   the same in seconds of Unix time, one table
```

Once the site has a current build, cron can run incremental and full syncs. These entries assume `shugo` is on `PATH`.

```
# Ask for changes every five minutes.
*/5 * * * *  shugo update -since last /path/to/site
# Sync all rows nightly to pick up omitted deletions.
0 3 * * *    shugo update /path/to/site
```

### Values and columns

| Value in a row | In the database | What a page gets |
| --- | --- | --- |
| text | `TEXT` | text |
| number | a number | number |
| `true`, `false` | 1, 0 | `true`, `false` |
| `Date` | `TEXT` in ISO 8601 | `Date` |
| object or list | `TEXT` with JSON | object or list; reading it reads all of it |
| `null`, or no field | no value | `null` |

SQLite has no type for dates: a date is kept as text or as a number, and its date functions take both. Text in ISO 8601, `2026-11-20T10:30:00.000Z`, compares and sorts as text, reads by eye, and works with `date`, `strftime` and `unixepoch`.

## Proposal, pending approval

### Done, pending approval

On 23 November 2026, the same day as the decisions, `shugo update` learnt to sync the tables of `data/`, as [Data adapter](../data-adapter.md) describes: bundled by esbuild and run in a process of their own; rows checked and laid into a staging database; applied in one transaction, only the rows that differ, so the journal gets exactly the changes; `-since`, `-table`, `-allow-removal`; a lock, so that two updates do not run at once. A full list that would remove more than ten rows and more than half of a table stops the update unless `-allow-removal` lets it; the author kept it as it was: see the decisions. The rows one at a time and the journal read a batch at a time, done later the same day, the author accepted: see the decisions.

The examples catalog, search and inside take their data the way sites will: each has a source of its own — the database of a shop with `updated_at` and `deleted_at`, JSON files — and `data/` reads it. The catalog stand changes the shop's database and runs `shugo update -since last`. With 100,000 products, all 21 changes computed what they should, and the site exported step by step matched the one built from scratch, file for file ([results](../../examples/catalog/README.md#results)).

### Still to do

- **Forgetting a table's moment when its code changes.** When the file of a table changes, or a module it imports, as esbuild tells, Shugo forgets the moment of that table, and the next `-since last` calls its `all()`: rows synced before may lack a field the new code gives.
- **A page that imports `data/`** for more than its types is an error of the build: pages read the tables with `query`.
- **`query` gives back what the table gave:** `true` and `false`, `Date`, objects and lists. It gives 1, 0 and text now.
- **The types of `query` from `data/`**, in a file of types Shugo writes, a line per table. Checked with TypeScript 5.9.3: with the file, `query` knows the tables and their rows; without it, as in a project without tables, any table and any row pass. The package `shugo` finds it through a path that falls back to its own file of no tables. `Rows` takes the row out of a list, a promise of one, a generator and an async generator alike.

  ```ts
  // written by shugo
  type Rows<F extends (...args: any) => any> =
    Awaited<ReturnType<F>> extends AsyncIterable<infer Row> | Iterable<infer Row> ? Omit<Row, "deleted_at"> : never

  export interface Tables {
    products: Rows<typeof import("../../data/products.table").all>
  }
  ```

- **Bundles that do not change are not built again.** esbuild builds the tables at every update, a few milliseconds that an update without changes could save.

### Around the update

A receiver of webhooks, when a project has one, is best a doorbell, not a parcel: it runs `shugo update -since last`, and the update reads the source itself, with its own keys, taking no data from the request. A forged webhook causes at most an empty sync, and webhooks that come late or twice change nothing. The receiver holds neither the keys of the source nor access to the data.

Between runs, keep the build artifacts and data database on disk or in the CI cache. If they are lost, run `shugo build` to fetch all adapter data and recreate the site before resuming scheduled updates.

### Measured on a prototype

Before the sync was done in Shugo, prototypes of 23 November 2026 ran the scheme against a small stand-in for a CMS, on Node, with the real `shugo update`: first with a single `src/data.ts`, then with the folder `src/data/`, `all` and `since`. Both gave the same results.

| Change in the CMS | What the table returned | What happened to the site |
| --- | --- | --- |
| None | nothing new | nothing computed, 2–3 ms |
| A price | 1 row | `/` and `/products/jug` computed |
| The stock of a variant, in a field of the product | 1 row | only `/products/jug` computed |
| A product deleted | `{ id, deleted_at }` | `/products/dish` removed |
| A product deleted without a trace | nothing | removed by the next `all()` |

- A changed price made one line in the journal; a sync that got the same rows again made none.
- An update that finds no changes took 0.15–0.2 s on Node: 0.11–0.13 s to call the tables and lay out their rows — Node starting, the modules loading, the requests — about 30 ms to apply them, the step Go would do, and 10 ms to compute.
- `-table products` called only `products`; a misspelt export, a row without `updated_at` in a table with `since`, and a name without a file stopped the update with a message.
- The full load measured on 20 November 2026 holds for the comparison: the 950,686 records of the catalog stand, 100,000 products in seven tables, were written to a staging database in 1.6–1.7 s on Bun and compared by SQLite in 1.9–2.1 s. The journal got exactly the 40 rows that differed, and nothing when nothing had changed. That is about 3.5 s per million records, not counting reading the source.

### Indices

An index needs a query that searches for rows by column values or takes them in column order. What exactly searches for and how to organize each project request, Shugo learns when the request is first set, and then builds an index: first the columns that are searched for, then the order columns. You don’t need an index for a key and a unique column: it already exists.

Why it is necessary, measured on the example of a store without indexes, except for keys: the first assembly 1,000 Goods 0.7 s instead of 0.2 s, 2,000 — 1.9 s instead of 0.4 s, 5,000 — 11 s instead of 0.7 s. Time grows as a square of the number of records: each page takes the whole table. The data generator of the index stand does not create, except for the keys and the address of the goods: the rest builds Shugo.

This is done and works without an adapter:

- JS base only reads, so asks for the index from Go and waits for an answer. Go builds an index if there is no suitable one: a key, a unique column, an index made by hands, its former.
- On the example of the store eight indexes are built. On 100,000 products this is 0.8 s - once per base; the first assembly with them is 14.6 s on Bun, 22 November 2026 year ([README booth](../../examples/catalog/README.md#results)).
- An index for a query with an order ending in a table key, and strings with the same order value going along the key. Otherwise, the new index would change the order of the rows on a page that is already computed.
- To see the new index, JS starts reading the database again. If at this time the database is written, the page can show two data states; the next update corrects this because the journal space is remembered before reading.
- Indices that are no longer needed by any query are not removed.

The scheme has changed the database tables have changed. The journal can not say what has changed in the data, and the site is calculated as a whole; this is how the database works now.

### Libraries without synchronous option

Page is calculated without waiting: `await` is not in its code. A library that can only wait Markdown parsing with plugins, API query, code highlighting cannot be called for each page. Its place is a table of `data/`: it waits as long as necessary, and puts the finished HTML articles in the database, the answer is API, the data is analyzed. What you need once for the entire calculation, for example, created a backlight, you can wait at the top level of the module from `src/lib/` or `<script module>`. The author of the project postponed the question whether this is enough, here 22 November 2026 year; advice - enough.

Another way is to allow `await` in the page itself, in `<script>` and in the markup. The author of the project postponed it, 23 November 2026. What is clarified:

- Svelte 5.59.1 can render with expectation, but under the flag of `experimental.async`, it is by default off: it is still an experiment of Svelte.
- Server output in this mode is different. The server output holds the page sliced into blocks, a separate render of common blocks and snippets, and the islands programs that Go performs.
- The account that the page read from the database is based on the fact that the page is considered in a row, without pauses. After waiting it would have to be restored, otherwise the reading will be written to the wrong page.
- `await fetch(…)` in the page will cease to be an assembly error: a page with data past the database will silently become obsolete.
- No waiting calculation faster. Measurement of 21 November 2026 years, the first assembly of the store on 100,000 products: on Bun 7.41–7.44 s vs 7.50–7.75 s with waiting, on Node 9.66–9.82 s vs 10.88–11.46 s.

It is worth returning to this when you need a library that has only an asynchronous call and which you need to call for each page.

## Open questions

- What page queries may ask of the database. Shugo tracks its own query builder exactly; raw SQL could be tracked only roughly, by tables and columns. Pages ask through `query` only.
- Ready modules that the tables of `data/` import to read common sources: Markdown and JSON files, SQL databases, well-known CMSs.
- A source that is itself an SQL database: whether it can do without a copy, with the journal kept in it.
- Images from the source: a table downloads them into the project along with the data ([Images](images.md)).
- Whether the adapter is the next big step. Advice: yes; without it, data reaches the database through each project's own scripts.
- What is done of the sync waits for the approval of the author; what is still to do, above, for the decision.
