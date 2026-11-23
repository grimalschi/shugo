# Data adapter

How `shugo update` brings the data of a project's sources into its data database: `_build/data.db`, or the database `shugo.json` names with `database`. [Data loading](../spec/data-loading.md#data-from-sources-data) says how to use it, and the [proposal](proposals/data-adapter.md#decisions) holds the decisions of 23 November 2026 and what is still to do.

## Implemented, pending approval

### Stages

An update of a project with `data/` runs these stages, then computes the pages as any update does.

1. **Lock.** The update holds an exclusive transaction of SQLite on `_build/update.lock`. An update that starts meanwhile says that it waits, and waits. The lock is the same on every system Shugo is built for and goes with the process that holds it.
2. **Tables.** Every `.ts` or `.js` file directly in `data/`, the folder beside `src/`, is a table named after the file, but a `.d.ts` and a file whose name starts with `_`: that is code the tables share, as is a folder whose name starts with `_`. Another folder in `data/` is an error. A name is letters, digits and `_`, starting with a letter; two files of one name are an error. `-table` chooses some of them.
3. **Moments.** `-since last` reads `_shugo_adapter` in the data database: for every table, the latest `updated_at` or `deleted_at` it has given. The moment is that, less a minute. A moment given to `-since`, in ISO 8601 or seconds of Unix time, goes to every chosen table as it is.
4. **Bundle.** esbuild bundles every chosen file into `_build/data/<table>.mjs`, as it bundles the code of the pages: TypeScript loses its types, `@/` stands for `src/`, the project's own modules come inside, and packages of npm and the modules of Node and Bun stay imports, found in `node_modules` when the bundle runs.
5. **Call.** The runtime of the project runs `_build/data/run.mjs` in the folder of the project, in a process of its own, with `SHUGO_ADAPTER` naming a plan: the tables, their bundles and moments, and where to write. For every table it calls `since(moment)` when there is a moment and the file exports `since`, and `all()` otherwise. It checks the rows and lays them into a staging database, `_build/data/staging.db`, which keeps no journal: a table with a column for every field, of the kind its values have, and the keys of rows that came with `deleted_at`. What came of every table, or what went wrong, goes to a result file for Go.
6. **Apply.** Go attaches the staging database to the data database and applies it in one transaction. A missing table is made as the staging table is, keyed by `id`; a column the rows bring for the first time is added. A table that gave all its rows loses the rows it did not give; a table that gave changes loses the rows that came with `deleted_at`. Then the rows that differ are written, and the new ones added. The rows that differ are found from the staging table and looked up in the data database by their key, so a few changed rows cost a few lookups whatever the size of the table. The latest `updated_at` or `deleted_at` of every table goes to `_shugo_adapter`; a table that gave nothing keeps its moment. An update of every table also drops the tables whose files are gone.
7. **Compute.** Only rows that differ were written, so the journal the triggers keep holds exactly the changes, and the update computes what read them ([Change tracking](change-tracking.md)).

### Where the database lies

A project with tables keeps its data database in `_build/data.db`, Shugo's own as the store is: only `shugo update` writes it, and when `_build/` is lost, the next update fills it again from the sources. `shugo dev` does not watch `_build/`, but it watches this file, so an update that another command makes shows in the browser. A project whose database another program writes names it in `shugo.json` with `database`, and the tables of `data/`, if it has any, write into that one.

### What a table may give

The JavaScript side checks every row before anything is written:

- a row is an object with an `id`, a text or a number, which no other row of the list has;
- a column holds one kind of value in all the rows of the list: text, a number, `true` or `false`, a `Date`, or an object or a list;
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

A table that throws, a row that breaks a rule, and a list from `all()` that would remove more than ten rows and more than half of its table each stop the update before the data database is touched; the message names the file and the row. `-allow-removal` lets such a list through. When computing the pages fails after the apply, the new data stays in the database and the site stays as it was: the journal keeps the changes, and the next update computes them.

### The report

In words, the update tells on its standard error what every table gave and what of it changed:

```
data from data/ in 100 ms
  products since(2026-11-23T18:59:20.808Z): 1 row; 0 added, 1 changed, 0 removed
  shop all(): 1 row; nothing changed
```

With `-json`, the report of the update carries the same under `sync`: the time, and for every table its name, the call, the rows and deleted rows it gave, and the rows added, changed and removed, with the tables dropped.

### Measurements

The catalog stand of 100,000 products took its data from the shop's own database on 23 November 2026, on Bun ([results](../examples/catalog/README.md#results)):

- the first update synced 950,692 rows of seven tables in 5.6 s and built the site in 15.9 s;
- after a change, `shugo update -since last` synced in about 0.1 s and computed what it computed before the adapter: a price, 100 ms of sync and 30 ms of computing; the whole command, 140 ms;
- an update that found nothing new took 139 ms in all.

The first version wrote the rows that differ with `UPDATE … FROM`, and SQLite walked the whole table for it: an update that found nothing new synced in 250 ms on the same stand. Looking the rows up by key brought it to about 100 ms.

On a small stand of a CMS, the JavaScript side took 26–48 ms on Bun and about 0.1 s on Node, which starts slower.
