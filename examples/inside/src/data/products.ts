// The table products: all its rows, every time. shugo update writes only
// those that differ from what the data database holds.
import { rows } from "@/lib/shop"

export function all() {
  return rows("SELECT id, slug, title, price, category, note FROM products")
}
