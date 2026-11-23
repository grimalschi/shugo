package data

import (
	"bytes"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
)

// Change is one row that is not what it was when the journal was read last:
// added (Old is nil), removed (New is nil), or holding other values. The
// values stand in the order of the columns of the table; each is nil, an
// int64, a float64 or a string.
type Change struct {
	Table    *Table
	Old, New []any
}

// Differs tells whether the value of a column is not what it was. In a row
// that was added or removed every value is.
func (c *Change) Differs(column int) bool {
	return c.Old == nil || c.New == nil || c.Old[column] != c.New[column]
}

// Position returns where the journal stands: the number of its latest line.
// What is read from the database after this moment holds every change up to
// that line at the least.
func (d *DB) Position() (int64, error) {
	tx, err := d.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	return position(tx)
}

func position(tx *sql.Tx) (at int64, err error) {
	// The journal may be empty: its lines are dropped once they are read.
	err = tx.QueryRow("SELECT seq FROM sqlite_sequence WHERE name = ?", journal).Scan(&at)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return at, err
}

// Moved tells whether the data may be other than it was when the journal
// stood at after: the journal has new lines, or it is no longer in place for
// the tables as they are. Whatever else is written to the file — an index
// that Shugo makes, lines of the journal that are dropped — moves nothing.
func (d *DB) Moved(after int64) (bool, error) {
	tx, err := d.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	_, _, _, inPlace, err := journaled(tx)
	if err != nil || !inPlace {
		return true, err
	}
	at, err := position(tx)
	return at != after, err
}

// Batch and BatchBytes bound what EachChange holds in memory: it gives
// visit the changes it has made when they are Batch rows, or when those
// rows, as they were and as they are, take BatchBytes; and it reads the
// journal ahead by as much. A change of any size takes the memory of a
// batch, and a batch of large rows holds fewer of them.
var (
	Batch      = 1000
	BatchBytes = 8 << 20
)

// EachChange gives visit the rows that are not what they were when the
// journal stood at after, a batch at a time, and returns where the journal
// stands now. A row that was touched and holds what it held is not among
// them.
//
// lost tells that the journal cannot say what has changed since then: lines
// after that position were dropped on behalf of someone else, or the
// position is not of this journal. Then everything may have changed, and
// visit is not called.
//
// The lines up to after are dropped: whoever asks has dealt with them.
func (d *DB) EachChange(after int64, visit func([]Change) error) (now int64, lost bool, err error) {
	tx, err := d.db.Begin()
	if err != nil {
		return 0, false, err
	}
	defer tx.Rollback()
	if now, err = position(tx); err != nil {
		return 0, false, err
	}
	var dropped int64
	if err := tx.QueryRow("SELECT value FROM " + settings + " WHERE name = 'dropped'").Scan(&dropped); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, false, err
	}
	if after < dropped || after > now {
		return now, true, nil
	}

	// The batch of changes made so far, and the bytes of its rows.
	var changes []Change
	held := 0
	give := func() error {
		if len(changes) == 0 {
			return nil
		}
		err := visit(changes)
		changes, held = nil, 0
		return err
	}
	// add makes the change of a row from what it was and what it is now,
	// unless it holds what it held.
	add := func(table *Table, old sql.NullString, row string, there bool) error {
		change := Change{Table: table}
		var err error
		if old.Valid {
			if change.Old, err = values(old.String, len(table.Columns)); err != nil {
				return fmt.Errorf("the journal of the table %s: %w", table.Name, err)
			}
		}
		if there {
			if change.New, err = values(row, len(table.Columns)); err != nil {
				return err
			}
		}
		if change.Old == nil && change.New == nil {
			return nil // added and removed since
		}
		if change.Old != nil && change.New != nil && slices.Equal(change.Old, change.New) {
			return nil
		}
		changes = append(changes, change)
		if held += len(old.String) + len(row); len(changes) >= Batch || held >= BatchBytes {
			return give()
		}
		return nil
	}

	// Of every row only its first line counts: it tells what the row was
	// before all that happened to it since. SQLite finds those lines, in the
	// order they were written; they are read ahead by a batch, and then what
	// their rows are now is read a few hundred at a time.
	type touched struct {
		id  any
		key string
		old sql.NullString
	}
	var tables []*Table
	pending := map[*Table][]touched{}
	count, size := 0, 0
	flush := func() error {
		for _, table := range tables {
			key := quote(table.Columns[table.Key])
			for chunk := range slices.Chunk(pending[table], 500) {
				ids := make([]any, len(chunk))
				left := make(map[string]int, len(chunk))
				for i, one := range chunk {
					ids[i], left[one.key] = one.id, i
				}
				found, err := tx.Query("SELECT "+key+", "+table.row("")+" FROM "+quote(table.Name)+" WHERE "+key+" IN (?"+strings.Repeat(", ?", len(ids)-1)+")", ids...)
				if err != nil {
					return err
				}
				for found.Next() {
					var id any
					var row string
					if err := found.Scan(&id, &row); err != nil {
						found.Close()
						return err
					}
					k := string(Key([]any{plain(id)}))
					i, ok := left[k]
					if !ok {
						continue
					}
					delete(left, k)
					if err := add(table, chunk[i].old, row, true); err != nil {
						found.Close()
						return err
					}
				}
				if err := found.Close(); err != nil {
					return err
				}
				for _, one := range chunk {
					if _, gone := left[one.key]; gone {
						if err := add(table, one.old, "", false); err != nil {
							return err
						}
					}
				}
			}
		}
		tables, pending, count, size = tables[:0], map[*Table][]touched{}, 0, 0
		return nil
	}
	lines, err := tx.Query("SELECT tbl, id, old FROM "+journal+" WHERE seq IN (SELECT min(seq) FROM "+journal+" WHERE seq > ? GROUP BY tbl, id) ORDER BY seq", after)
	if err != nil {
		return 0, false, err
	}
	for lines.Next() {
		var name string
		var one touched
		if err := lines.Scan(&name, &one.id, &one.old); err != nil {
			lines.Close()
			return 0, false, err
		}
		table := d.tables[name]
		if table == nil {
			continue // of a table that is gone: its journal would have another name
		}
		one.key = string(Key([]any{plain(one.id)}))
		if _, seen := pending[table]; !seen {
			tables = append(tables, table)
		}
		pending[table] = append(pending[table], one)
		if count, size = count+1, size+len(one.old.String); count >= Batch || size >= BatchBytes {
			if err := flush(); err != nil {
				lines.Close()
				return 0, false, err
			}
		}
	}
	if err := lines.Close(); err != nil {
		return 0, false, err
	}
	if err := flush(); err != nil {
		return 0, false, err
	}
	if err := give(); err != nil {
		return 0, false, err
	}

	if after > dropped {
		if _, err := tx.Exec("DELETE FROM "+journal+" WHERE seq <= ?", after); err != nil {
			return 0, false, err
		}
		if _, err := tx.Exec("INSERT INTO "+settings+" (name, value) VALUES ('dropped', ?) ON CONFLICT (name) DO UPDATE SET value = excluded.value", after); err != nil {
			return 0, false, err
		}
	}
	return now, false, tx.Commit()
}

