# Catalog and incremental update benchmark

A shop with a configurable number of products, a page for each product, category listings of 24 products per page, a header with navigation and a featured product, and recommendations.

The shop keeps its data in a database of its own, `shop/shop.db`, which stands for the shop's own system and its programs. Every row there keeps `updated_at`, and a deleted row stays with `deleted_at`. The site takes the data through the [data adapter](../../docs/proposals/data-adapter.md): every `*.table.ts` file of `data/` is a table, its `all()` gives all the rows and its `since(moment)` the rows changed after the moment. `shugo update` calls them and writes what differs into the data database of the site, `_build/data.db`, which only Shugo writes.

Pages read that database with `query` from `shugo`, and each row records which columns were read. The benchmark checks that a change in the shop reevaluates only the readers of the changed columns in the changed rows. Export writes only pages whose HTML changed. See [how it works](../../README.md#how-it-works) and the [change tracking design](../../docs/change-tracking.md).

## Run the benchmark

```sh
go build -o bin/shugo ./cmd/shugo                    # from the repository root
node examples/catalog/stand.mjs --size 10000         # or use Bun. Pass --runtime node to evaluate with Node.
```

The benchmark runs the following steps.

1. Generates the shop's database, `shop/shop.db`, for `--size` products. The same size always produces the same shop.
2. Builds the site with `shugo update`: every table of `data/` gives all its rows, and the site is built from them. On the first build, Shugo creates the indexes that page queries need in its data database, and the benchmark reports them.
3. Exports the site to files with `shugo export`.
4. Changes the shop's data 21 times using SQL against `shop/shop.db`, as the shop's programs would, and runs `shugo update -since last` and `shugo export` after each change. It checks the update report against the expected evaluations and changes. It also checks that export writes exactly the pages whose HTML the report says changed.
5. Builds and exports the site from the same shop in another directory, with no `_build/` of its own, and compares the two directories file by file.

To view the site, run `node examples/catalog/shop/generate.mjs 1000` and `bin/shugo update examples/catalog`, then `bin/shugo dev examples/catalog`: development mode starts with a copy of the data of the built site. After a change in `shop/shop.db`, `bin/shugo update -dev -since last examples/catalog` brings the site of development mode up to date, and `bin/shugo update -since last examples/catalog` the built one.

## How the example works

Only the list of product URLs specifies columns. Each page depends on the columns it actually reads.

| File | What it shows |
| --- | --- |
| `shop/generate.mjs` | The shop's own database: tables with separate ordering columns, `updated_at` and `deleted_at` on every row, and triggers that move `updated_at` on a change and turn `DELETE` into a mark of deletion. |
| `data/*.table.ts` | A table of the site for every file. `shop.table.ts` and `categories.table.ts` give all their rows every time; `products`, `variants`, `reviews`, `badges` and `related` also give the rows changed after a moment. `variants.table.ts` keys the variants by their SKU. |
| `data/db.ts` | Code the tables share: it reads the shop's database, on Bun or Node. The other examples return lists; here the rows come one at a time, with `iterate()`, so the 400,000 related rows at 100,000 products never lie in memory together. Its name does not end with `.table.ts`, so it is not a table. |
| `src/document.html` | The document every page stands in, with `<html lang="en">`, `<head>`, `<body>`, and the `%shugo.head%` and `%shugo.body%` placeholders. `src/pages/+layout.svelte` starts with the header. |
| `src/components/Header.svelte` | Shared block with no parameters. It reads its own configuration, navigation, and category counts. |
| `src/components/ProductCard.svelte` | Shared block that takes a product ID and reads the product. The template calls `finalPrice(item)`, so the card depends on the `price` and `discount` fields that the function reads. |
| `src/components/Variant.svelte` | Regular component that receives the full variant row. Reading `title` and `stock` adds them as page dependencies. The variant's shelf location is never read. |
| `src/pages/products/[slug].svelte` | The route lists URLs, and each page queries its own product, variants, reviews, badges, and recommendations. The page reads the expected arrival date only when the product is out of stock, and the discount expiration date only when a discount applies. |
| `src/pages/categories/[category]/[...page].svelte` | The route passes a product count to `paginate` from `shugo`. The page passes a query. |
| `src/lib/catalog.ts` | Price helpers that load no data. |

## Results

### With the data adapter, November 23, 2026

The stand took its data from the shop's own database through `data/`, with Bun on eight cores and an ext4 filesystem. The run included 100,000 products, 104,202 pages, and 100,009 shared blocks. All 21 changes computed what they should, and the site exported step by step matched the one built from scratch file for file.

- The first `shugo update` synced 950,692 rows of seven tables in 5.6 s, then built the site in 15.9 s, including 0.8 s to create nine indexes. The first export took 5.3 s.
- After a change, `shugo update -since last` synced in about 0.1 s: Bun starting, the tables asking the shop's database for what changed, and the rows that differ written in one transaction. Computing the pages took what it took before the adapter.
- Changing one price synced in 100 ms and computed one page and one card in 30 ms; the whole command took 140 ms. The HTML changed on seven pages, and the export took 8 ms.
- Changing an unread column on 5,000 products synced the 5,000 rows in 342 ms and computed nothing.
- An update that found nothing new took 139 ms in all.

| Change | Rows | Pages / shared blocks evaluated | Pages with changed HTML | Sync (ms) | Update (ms) | Command (ms) |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| No changes | 0 | 0 / 0 | 0 | 125 | 4 | 139 |
| Unread column on every 20th product | 5,000 | 0 / 0 | 0 | 342 | 94 | 448 |
| Price of one product | 1 | 1 / 1 | 7 | 100 | 30 | 140 |
| Prices of 20 products | 20 | 20 / 20 | 70 | 142 | 48 | 203 |
| Title of the featured product | 1 | 1 / 2 | 104,202 | 120 | 128 | 261 |
| Footer phone number | 1 | 0 / 1 | 104,202 | 98 | 110 | 218 |
| Move a product to another category | 1 | 168 / 1 | 104,202 | 135 | 319 | 469 |
| Approved review text | 1 | 1 / 0 | 1 | 131 | 33 | 175 |
| Stock of one variant | 1 | 1 / 0 | 1 | 96 | 27 | 134 |
| Delete the last product | 15 | 89 / 0 | 88 | 101 | 383 | 495 |
| Add a product | 5 | 86 / 2 | 104,202 | 99 | 472 | 582 |

Exports that rewrote every file took 8.0–8.5 s in this run, against 4.4–4.6 s on November 22; the code of the export did not change.

### Before the adapter, November 22, 2026

The stand wrote the data database of Shugo with SQL itself. The November 22, 2026 benchmark used Bun on eight cores and an ext4 filesystem. Svelte 5.59.1 compiled and rendered the templates. The run included 100,000 products, 104,202 pages, and 100,009 shared blocks.

- The initial build took 14.6 s, including 0.8 s to create eight indexes automatically. The first export took 3.5 s.
- Changing one price evaluated one page and one card and changed the HTML on seven pages. The update took 31 ms, the full command took 39 ms, and the export took 7 ms.
- Changing an unread column on 5,000 products or one variant's shelf location triggered no evaluations.
- Updating the header evaluated one shared block record and took 0.12–0.17 s. Export rewrote all 104,202 files in 4.4–4.6 s. `shugo serve` displayed the change immediately.
- Deleting a product took 0.43 s to update. Export wrote 88 pages and deleted one file in 23 ms.
- The store was 202 MB.

| Change | Rows | Pages / shared blocks evaluated | Pages with changed HTML | Update (ms) | Export (ms) |
| --- | ---: | ---: | ---: | ---: | ---: |
| No changes | 0 | 0 / 0 | 0 | 28 | 6 |
| Unread column on every 20th product | 5,000 | 0 / 0 | 0 | 114 | 6 |
| Price of one product | 1 | 1 / 1 | 7 | 31 | 7 |
| Prices of 20 products | 20 | 20 / 20 | 70 | 37 | 14 |
| Title of the featured product | 1 | 1 / 2 | 104,202 | 129 | 4,446 |
| Footer phone number | 1 | 0 / 1 | 104,202 | 152 | 4,494 |
| Move a product to another category | 1 | 168 / 1 | 104,202 | 268 | 4,562 |
| Approved review text | 1 | 1 / 0 | 1 | 25 | 6 |
| Stock of one variant | 1 | 1 / 0 | 1 | 26 | 6 |
| Delete the last product | 15 | 89 / 0 | 88 | 427 | 23 |
| Add a product | 5 | 86 / 2 | 104,202 | 493 | 4,528 |

The November 21, 2026 run used Shugo's own template compiler and held values in the records. The first build took 14.5 s and the first export took 5.0 s. Changing a price took 29 ms. Updating the header took 0.12–0.13 s and exporting after it took 8.2–8.5 s. Deleting a product took 0.40 s to update. The store was 140 MB. Storing HTML gives similar update times, a twofold speedup for full-site exports, and a 44% larger store.

For a change visible on all pages, export must rewrite every file.
