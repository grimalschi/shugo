// Makes the database of a shop: `node shop/generate.mjs 1000` writes
// shop/shop.db with that many products. The same number always gives the
// same shop.
//
// This database stands for the shop's own system, which its other programs
// write. The site does not read it directly: the tables of src/data/ do, and
// shugo update writes what they give into the data database of the site.
import { fileURLToPath } from "node:url";
import { rmSync } from "node:fs";

import { open } from "./db.mjs";

// Every row knows when it changed, and a deleted row stays with the moment
// it was deleted, as many systems keep them: so the tables of src/data/ can
// give what changed since a moment. A new row gets the moment by default.
const now = "(strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))";
const dates = `updated_at TEXT NOT NULL DEFAULT ${now}, deleted_at TEXT`;

// The tables of the shop. The order of products, variants, badges and
// related products is a column of its own.
export const tables = `
CREATE TABLE shop (id INTEGER PRIMARY KEY, name TEXT NOT NULL, phone TEXT NOT NULL, featured TEXT, ${dates});
CREATE TABLE categories (id TEXT PRIMARY KEY, title TEXT NOT NULL, position INTEGER NOT NULL, ${dates});
CREATE TABLE products (
  id TEXT PRIMARY KEY, slug TEXT NOT NULL UNIQUE, title TEXT NOT NULL, price INTEGER NOT NULL,
  discount INTEGER, discount_until TEXT, available INTEGER NOT NULL, arrival TEXT NOT NULL,
  description TEXT NOT NULL, category TEXT NOT NULL, note TEXT NOT NULL, position INTEGER NOT NULL, ${dates}
);
CREATE TABLE variants (sku TEXT PRIMARY KEY, product TEXT NOT NULL, title TEXT NOT NULL, stock INTEGER NOT NULL, position INTEGER NOT NULL, shelf TEXT NOT NULL, ${dates});
CREATE TABLE reviews (id INTEGER PRIMARY KEY, product TEXT NOT NULL, author TEXT NOT NULL, text TEXT NOT NULL, approved INTEGER NOT NULL, ${dates});
CREATE TABLE badges (id INTEGER PRIMARY KEY, product TEXT NOT NULL, text TEXT NOT NULL, position INTEGER NOT NULL, ${dates});
CREATE TABLE related (id INTEGER PRIMARY KEY, product TEXT NOT NULL, other TEXT NOT NULL, position INTEGER NOT NULL, ${dates});
`;

// What keeps the dates, made after the shop is filled: a change moves
// updated_at, and DELETE marks the row deleted instead of removing it. The
// indexes find what changed after a moment.
const keeping = (table) => `
CREATE TRIGGER ${table}_changed AFTER UPDATE ON ${table} WHEN NEW.updated_at IS OLD.updated_at BEGIN
  UPDATE ${table} SET updated_at = ${now} WHERE rowid = NEW.rowid;
END;
CREATE TRIGGER ${table}_deleted BEFORE DELETE ON ${table} BEGIN
  UPDATE ${table} SET deleted_at = ${now} WHERE rowid = OLD.rowid;
  SELECT RAISE(IGNORE);
END;
CREATE INDEX ${table}_updated ON ${table} (updated_at);
CREATE INDEX ${table}_deleted_at ON ${table} (deleted_at);
`;

