import { page } from "shugo"
import { products } from "../lib/shop"

// A file that is not HTML: the products as JSON, each with the full address
// of its page. Shugo fills the address of the site in when it serves or
// exports the site.
export function GET() {
  const list = products.map((product) => ({
    title: product.title,
    price: product.price,
    url: new URL("/products/" + encodeURIComponent(product.slug), page.url).href,
  }))
  return JSON.stringify(list, null, 2) + "\n"
}
