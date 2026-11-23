package adapter

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"slices"
	"strings"

	_ "modernc.org/sqlite"
)

// marks is the table of the data database where the adapter keeps a line
// for every table of data/ it has written: the table's name, and the
// latest updated_at or deleted_at the table has given, if it gives changes.
// Shugo does not keep a journal of its own tables.
const marks = "_shugo_adapter"

// counts are the rows one table added, changed and removed.
type counts struct{ added, changed, removed int64 }

func open(database, mode string) (*sql.DB, error) {
	options := url.Values{"mode": {mode}, "_txlock": {"immediate"}, "_pragma": {"busy_timeout(10000)", "journal_mode(WAL)", "synchronous(NORMAL)"}}
	db, err := sql.Open("sqlite", "file:"+database+"?"+options.Encode())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

// remembered reads the moment every table has given changes up to.
func remembered(database string) (map[string]string, error) {
	out := map[string]string{}
	if _, err := os.Stat(database); errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}
	db, err := open(database, "ro")
	if err != nil {
		return nil, err
	}
	defer db.Close()
	var found int
	if err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?", marks).Scan(&found); err != nil {
		return nil, err
	}
	if found == 0 {
		return out, nil
	}
	rows, err := db.Query("SELECT name, mark FROM " + marks + " WHERE mark IS NOT NULL")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var name, mark string
		if err := rows.Scan(&name, &mark); err != nil {
			return nil, err
		}
		out[name] = mark
	}
	return out, rows.Err()
}

// apply writes the staging database into the data database in one
// transaction. A table that gave all its rows takes their place; a table
// that gave changes adds, changes and removes the rows it named. Only rows
// that differ are written, so the journal the triggers of Shugo keep gets
// exactly the rows that changed. With dropGone, the tables of files no
// longer among tables go away.
func apply(database, staging string, tables []string, dropGone, allowRemoval bool) (map[string]counts, []string, error) {
	db, err := open(database, "rwc")
	if err != nil {
		return nil, nil, err
	}
	defer db.Close()
	ctx := context.Background()
	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, nil, err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "ATTACH DATABASE ? AS s", staging); err != nil {
		return nil, nil, err
	}
	defer conn.ExecContext(ctx, "DETACH DATABASE s")

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec("CREATE TABLE IF NOT EXISTS " + marks + " (name TEXT PRIMARY KEY, mark TEXT) WITHOUT ROWID"); err != nil {
		return nil, nil, err
	}
	type given struct {
		name, mode  string
		incremental bool
		mark        sql.NullString
	}
	var all []given
	rows, err := tx.Query("SELECT name, mode, incremental, mark FROM s._shugo_tables")
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var one given
		if err := rows.Scan(&one.name, &one.mode, &one.incremental, &one.mark); err != nil {
			rows.Close()
			return nil, nil, err
		}
		all = append(all, one)
	}
	if err := rows.Close(); err != nil {
		return nil, nil, err
	}

	out := map[string]counts{}
	for _, one := range all {
		c, err := applyTable(tx, one.name, one.mode == "all", allowRemoval)
		if err != nil {
			return nil, nil, err
		}
		out[one.name] = c
		switch {
		case !one.incremental:
			_, err = tx.Exec("INSERT INTO "+marks+" VALUES (?, NULL) ON CONFLICT (name) DO UPDATE SET mark = NULL", one.name)
		case one.mark.Valid:
			_, err = tx.Exec("INSERT INTO "+marks+" VALUES (?, ?) ON CONFLICT (name) DO UPDATE SET mark = excluded.mark", one.name, one.mark.String)
		default:
			// Nothing changed since: the table stands where it stood.
			_, err = tx.Exec("INSERT INTO "+marks+" VALUES (?, NULL) ON CONFLICT (name) DO NOTHING", one.name)
		}
		if err != nil {
			return nil, nil, err
		}
	}

	var dropped []string
	if dropGone {
		names, err := tx.Query("SELECT name FROM " + marks + " ORDER BY name")
		if err != nil {
			return nil, nil, err
		}
		var gone []string
		for names.Next() {
			var name string
			if err := names.Scan(&name); err != nil {
				names.Close()
				return nil, nil, err
			}
			if !slices.Contains(tables, name) {
				gone = append(gone, name)
			}
		}
		if err := names.Close(); err != nil {
			return nil, nil, err
		}
		for _, name := range gone {
			if _, err := tx.Exec("DROP TABLE IF EXISTS main." + quote(name)); err != nil {
				return nil, nil, err
			}
			if _, err := tx.Exec("DELETE FROM "+marks+" WHERE name = ?", name); err != nil {
				return nil, nil, err
			}
			dropped = append(dropped, name)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, err
	}
	return out, dropped, nil
}

type column struct {
	name string
	key  bool
}

