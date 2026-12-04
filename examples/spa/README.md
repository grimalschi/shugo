# A static shop with an admin SPA

This project combines a pre-rendered shop, a basket island, a standalone login page, and an admin section with its own layout. [SPA specification](../../spec/spas.md)

| Source | What to try |
| --- | --- |
| [Basket.island.svelte](src/components/Basket.island.svelte) | Open `/` and click **Add to basket**. Shugo renders the initial quantity in the shop's HTML, and Svelte hydrates the island. |
| [login.spa.svelte](src/pages/login.spa.svelte) | Open `/login` to render the whole page in the browser. The demo saves a name in local storage. |
| [admin.spa/+layout.svelte](src/pages/admin.spa/+layout.svelte) | Type in **Note**, then open another admin screen. The menu and the note stay mounted. |
| [admin.spa/products/index.svelte](src/pages/admin.spa/products/index.svelte) | Open `/admin/products?page=2` and enter any name if prompted. The login returns to the requested list page. Try **Previous**, **Next**, the title filter, and Back. |
| [admin.spa/products/\[id\].svelte](src/pages/admin.spa/products/%5Bid%5D.svelte) | Open `/admin/products/5`, then click **The next product**. The changed route parameter creates a new detail screen. |
| [admin.spa/404.svelte](src/pages/admin.spa/404.svelte) | Open `/admin/reports` and `/admin/products/999`. Both show the fallback. The first has HTTP status 404, and the second uses a matching detail route with status 200. |
| [admin.spa/settings.svelte](src/pages/admin.spa/settings.svelte) | Change the **Dark** preference and reload. The preference comes from local storage. |

The shop header and global CSS belong to the `(shop)` route group. The admin layout imports its own CSS, and both sides import the same price component. [Shop layout](src/pages/(shop)/+layout.svelte) · [Price.svelte](src/components/Price.svelte)

The build puts the admin and login bundles under `/_assets/spa/admin/` and `/_assets/spa/login/` respectively. The demo login uses local storage to show navigation between the apps. A deployment can protect an SPA's pages and files at the proxy. [SPA asset URLs](../../spec/spas.md#asset-urls)

The product data is a public fixture. Shugo generates `/api/products.json` during the build, and the admin fetches it from the browser. [File route](src/pages/api/products.json.ts) · [Browser API helper](src/pages/admin.spa/api.ts)

## Run the example

From the repository root, install dependencies with `bun install` and run the following commands.

```sh
go build -o bin/shugo ./cmd/shugo
bin/shugo build examples/spa
bin/shugo serve examples/spa -addr 127.0.0.1:4321
```

Open the [shop](http://127.0.0.1:4321/) or go directly to [page 2 of the product list](http://127.0.0.1:4321/admin/products?page=2).

## Try a static export

```sh
bin/shugo export examples/spa
```

The export writes `examples/spa/_build/dist/` with `admin.html`, `admin/products.html`, `admin/settings.html`, and `login.html`. To open a deep link such as `/admin/products/5`, use a static host that serves extensionless paths from their `.html` files and uses the exported `404.html` as its fallback. [Export behavior](../../spec/spas.md#serving-and-exporting)

## Run the browser check

With the example server running, run the browser script through Playwright CLI.

```sh
npx --yes --package @playwright/cli playwright-cli -s=shugo-spa open http://127.0.0.1:4321/
npx --yes --package @playwright/cli playwright-cli -s=shugo-spa run-code --filename examples/spa/scripts/browser.mjs
npx --yes --package @playwright/cli playwright-cli -s=shugo-spa close
```
