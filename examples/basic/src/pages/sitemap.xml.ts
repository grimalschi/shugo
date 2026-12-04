import { page, site } from "shugo"

// The map lists the pages the site has, as Shugo made them: a new page is in
// it at once, and a product gone is gone from it. Shugo computes the map
// again when a route gets a page or loses one.
export function GET() {
  const urls = site
    .routes()
    .filter((route) => route.file.endsWith(".svelte")) // pages, not files such as robots.txt
    .flatMap((route) => site.paths(route.route))
    .map((one) => `  <url><loc>${xml(new URL(one.path, page.url).href)}</loc></url>`)
  return `<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
${urls.join("\n")}
</urlset>
`
}

// & < > in an address are written as XML has them.
function xml(text: string): string {
  return text.replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll(">", "&gt;")
}
