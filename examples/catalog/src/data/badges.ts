// The badges of the products, in order.
import { changed, live } from "@/lib/shop"

const select = "SELECT id, product, text, position, updated_at, deleted_at FROM badges"

export function all() {
  return live(select)
}

export function since(moment: Date) {
  return changed(select, moment)
}
