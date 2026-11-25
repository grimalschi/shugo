export interface Product {
  id: number
  title: string
  price: number
}

// The data of a small site can live in its code.
export const products: Product[] = [
  "Line Pitcher", "Salt Cup", "Wide Bowl", "Small Bowl", "Tea Pot", "Milk Jug",
  "Oak Tray", "Ash Tray", "Linen Napkin", "Wool Throw", "Brass Hook", "Clay Vase",
].map((title, i) => ({ id: i + 1, title, price: 12 + i * 7 }))