func columnsOf(tx *sql.Tx, schema, table string) ([]column, error) {
	rows, err := tx.Query("SELECT name, pk FROM pragma_table_info(?, ?) ORDER BY cid", table, schema)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []column
	for rows.Next() {
		var c column
		var key int
		if err := rows.Scan(&c.name, &key); err != nil {
			return nil, err
		}
		c.key = key > 0
		out = append(out, c)
	}
	return out, rows.Err()
}

// applyTable writes one table of the staging database into the data
// database: all its rows when whole, else the changes it holds.
func applyTable(tx *sql.Tx, name string, whole, allowRemoval bool) (counts, error) {
	var c counts
	target, source := "main."+quote(name), "s."+quote(name)
	var exists int
	if err := tx.QueryRow("SELECT count(*) FROM main.sqlite_master WHERE type = 'table' AND name = ?", name).Scan(&exists); err != nil {
		return c, err
	}
	if exists == 0 {
		var made string
		if err := tx.QueryRow("SELECT sql FROM s.sqlite_master WHERE type = 'table' AND name = ?", name).Scan(&made); err != nil {
			return c, err
		}
		if _, err := tx.Exec(made); err != nil {
			return c, err
		}
	}
	staged, err := columnsOf(tx, "s", name)
	if err != nil {
		return c, err
	}
	present, err := columnsOf(tx, "main", name)
	if err != nil {
		return c, err
	}
	var keys []string
	for _, col := range present {
		if col.key {
			keys = append(keys, col.name)
		}
	}
	if len(keys) != 1 || keys[0] != "id" {
		return c, fmt.Errorf("the table %s of the data database is not keyed by id alone, so it was not made by the table %s of %s/: remove it, or name the table otherwise", name, name, Folder)
	}
	has := func(list []column, name string) bool {
		return slices.ContainsFunc(list, func(col column) bool { return col.name == name })
	}
	for _, col := range staged {
		if !has(present, col.name) {
			if _, err := tx.Exec("ALTER TABLE " + target + " ADD COLUMN " + quote(col.name)); err != nil {
				return c, err
			}
			present = append(present, col)
		}
	}
	// A column the rows did not bring is empty in them.
	value := func(column string) string {
		if has(staged, column) {
			return "n." + quote(column)
		}
		return "NULL"
	}

	missing := `"id" NOT IN (SELECT "id" FROM ` + source + ")"
	if whole {
		var total, gone int64
		if err := tx.QueryRow("SELECT count(*) FROM " + target).Scan(&total); err != nil {
			return c, err
		}
		if err := tx.QueryRow("SELECT count(*) FROM " + target + " WHERE " + missing).Scan(&gone); err != nil {
			return c, err
		}
		if gone > 10 && gone*2 > total && !allowRemoval {
			return c, fmt.Errorf("all() of the table %s would remove %d of its %d rows: a source that answered with nothing is likelier than one that lost them. If it did lose them, update again with -allow-removal", name, gone, total)
		}
		result, err := tx.Exec("DELETE FROM " + target + " WHERE " + missing)
		if err != nil {
			return c, err
		}
		c.removed, _ = result.RowsAffected()
	} else {
		result, err := tx.Exec(`DELETE FROM `+target+` WHERE "id" IN (SELECT id FROM s._shugo_drop WHERE name = ?) AND `+missing, name)
		if err != nil {
			return c, err
		}
		c.removed, _ = result.RowsAffected()
	}

	// The rows that differ are found from the staging table, a few rows
	// when the table gave its changes, and looked up in the data database by
	// their key: an UPDATE … FROM would let SQLite walk the whole table.
	var columns, values, differs []string
	for _, col := range present {
		if col.name == "id" {
			continue
		}
		columns = append(columns, quote(col.name))
		values = append(values, value(col.name))
		differs = append(differs, "o."+quote(col.name)+" IS NOT "+value(col.name))
	}
	if len(columns) > 0 {
		result, err := tx.Exec("UPDATE " + target + " SET (" + strings.Join(columns, ", ") + ") = (SELECT " + strings.Join(values, ", ") + " FROM " + source + ` AS n WHERE n."id" = ` + target + `."id")` +
			` WHERE "id" IN (SELECT n."id" FROM ` + source + " AS n CROSS JOIN " + target + ` AS o ON o."id" = n."id" WHERE ` + strings.Join(differs, " OR ") + ")")
		if err != nil {
			return c, err
		}
		c.changed, _ = result.RowsAffected()
	}
	var names []string
	for _, col := range staged {
		names = append(names, quote(col.name))
	}
	list := strings.Join(names, ", ")
	result, err := tx.Exec("INSERT INTO " + target + " (" + list + ") SELECT " + list + " FROM " + source + ` WHERE "id" NOT IN (SELECT "id" FROM ` + target + ")")
	if err != nil {
		return c, err
	}
	c.added, _ = result.RowsAffected()
	return c, nil
}

func quote(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}
