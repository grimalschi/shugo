// The reviews of the products, approved or not.
import { changed, live } from "./_shop"

const select = "SELECT id, product, author, text, approved, updated_at, deleted_at FROM reviews"

export function all() {
  return live(select)
}

export function since(moment: Date) {
  return changed(select, moment)
}
