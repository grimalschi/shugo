// The articles come from the export of the editors, beside the products.
import { readFileSync } from "node:fs"

export function all() {
  return JSON.parse(readFileSync("source/articles.json", "utf8"))
}
