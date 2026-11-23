// The JavaScript side of the data adapter. Go bundles every table of
// data/ that an update syncs and starts this module in Bun or Node,
// with SHUGO_ADAPTER naming a plan: which tables to call, and with which
// moment. For every table it calls since(moment) when there is a moment and
// the file exports since, and all() otherwise; checks the rows as they
// come; and lays each into a staging database of its own. The data
// database of the project is not opened here: Go applies the staging
// database to it in one transaction. What came of every table, or what
// went wrong, is written to the result file of the plan.
import { readFileSync, rmSync, writeFileSync } from "node:fs";
import { pathToFileURL } from "node:url";

const plan = JSON.parse(readFileSync(process.env.SHUGO_ADAPTER, "utf8"));

// fail writes what went wrong for Go to tell, and ends the process.
function fail(error) {
  const message = error instanceof Error ? error.message + (error.cause ? ` (${error.cause.message ?? error.cause})` : "") : String(error);
  writeFileSync(plan.result, JSON.stringify({ error: message }));
  process.exit(1);
}
process.on("uncaughtException", fail);
process.on("unhandledRejection", fail);

// One way to write a SQLite file on Bun and on Node.
async function open(path) {
  if (typeof Bun !== "undefined") {
    const { Database } = await import("bun:sqlite");
    const db = new Database(path, { create: true });
    return { exec: (sql) => db.exec(sql), prepare: (sql) => db.prepare(sql), close: () => db.close() };
  }
  const { DatabaseSync } = await import("node:sqlite");
  const db = new DatabaseSync(path);
  return { exec: (sql) => db.exec(sql), prepare: (sql) => db.prepare(sql), close: () => db.close() };
}

const quote = (name) => `"${name.replaceAll('"', '""')}"`;

// iterable tells whether rows can be walked with for await: a list, an
// async generator, a stream, an iterator of SQLite.
const iterable = (value) => value !== null && value !== undefined && typeof value !== "string" &&
  (typeof value[Symbol.asyncIterator] === "function" || typeof value[Symbol.iterator] === "function");

// kindOf tells how a value is kept: a text, a number, true or false, a date,
// or an object or a list as JSON. undefined and null are no value.
function kindOf(value) {
  if (value === undefined || value === null) return null;
  if (value instanceof Date) return "date";
  switch (typeof value) {
    case "string":
    case "number":
    case "boolean":
      return typeof value;
    case "object":
      return "json";
    default:
      return typeof value;
  }
}

const columnType = { string: "TEXT", number: "NUMERIC", boolean: "INTEGER", date: "TEXT", json: "TEXT" };

function write(value, kind) {
  if (value === undefined || value === null) return null;
  switch (kind) {
    case "boolean":
      return value ? 1 : 0;
    case "date":
      return value.toISOString();
    case "json":
      return JSON.stringify(value);
    default:
      return value;
  }
}

// moment reads updated_at or deleted_at: a Date, or a text Date can read.
function moment(table, id, field, value) {
  const time = value instanceof Date ? value.getTime() : typeof value === "string" ? Date.parse(value) : NaN;
  if (Number.isNaN(time)) throw new Error(`data/${table.file}: the row ${JSON.stringify(id)} has ${field} ${JSON.stringify(value)}, which is not a date`);
  return time;
}

rmSync(plan.staging, { force: true });
const staging = await open(plan.staging);
// The staging database lives for one update: it needs no journal of its
// own, and a crash leaves nothing to keep.
staging.exec(`
  PRAGMA journal_mode = OFF;
  PRAGMA synchronous = OFF;
  CREATE TABLE _shugo_tables (name TEXT, mode TEXT, incremental INTEGER, mark TEXT);
  CREATE TABLE _shugo_drop (name TEXT, id, PRIMARY KEY (name, id));
`);
const dropped = staging.prepare("INSERT INTO _shugo_drop VALUES (?, ?)");
const noted = staging.prepare("INSERT INTO _shugo_tables VALUES (?, ?, ?, ?)");

