// The variants of the products. The shop keys them by SKU, a table by id.
import { changed, live } from "@/lib/shop"

const select = "SELECT sku AS id, product, title, stock, position, shelf, updated_at, deleted_at FROM variants"

export function all() {
  return live(select)
}

export function since(moment: Date) {
  return changed(select, moment)
}
