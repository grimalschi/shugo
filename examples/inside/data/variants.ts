// The table variants: all its rows, every time. The shop keys them by
// SKU, a table by id. shugo update writes only those that differ.
import { rows } from "./_shop"

export function all() {
  return rows("SELECT sku AS id, product, title, stock, position FROM variants")
}
