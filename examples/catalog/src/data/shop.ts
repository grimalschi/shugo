// The settings of the shop: one row, so the table gives it whole every time.
import { live } from "@/lib/shop"

export function all() {
  return live("SELECT id, name, phone, featured FROM shop")
}