const done = [];
for (const table of plan.tables) {
  const module = await import(pathToFileURL(table.module).href);
  if (typeof module.all !== "function") throw new Error(`data/${table.file} exports no function all(): a table gives all its rows with it`);
  const stray = Object.keys(module).filter((name) => name !== "all" && name !== "since");
  if (stray.length > 0) throw new Error(`data/${table.file} exports ${stray.join(", ")}: a table exports all() and since(moment) only; code to share goes into another module of data/`);
  if (module.since !== undefined && typeof module.since !== "function") throw new Error(`data/${table.file} exports since, but not as a function`);
  const incremental = typeof module.since === "function";
  const since = incremental && table.since ? new Date(table.since) : null;
  const called = since ? `since(${since.toISOString()})` : "all()";
  // A list, a promise of one, or anything that for await walks: an async
  // generator that reads its source page by page gives its rows one at a
  // time, and each is written as it comes, so a table of any size takes the
  // memory of a page of its source, not of the table.
  const given = since ? module.since(since) : module.all();
  const rows = iterable(given) ? given : await given;
  if (!iterable(rows)) throw new Error(`data/${table.file}: ${called} returned ${rows === null ? "null" : typeof rows}, not rows: return a list, or yield the rows from an async generator`);

  // The staging table is made with the first row and gets a column the
  // first time a row has the field; the kind of every column is read from
  // the values as they come, and a column holds one kind.
  const kinds = new Map();
  let columns = [];
  let insert = null;
  const made = () => columns.length > 0;
  const make = (kind) => {
    staging.exec(`CREATE TABLE ${quote(table.name)} ("id"${kind ? " " + columnType[kind] : ""} NOT NULL PRIMARY KEY)`);
    kinds.set("id", kind);
    columns = ["id"];
  };
  const unique = (error, id) => {
    if (/UNIQUE|PRIMARY KEY/i.test(String(error?.message))) return new Error(`data/${table.file}: two rows have the id ${JSON.stringify(id)}`);
    return error;
  };
  let count = 0;
  let gone = 0;
  let mark = null;
  // take checks a row and writes it.
  const take = (row) => {
    if (typeof row?.then === "function") throw new Error(`data/${table.file}: ${called} gave a promise, not a row: wait for the rows first, as with await Promise.all(…)`);
    if (row === null || typeof row !== "object" || Array.isArray(row)) throw new Error(`data/${table.file}: ${called} gave ${JSON.stringify(row)}, not a row`);
    const id = row.id;
    if (id === undefined || id === null) throw new Error(`data/${table.file}: a row has no id: ${JSON.stringify(row).slice(0, 120)}`);
    if (typeof id !== "string" && typeof id !== "number") throw new Error(`data/${table.file}: the id ${JSON.stringify(id)} is neither a text nor a number`);
    if (!made()) make(kindOf(id));
    if (row.deleted_at !== undefined && row.deleted_at !== null) {
      const time = moment(table, id, "deleted_at", row.deleted_at);
      if (mark === null || time > mark) mark = time;
      try {
        dropped.run(table.name, id);
      } catch (error) {
        throw unique(error, id);
      }
      gone++;
      return;
    }
    if (incremental) {
      if (row.updated_at === undefined || row.updated_at === null) {
        throw new Error(`data/${table.file} has since(), so every row it gives has updated_at; the row ${JSON.stringify(id)} has none`);
      }
      const time = moment(table, id, "updated_at", row.updated_at);
      if (mark === null || time > mark) mark = time;
    }
    for (const [column, value] of Object.entries(row)) {
      if (column === "deleted_at") continue;
      const kind = kindOf(value);
      if (kind !== null && !(kind in columnType)) throw new Error(`data/${table.file}: ${column} of the row ${JSON.stringify(id)} is a ${kind}, which a table cannot keep`);
      if (!kinds.has(column)) {
        staging.exec(`ALTER TABLE ${quote(table.name)} ADD COLUMN ${quote(column)}${kind ? " " + columnType[kind] : ""}`);
        kinds.set(column, kind);
        columns.push(column);
        insert = null;
        continue;
      }
      const known = kinds.get(column);
      if (kind === null || known === kind) continue;
      if (known) throw new Error(`data/${table.file}: ${column} is a ${known} in one row and a ${kind} in the row ${JSON.stringify(id)}`);
      kinds.set(column, kind);
    }
    insert ??= staging.prepare(`INSERT INTO ${quote(table.name)} (${columns.map(quote).join(", ")}) VALUES (${columns.map(() => "?").join(", ")})`);
    try {
      insert.run(...columns.map((column) => write(row[column], kinds.get(column))));
    } catch (error) {
      throw unique(error, id);
    }
    count++;
  };
  staging.exec("BEGIN");
  // Rows that come without waiting, a list or a generator, are walked
  // without a promise for every row.
  if (typeof rows[Symbol.asyncIterator] === "function") {
    for await (const row of rows) take(row);
  } else {
    for (const row of rows) take(row);
  }
  if (!made()) make(null);
  // A row the table gives and also gives as deleted is given twice.
  const twice = staging.prepare(`SELECT d.id AS id FROM _shugo_drop AS d JOIN ${quote(table.name)} AS t ON t."id" = d.id WHERE d.name = ? LIMIT 1`).get(table.name);
  if (twice) throw new Error(`data/${table.file}: two rows have the id ${JSON.stringify(twice.id)}`);
  noted.run(table.name, since ? "since" : "all", incremental ? 1 : 0, mark === null ? null : new Date(mark).toISOString());
  staging.exec("COMMIT");
  done.push({ name: table.name, called, rows: count, deleted: gone });
}
staging.close();
writeFileSync(plan.result, JSON.stringify({ tables: done }));
