package search

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/grimalschi/shugo/internal/onlyread"
)

// OpenShown opens the index of a site that is shown, which lies in a folder. It
// reads the file and nothing beside it.
func OpenShown(folder, name string) (*Index, error) {
	file, err := onlyread.Open(folder, name)
	if err != nil {
		return nil, err
	}
	var index *Index
	db, err := file.SQLite(checkSchema)
	if err == nil {
		index, err = describe(db)
	}
	if err != nil {
		file.Close()
		return nil, err
	}
	index.close = file.Close
	return index, nil
}

// What an index holds besides its records and their indexes, as SQLite keeps
// it. Only the records' columns and the indexes of them differ.
var (
	fixedSchema     []string
	fixedSchemaErr  error
	fixedSchemaOnce sync.Once
	recordsTable    = regexp.MustCompile(`^CREATE TABLE records\((c\d+(,c\d+)*)?\)$`)
	recordsIndex    = regexp.MustCompile(`^CREATE INDEX records_(c\d+) ON records\((c\d+)\)$`)
)

var errFormat = errors.New("this is not an index of a search that this version of Shugo makes")

// checkSchema takes the schema of an index that this version of Shugo makes.
func checkSchema(entries []onlyread.Entry) error {
	fixedSchemaOnce.Do(func() { fixedSchema, fixedSchemaErr = fixed() })
	if fixedSchemaErr != nil {
		return fixedSchemaErr
	}
	records, named := false, map[string]bool{}
	for _, e := range entries {
		line := strings.Join([]string{e.Type, e.Name, e.Table, e.SQL}, "\x00")
		switch {
		case e.Type == "table" && e.Name == "records" && e.Table == "records" && recordsTable.MatchString(e.SQL):
			records = true
		case e.Type == "index" && e.Table == "records" && recordsIndex.MatchString(e.SQL):
			m := recordsIndex.FindStringSubmatch(e.SQL)
			if m[1] != m[2] || e.Name != "records_"+m[1] {
				return errFormat
			}
		case slices.Contains(fixedSchema, line):
		default:
			return errFormat
		}
		if named[line] {
			return errFormat
		}
		named[line] = true
	}
	if !records || !named["table\x00meta\x00meta\x00CREATE TABLE meta(json TEXT NOT NULL)"] {
		return errFormat
	}
	return nil
}

// fixed makes the schema of an index of a text search in memory, and gives
// what does not depend on its columns.
func fixed() ([]string, error) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return nil, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	ctx := context.Background()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err := createIndexTables(ctx, tx, indexMetadata{Columns: []string{"a"}}, true); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, "ANALYZE"); err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT type, name, tbl_name, coalesce(sql, '') FROM sqlite_schema WHERE name <> 'records'")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var lines []string
	for rows.Next() {
		var t, n, b, q string
		if err := rows.Scan(&t, &n, &b, &q); err != nil {
			return nil, err
		}
		lines = append(lines, strings.Join([]string{t, n, b, q}, "\x00"))
	}
	return lines, rows.Err()
}
