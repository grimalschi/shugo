# Inside Shugo

This small shop shows what passes between the stages of the framework: the source files, the JavaScript that the Svelte compiler generates, the site skeleton with its files, routes, and page shell, the project database that the tables of `data/` fill from the shop's own database, its journal, the messages between Go and JavaScript, the stored records and their relationships, and what each update changes.

```sh
go build -o bin/shugo ./cmd/shugo          # from the repository root
go run ./cmd/inside examples/inside        # writes examples/inside/report/index.html
```

The shop keeps its data in a database of its own, `shop/shop.db`, which stands for the shop's system. The `cmd/inside` program creates it from `shop/seed.sql` and builds the site with `shugo update`: every `*.table.ts` file of `data/` is a table whose `all()` reads the shop's database, and Shugo writes what the tables give into the project database, `_build/data.db`. Then the program applies the changes in `shop/steps.json` to the shop's database in order, and runs `shugo update` after each one: the tables give their rows again, Shugo writes only the rows that differ, and the journal shows them. The report captures the actual state of that run. Edit or add steps in `shop/steps.json` to try other updates.

The `tap.sh` wrapper captures messages between Go and JavaScript. Shugo runs it in place of Bun, and it copies both streams into `report/talk/`.

| File | Contents |
| --- | --- |
| `src/pages/products/[slug].svelte` | Data-driven page: a query supplies the list of URLs, and each page displays the product and its variants. |
| `src/pages/categories/[id].svelte` | Category page with product cards. |
| `src/pages/index.svelte` | Home page with cards for all products. |
| `src/document.html` | The document every page stands in, with `<html>`, `<head>`, and `<body>`. The pages' `<svelte:head>` content goes into `%shugo.head%`, and the page itself goes into `%shugo.body%`. |
| `src/pages/+layout.svelte` | Layout with a header. |
| `src/components/Header.svelte` | Shared block with no parameters that displays navigation and counts. |
| `src/components/ProductCard.svelte` | Shared block keyed by product. |
| `src/components/Variant.svelte` | Regular component that receives a variant row. |
| `data/*.table.ts` | A table of the project database for every file: `shop`, `categories`, `products` and `variants`. Each gives all its rows every time, as a list, which is enough for a shop of this size; `variants.table.ts` keys the variants by their SKU. |
| `data/db.ts` | Code the tables share: it reads the shop's database, on Bun or Node. Its name does not end with `.table.ts`, so it is not a table. |
| `shop/seed.sql`, `shop/steps.json` | The shop's data and the changes the program makes to it. |
