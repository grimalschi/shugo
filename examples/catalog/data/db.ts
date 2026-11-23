// Not a table, as its name does not end with .table.ts: the code the tables
// of data/ share. It reads the shop's own database, shop/shop.db beside the
// project, which the shop's other programs write. Every row keeps
// updated_at, and a deleted row stays with deleted_at, so the tables can
// give what changed after a moment. shugo update runs them in the folder of
// the project.
type Row = Record<string, unknown>
type Ask = (sql: string, ...values: unknown[]) => Row[]

const file = "shop/shop.db"

// Bun and Node both have SQLite built in, each under a name of its own.
async function connect(): Promise<Ask> {
  const bun = "bun:sqlite"
  const node = "node:sqlite"
  if ("Bun" in globalThis) {
    const { Database } = await import(bun)
    const db = new Database(file, { readonly: true })
    return (sql, ...values) => db.query(sql).all(...values)
  }
  const { DatabaseSync } = await import(node)
  const db = new DatabaseSync(file, { readOnly: true })
  return (sql, ...values) => db.prepare(sql).all(...values)
}

const ask = await connect()

// live gives the rows of a selection that are not deleted.
export function live(select: string): Row[] {
  return ask(`${select} WHERE deleted_at IS NULL`)
}

// changed gives the rows of a selection changed or deleted after the
// moment. A deleted row comes with its deleted_at, and the table loses it.
export function changed(select: string, moment: Date): Row[] {
  const at = moment.toISOString()
  return ask(`${select} WHERE updated_at > ? OR deleted_at > ?`, at, at)
}