export function generate(count) {
  // A small generator of numbers that repeats itself for the same seed.
  let seed = 20261120;
  const random = () => {
    seed = (seed * 1664525 + 1013904223) >>> 0;
    return seed / 2 ** 32;
  };
  const pick = (list) => list[Math.floor(random() * list.length)];
  const whole = (from, to) => from + Math.floor(random() * (to - from + 1));

  const kinds = ["Pitcher", "Cup", "Tray", "Vase", "Platter", "Bowl", "Candleholder", "Planter", "Plate", "Teapot"];
  const names = ["Line", "Shore", "North", "Morning", "Moss", "Clay", "Smoke", "Salt", "Flax", "Stone"];
  const words = ["handmade", "matte glaze", "dishwasher-safe", "small batch", "each item varies slightly", "dense clay body", "stable base"];
  const badges = ["new", "bestseller", "eco", "gift", "last one", "fresh from the kiln"];
  const authors = ["Anna", "Ben", "Vera", "Glen", "Dina", "Eric"];
  const categories = Array.from({ length: Math.max(2, Math.min(50, Math.round(count / 20))) }, (_, i) => ({
    id: "c" + (i + 1),
    title: pick(kinds) + " and " + pick(kinds).toLowerCase() + " #" + (i + 1),
  }));

  const products = Array.from({ length: count }, (_, i) => {
    const id = "p" + (i + 1);
    return {
      id,
      slug: "product-" + (i + 1),
      title: pick(kinds) + " «" + pick(names) + "» " + (i + 1),
      price: whole(3, 90) * 100,
      discount: random() < 0.2 ? { percent: pick([5, 10, 15, 30]), until: "2026-12-" + whole(10, 31) } : null,
      available: random() < 0.85,
      arrival: "2027-01-" + whole(10, 28),
      description: Array.from({ length: whole(2, 4) }, () => pick(words)).join(", ") + ".",
      category: categories[i % categories.length].id,
      note: "",
      badges: Array.from({ length: whole(0, 2) }, () => pick(badges)),
      variants: Array.from({ length: whole(1, 3) }, (_, v) => ({ sku: id + "-" + (v + 1), title: pick(["small", "medium", "large"]), stock: whole(0, 12) })),
      reviews: Array.from({ length: whole(0, 3) }, () => ({ author: pick(authors), text: pick(words), approved: random() < 0.8 })),
      related: Array.from({ length: Math.min(4, count - 1) }, (_, r) => "p" + (((i + 1 + (r + 1) * 7) % count) + 1)),
    };
  });
  return {
    shop: { name: "Measure", phone: "+1 202-555-0142", featured: "p1" },
    categories,
    products,
  };
}

// write makes the database of a shop anew. The rows of the shop changed
// over the weeks before: product i at 1 November 2026 and i times seven
// seconds, with its variants, reviews, badges and related products.
export async function write(path, shop) {
  for (const suffix of ["", "-wal", "-shm"]) rmSync(path + suffix, { force: true });
  const db = await open(path);
  const start = Date.UTC(2026, 10, 1);
  const moment = (i) => new Date(start + i * 7000).toISOString();
  db.exec("PRAGMA journal_mode = WAL; PRAGMA synchronous = OFF; BEGIN;" + tables);
  db.prepare("INSERT INTO shop (id, name, phone, featured, updated_at) VALUES (1, ?, ?, ?, ?)").run(shop.shop.name, shop.shop.phone, shop.shop.featured, moment(0));
  const category = db.prepare("INSERT INTO categories (id, title, position, updated_at) VALUES (?, ?, ?, ?)");
  shop.categories.forEach((c, i) => category.run(c.id, c.title, i + 1, moment(0)));
  const product = db.prepare("INSERT INTO products (id, slug, title, price, discount, discount_until, available, arrival, description, category, note, position, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)");
  const variant = db.prepare("INSERT INTO variants (sku, product, title, stock, position, shelf, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)");
  const review = db.prepare("INSERT INTO reviews (product, author, text, approved, updated_at) VALUES (?, ?, ?, ?, ?)");
  const badge = db.prepare("INSERT INTO badges (product, text, position, updated_at) VALUES (?, ?, ?, ?)");
  const related = db.prepare("INSERT INTO related (product, other, position, updated_at) VALUES (?, ?, ?, ?)");
  shop.products.forEach((p, i) => {
    const at = moment(i + 1);
    product.run(p.id, p.slug, p.title, p.price, p.discount?.percent ?? null, p.discount?.until ?? null, p.available ? 1 : 0, p.arrival, p.description, p.category, p.note, i + 1, at);
    p.variants.forEach((v, n) => variant.run(v.sku, p.id, v.title, v.stock, n + 1, "A1", at));
    p.reviews.forEach((r) => review.run(p.id, r.author, r.text, r.approved ? 1 : 0, at));
    p.badges.forEach((text, n) => badge.run(p.id, text, n + 1, at));
    p.related.forEach((other, n) => related.run(p.id, other, n + 1, at));
  });
  for (const table of ["shop", "categories", "products", "variants", "reviews", "badges", "related"]) db.exec(keeping(table));
  db.exec("COMMIT;");
  db.close();
}

if (process.argv[1] && import.meta.url.endsWith(process.argv[1].split("/").pop())) {
  const count = Number(process.argv[2] ?? 1000);
  await write(fileURLToPath(new URL("./shop.db", import.meta.url)), generate(count));
  console.log(`shop/shop.db: ${count} products`);
}
