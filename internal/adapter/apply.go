package adapter

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	_ "modernc.org/sqlite"

	"github.com/grimalschi/shugo/internal/project"
)

// marks is the table of the data database where the adapter keeps a line
// for every table of data/ it has written: the table's name; the latest
// updated_at or deleted_at the table has given, if it gives changes; and
// the code that gave all its rows, as Codes tells it, while no other code
// has given some of them since. Shugo does not keep a journal of its own
// tables.
const marks = "_shugo_adapter"

// layMarks makes the table of marks, or gives one of an earlier Shugo its
// column of code.
func layMarks(tx *sql.Tx) error {
	if _, err := tx.Exec("CREATE TABLE IF NOT EXISTS " + marks + " (name TEXT PRIMARY KEY, mark TEXT, code TEXT) WITHOUT ROWID"); err != nil {
		return err
	}
	var coded int
	if err := tx.QueryRow("SELECT count(*) FROM pragma_table_info(?) WHERE name = 'code'", marks).Scan(&coded); err != nil {
		return err
	}
	if coded == 0 {
		_, err := tx.Exec("ALTER TABLE " + marks + " ADD COLUMN code TEXT")
		return err
	}
	return nil
}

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

// Kept reads, from the data database at path, the code that gave all the
// rows of every table, as Codes tells it. A database that is not there, or
// one an earlier Shugo wrote, tells of none.
func Kept(path string) (map[string]string, error) {
	out := map[string]string{}
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}
	db, err := open(path, "ro")
	if err != nil {
		return nil, err
	}
	defer db.Close()
	var coded int
	if err := db.QueryRow("SELECT count(*) FROM pragma_table_info(?) WHERE name = 'code'", marks).Scan(&coded); err != nil || coded == 0 {
		return out, err
	}
	rows, err := db.Query("SELECT name, code FROM " + marks + " WHERE code IS NOT NULL")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var name, code string
		if err := rows.Scan(&name, &code); err != nil {
			return nil, err
		}
		out[name] = code
	}
	return out, rows.Err()
}

// Copy makes the data database at to a copy of the one at from, as it
// stands at one moment, even while another process writes it. Nothing may
// hold to open.
func Copy(from, to string) error {
	db, err := open(from, "ro")
	if err != nil {
		return err
	}
	defer db.Close()
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	next := to + ".next"
	os.Remove(next)
	if _, err := db.Exec("VACUUM INTO ?", next); err != nil {
		os.Remove(next)
		return fmt.Errorf("copying %s: %w", from, err)
	}
	// The files SQLite keeps beside a database belong to the one that was
	// there before.
	for _, beside := range []string{"-wal", "-shm", "-journal"} {
		if err := os.Remove(to + beside); err != nil && !errors.Is(err, fs.ErrNotExist) {
			os.Remove(next)
			return err
		}
	}
	return os.Rename(next, to)
}

// Drop drops, from the data database of the project, the tables whose
// files are gone from data/, and returns their names.
func Drop(p *project.Project) ([]string, error) {
	database := p.Data()
	if _, err := os.Stat(database); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	tables, err := Tables(p)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, t := range tables {
		names = append(names, t.Name)
	}
	db, err := open(database, "rw")
	if err != nil {
		return nil, err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err := layMarks(tx); err != nil {
		return nil, err
	}
	dropped, err := dropTablesGone(tx, names)
	if err != nil {
		return nil, err
	}
	return dropped, tx.Commit()
}

// apply writes the staging database into the data database in one
// transaction. A table that gave all its rows takes their place; a table
// that gave changes adds, changes and removes the rows it named. Only rows
// that differ are written, so the journal the triggers of Shugo keep gets
// exactly the rows that changed. With dropGone, the tables of files no
// longer among tables go away. Codes are what Codes tells of the tables
// that were called.
func apply(database, staging string, tables []string, dropGone, allowRemoval bool, codes map[string]string) (map[string]counts, []string, error) {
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
	if err := layMarks(tx); err != nil {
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
			_, err = tx.Exec("INSERT INTO "+marks+" (name, mark) VALUES (?, NULL) ON CONFLICT (name) DO UPDATE SET mark = NULL", one.name)
		case one.mark.Valid:
			_, err = tx.Exec("INSERT INTO "+marks+" (name, mark) VALUES (?, ?) ON CONFLICT (name) DO UPDATE SET mark = excluded.mark", one.name, one.mark.String)
		default:
			// Nothing changed since: the table stands where it stood.
			_, err = tx.Exec("INSERT INTO "+marks+" (name, mark) VALUES (?, NULL) ON CONFLICT (name) DO NOTHING", one.name)
		}
		if err != nil {
			return nil, nil, err
		}
		if one.mode == "all" {
			// All the rows come from this code.
			_, err = tx.Exec("UPDATE "+marks+" SET code = ? WHERE name = ?", nullable(codes[one.name]), one.name)
		} else {
			// Changes that other code gave mix with rows of the code before.
			_, err = tx.Exec("UPDATE "+marks+" SET code = NULL WHERE name = ? AND code IS NOT ?", one.name, nullable(codes[one.name]))
		}
		if err != nil {
			return nil, nil, err
		}
	}

	var dropped []string
	if dropGone {
		if dropped, err = dropTablesGone(tx, tables); err != nil {
			return nil, nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, err
	}
	return out, dropped, nil
}

// dropTablesGone drops the tables that the adapter wrote and that are no
// longer among tables, and returns their names.
func dropTablesGone(tx *sql.Tx, tables []string) ([]string, error) {
	names, err := tx.Query("SELECT name FROM " + marks + " ORDER BY name")
	if err != nil {
		return nil, err
	}
	var gone []string
	for names.Next() {
		var name string
		if err := names.Scan(&name); err != nil {
			names.Close()
			return nil, err
		}
		if !slices.Contains(tables, name) {
			gone = append(gone, name)
		}
	}
	if err := names.Close(); err != nil {
		return nil, err
	}
	for _, name := range gone {
		if _, err := tx.Exec("DROP TABLE IF EXISTS main." + quote(name)); err != nil {
			return nil, err
		}
		if _, err := tx.Exec("DELETE FROM "+marks+" WHERE name = ?", name); err != nil {
			return nil, err
		}
	}
	return gone, nil
}

// nullable is a text that is NULL when empty.
func nullable(text string) any {
	if text == "" {
		return nil
	}
	return text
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
