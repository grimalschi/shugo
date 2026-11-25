import { products } from "@/lib/products"

// A site of files has no API of its own: the admin of this example reads a
// file the build makes. Put the address of a real one into admin.spa/api.ts.
export function GET() {
  return JSON.stringify(products)
}
