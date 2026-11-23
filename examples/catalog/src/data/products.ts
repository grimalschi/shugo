// The products: every update with -since asks only for those changed.
import { changed, live } from "@/lib/shop"

const select = "SELECT id, slug, title, price, discount, discount_until, available, arrival, description, category, note, position, updated_at, deleted_at FROM products"

export function all() {
  return live(select)
}

export function since(moment: Date) {
  return changed(select, moment)
}