// values reads a row that the database wrote as a JSON list.
func values(text string, columns int) ([]any, error) {
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.UseNumber()
	var row []any
	if err := decoder.Decode(&row); err != nil || len(row) != columns {
		return nil, fmt.Errorf("a row of %d values is written as %.80s", columns, text)
	}
	for i, value := range row {
		row[i] = plain(value)
	}
	return row, nil
}

// plain gives a value one of the forms that values are compared in: nil,
// int64, float64 or string. SQLite finds 5 and 5.0 equal, so a whole
// number is an int64 however it was written.
func plain(value any) any {
	switch v := value.(type) {
	case nil, int64, string:
		return v
	case json.Number:
		if whole, err := v.Int64(); err == nil {
			return whole
		}
		real, _ := v.Float64()
		return plain(real)
	case float64:
		if v == math.Trunc(v) && math.Abs(v) < 1<<62 {
			return int64(v)
		}
		return v
	case bool:
		if v {
			return int64(1)
		}
		return int64(0)
	case []byte:
		return "\x01" + strings.ToUpper(fmt.Sprintf("%x", v))
	default:
		return fmt.Sprint(v)
	}
}

// Key writes a list of values as bytes, so that two lists are written alike
// exactly when SQLite finds each value of one equal to the value of the
// other at its place. Values come as plain gives them, or as JSON does. A
// list of no values is a byte of its own: no bytes at all would be taken
// for no key.
func Key(list []any) []byte {
	var out bytes.Buffer
	if len(list) == 0 {
		out.WriteByte(4)
	}
	for _, value := range list {
		switch v := plain(value).(type) {
		case nil:
			out.WriteByte(0)
		case int64:
			out.WriteByte(1)
			out.Write(binary.BigEndian.AppendUint64(nil, uint64(v)))
		case float64:
			out.WriteByte(2)
			out.Write(binary.BigEndian.AppendUint64(nil, math.Float64bits(v)))
		case string:
			out.WriteByte(3)
			out.Write(binary.AppendUvarint(nil, uint64(len(v))))
			out.WriteString(v)
		}
	}
	return out.Bytes()
}
