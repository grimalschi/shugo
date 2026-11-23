// The products come from the shop's own export: a JSON file beside the
// project, in source/. A file cannot say what changed, so the table gives
// all its rows every time, and shugo update keeps only what differs.
import { readFileSync } from "node:fs"

export function all() {
  return JSON.parse(readFileSync("source/products.json", "utf8"))
}
