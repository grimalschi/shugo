import { origin } from "shugo"
import { products } from "../lib/shop"

// Shugo fills the publication origin when it serves or exports the site.
export function GET() {
  const addresses = ["/", "/about", ...products.map((product) => "/products/" + encodeURIComponent(product.slug))]
  const urls = addresses.map((address) => `  <url><loc>${origin}${address}</loc></url>`)
  return `<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
${urls.join("\n")}
</urlset>
`
}
