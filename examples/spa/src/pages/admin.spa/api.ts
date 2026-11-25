import type { Product } from "@/lib/products"

// What the screens ask of the API. A file in the folder of an SPA that is
// not .svelte is code for the browser.
export async function products(): Promise<Product[]> {
  const response = await fetch("/api/products.json")
  if (!response.ok) throw new Error(`The API answered ${response.status}`)
  return response.json()
}

export async function product(id: string): Promise<Product | undefined> {
  return (await products()).find((one) => String(one.id) === id)
}
