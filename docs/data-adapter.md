# Data adapter

How `shugo update` brings the data of a project's sources into its data database: `_build/data.db`, or the database `shugo.json` names with `database`. [Data loading](../spec/data-loading.md#data-from-sources-data) says how to use it, and the [proposal](proposals/data-adapter.md#decisions) holds the decisions of 23 November 2026 and what is still to do.

## Decisions

- **A list, or rows one at a time.** A table returns its rows as a list, which is enough for most tables, or gives them one at a time when it is too large to hold. `shugo update` writes every row as it comes and reads the journal a batch at a time, so an update of any size takes the memory of a few rows: [Memory](#memory). Accepted by the author of the project on 23 November 2026, once a gigabyte was measured.
- **A source that answered with nothing does not empty a table.** An `all()` that would remove more than ten rows and more than half of its table stops the update before anything is written, and the site stays as it was: a source that answered with nothing, or with its first page only, is likelier than one that lost its records. `-allow-removal` lets such a removal through. Rows that `since()` gives with `deleted_at` are removed without the check. Kept as it was by the author of the project on 23 November 2026: [Failures](#failures).

## Implemented, pending approval

### Stages

An update of a project with `data/` runs these stages, then computes the pages as any update does.

1. **Lock.** The update holds an exclusive transaction of SQLite on `_build/update.lock`. An update that starts meanwhile says that it waits, and waits. The lock is the same on every system Shugo is built for and goes with the process that holds it.
2. **Tables.** Every file of `data/`, the folder beside `src/`, whose name ends with `.table.ts` or `.table.js` is a table named after it, at any depth. Everything else in `data/` is the tables' own: the code they share and the files they read. A name is letters, digits and `_`, starting with a letter; two files of one table are an error that names both. `-table` chooses some of them.
3. **Moments.** `-since last` reads `_shugo_adapter` in the data database: for every table, the latest `updated_at` or `deleted_at` it has given. The moment is that, less a minute. A moment given to `-since`, in ISO 8601 or seconds of Unix time, goes to every chosen table as it is.
4. **Bundle.** esbuild bundles every chosen file into `_build/data/<table>.mjs`, as it bundles the code of the pages: TypeScript loses its types, `@/` stands for `src/`, the project's own modules come inside, and packages of npm and the modules of Node and Bun stay imports, found in `node_modules` when the bundle runs.
5. **Call.** The runtime of the project runs `_build/data/run.mjs` in the folder of the project, in a process of its own, with `SHUGO_ADAPTER` naming a plan: the tables, their bundles and moments, and where to write. For every table it calls `since(moment)` when there is a moment and the file exports `since`, and `all()` otherwise. It walks the rows as they come, checks every one and lays it into a staging database, `_build/data/staging.db`, which keeps no journal: a table with a column for every field, of the kind its values have, and the keys of rows that came with `deleted_at`. What came of every table, or what went wrong, goes to a result file for Go.
6. **Apply.** Go attaches the staging database to the data database and applies it in one transaction. A missing table is made as the staging table is, keyed by `id`; a column the rows bring for the first time is added. A table that gave all its rows loses the rows it did not give; a table that gave changes loses the rows that came with `deleted_at`. Then the rows that differ are written, and the new ones added. The rows that differ are found from the staging table and looked up in the data database by their key, so a few changed rows cost a few lookups whatever the size of the table. The latest `updated_at` or `deleted_at` of every table goes to `_shugo_adapter`, with the hash of the bundle that gave all its rows; a table that gave nothing keeps its moment. An update of every table also drops the tables whose files are gone.
7. **Compute.** Only rows that differ were written, so the journal the triggers keep holds exactly the changes, and the update computes what read them ([Change tracking](change-tracking.md)). It reads the journal a batch at a time: a thousand rows, or fewer when they take 8 MB as they were and as they are.

### Where the database lies

A project with tables keeps its data database in `_build/data.db`, Shugo's own as the store is: only `shugo update` writes it, and when `_build/` is lost, the next update fills it again from the sources. A project whose database another program writes names it in `shugo.json` with `database`, and the tables of `data/`, if it has any, write into that one.

Development mode keeps a copy of its own, `_dev/data.db`, and never reads or writes `_build/data.db` but to copy it. The same steps fill it: when development mode starts, again for a table whose bundled code changes, and when `shugo update -dev` asks. `_shugo_adapter` keeps, beside the moment of every table, a hash of the bundle that gave all its rows, `code`: when development mode starts, a table whose code is the same in `_build/data.db` comes from a copy of that database, made with `VACUUM INTO`, and the others give `all()`. A table that gave changes with other code than the one that gave its rows has no `code`, since its rows mix the two. [Data of development mode](../spec/cli.md#data-of-development-mode)

### What a table may give

`all()` and `since()` return the rows as a list or a promise of one, or give them one at a time: an async generator, a generator, or anything else `for await` walks. A list and a generator are walked without waiting between rows. The JavaScript side checks every row before anything is written:

- a row is an object with an `id`, a text or a number, which no other row of the table has;
- a column holds one kind of value in all the rows the table gives: text, a number, `true` or `false`, a `Date`, or an object or a list;
- in a table that exports `since`, every row of both functions has `updated_at`;
- `updated_at` and `deleted_at` are a `Date` or text that `Date` reads;
- a file exports `all`, and `since` if it gives changes, and nothing else.

| Value | Column | Kept as |
| --- | --- | --- |
| text | `TEXT` | the text |
| number | `NUMERIC` | the number |
| `true`, `false` | `INTEGER` | 1, 0 |
| `Date` | `TEXT` | ISO 8601 |
| object or list | `TEXT` | JSON |
| `null`, `undefined` | the column of the row is empty | no value |

`query` gives back what the column keeps: 1 and 0, the text of a date, the text of JSON. Giving back what the table gave is still to do.

### Failures

A table that throws, even after many rows, a row that breaks a rule, and an `all()` that would remove more than ten rows and more than half of its table each stop the update before the data database is touched; the message names the file and the row. `-allow-removal` lets such an `all()` through. When computing the pages fails after the apply, the new data stays in the database and the site stays as it was: the journal keeps the changes, and the next update computes them.

### The report

In words, the update tells on its standard error what every table gave and what of it changed:

```
data from data/ in 100 ms
  products since(2026-11-23T18:59:20.808Z): 1 row; 0 added, 1 changed, 0 removed
  shop all(): 1 row; nothing changed
```

With `-json`, the report of the update carries the same under `sync`: the time, and for every table its name, the call, the rows and deleted rows it gave, and the rows added, changed and removed, with the tables dropped.

### Memory

*Accepted by the author of the project on 23 November 2026.* An update of any size takes the memory of a few rows, not of its tables:

- The JavaScript side holds one row at a time, and the table holds what it has read of its source: a list lies in memory whole, while rows a table yields one at a time are written as they come.
- The staging database is a file, and the apply is SQL that SQLite runs over the two files.
- The journal is read a batch at a time. Of every batch the update keeps the pages and shared blocks that read its rows, and which columns of every table changed.

Measured on 23 November 2026 with a table of a million rows of about a kilobyte, a gigabyte in all, that an async generator gives a thousand at a time, as pages of an API would come; on Bun, the peak memory of each process:

| Update | Bun | Go | Time |
| --- | --- | --- | --- |
| the first | 84 MB | 53 MB | 24 s |
| `all()` again, nothing changed | 84 MB | 37 MB | 17 s |
| `all()` again, every row changed | 84 MB | 56 MB | 77 s: 46 s of sync, 30 s of computing |
| `-since last`, 1,000 rows changed | 38 MB | 36 MB | 0.2 s |

Before, a table had to return a list, and the same gigabyte took 6.7 GB in Bun; Go read every change of the journal at once, 1.46 GB for 200,000 changed rows, which now take 47 MB. With batches of ten thousand rows Go took 140 MB on these rows, and a batch grows with the size of its rows, so a batch also ends at 8 MB. On Node the JavaScript side took about 230 MB at a quarter, one and two gigabytes, and with its heap held to 48 MB it still went through two gigabytes. In the catalog stand of 100,000 products, reading the shop's database with `iterate()` instead of `all()` took the JavaScript side from 355 MB to 70 MB.

Of the 17 s of an update that found nothing new, the JavaScript side took 12: the table made its rows in 2.8 s, the checks took 1.2 s, and SQLite wrote the gigabyte into the staging database in about 7.5 s. Go compared it with the data database in 4.3 s. When every row changed, Go read the journal at about 20 µs a row, half of it decoding the rows from JSON. The update after such a change first drops the journal that its predecessor read, about a second for a million rows.

### Measurements

The catalog stand of 100,000 products took its data from the shop's own database on 23 November 2026, on Bun ([results](../examples/catalog/README.md#results)):

- the first update synced 950,692 rows of seven tables in 5.6 s and built the site in 15.9 s;
- after a change, `shugo update -since last` synced in about 0.1 s and computed what it computed before the adapter: a price, 100 ms of sync and 30 ms of computing; the whole command, 140 ms;
- an update that found nothing new took 139 ms in all.

The first version wrote the rows that differ with `UPDATE … FROM`, and SQLite walked the whole table for it: an update that found nothing new synced in 250 ms on the same stand. Looking the rows up by key brought it to about 100 ms.

On a small stand of a CMS, the JavaScript side took 26–48 ms on Bun and about 0.1 s on Node, which starts slower.
