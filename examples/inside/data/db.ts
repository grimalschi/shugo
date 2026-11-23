// Not a table, as its name does not end with .table.ts: the code the tables
// of data/ share. It reads the shop's own database, shop/shop.db beside the
// project, which the shop's programs write; shugo update runs the tables in
// the folder of the project. The pages read the data database.
type Row = Record<string, unknown>

// Bun and Node both have SQLite built in, each under a name of its own.
async function connect(): Promise<(sql: string) => Row[]> {
  const bun = "bun:sqlite"
  const node = "node:sqlite"
  if ("Bun" in globalThis) {
    const { Database } = await import(bun)
    const db = new Database("shop/shop.db", { readonly: true })
    return (sql) => db.query(sql).all()
  }
  const { DatabaseSync } = await import(node)
  const db = new DatabaseSync("shop/shop.db", { readOnly: true })
  return (sql) => db.prepare(sql).all()
}

// rows gives the rows a question to the shop's database finds.
export const rows = await connect()
