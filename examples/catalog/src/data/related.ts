// The products bought together with a product, in order.
import { changed, live } from "@/lib/shop"

const select = "SELECT id, product, other, position, updated_at, deleted_at FROM related"

export function all() {
  return live(select)
}

export function since(moment: Date) {
  return changed(select, moment)
}
