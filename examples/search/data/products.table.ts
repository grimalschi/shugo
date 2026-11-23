// The products, from the shop's own export beside this file. A file cannot
// say what changed, so the table gives all its rows every time, and shugo
// update keeps only what differs. The update bundles the table anew, so
// the import reads the file as it is then.
import products from "./products.json"

export function all() {
  return products
}
