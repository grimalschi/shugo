// A few dozen categories: the table gives them all every time.
import { live } from "@/lib/shop"

export function all() {
  return live("SELECT id, title, position FROM categories")
}
