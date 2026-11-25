package onlyread

import (
	"encoding/binary"
	"errors"
)

// Entry is a row of the schema of a database: a table, an index, a view or a
// trigger. SQL is nothing for an index that SQLite makes itself.
type Entry struct{ Type, Name, Table, SQL string }

// What Shugo writes: pages of four kilobytes, text in UTF-8, and a schema that
// takes a page or a few.
const (
	pageSize   = 4096
	maxPages   = 16
	maxEntries = 500
	maxDepth   = 4
)

// ErrSchema tells that a file is not one Shugo made.
var ErrSchema = errors.New("not a file that Shugo made")

// schema reads the rows of the schema of a file through its pages, and gives
// the pages. It takes no length or place in them on trust.
func schema(read func(page int) ([]byte, error)) ([]Entry, map[int][]byte, error) {
	w := walk{read: read, pages: map[int][]byte{}}
	if err := w.page(1, 0); err != nil {
		return nil, nil, err
	}
	return w.entries, w.pages, nil
}

type walk struct {
	read    func(page int) ([]byte, error)
	pages   map[int][]byte
	entries []Entry
}

func (w *walk) page(number, depth int) error {
	if number < 1 || depth >= maxDepth || len(w.pages) == maxPages || w.pages[number] != nil {
		return ErrSchema
	}
	page, err := w.read(number)
	if err != nil {
		return err
	}
	w.pages[number] = page
	head := 0
	if number == 1 {
		if string(page[:16]) != "SQLite format 3\x00" || binary.BigEndian.Uint16(page[16:]) != pageSize ||
			page[20] != 0 || binary.BigEndian.Uint32(page[56:]) != 1 {
			return ErrSchema
		}
		head = 100
	}
	if page[head] != leaf && page[head] != interior {
		return ErrSchema
	}
	cells := int(binary.BigEndian.Uint16(page[head+3:]))
	first := head + 8
	if page[head] == interior {
		first += 4
	}
	if cells > maxEntries || first+2*cells > pageSize {
		return ErrSchema
	}
	for i := range cells {
		at := int(binary.BigEndian.Uint16(page[first+2*i:]))
		switch {
		case page[head] == leaf && at < pageSize:
			entry, err := row(page[at:])
			if err != nil {
				return err
			}
			if w.entries = append(w.entries, entry); len(w.entries) > maxEntries {
				return ErrSchema
			}
		case page[head] == interior && at+4 <= pageSize:
			if err := w.page(int(binary.BigEndian.Uint32(page[at:])), depth+1); err != nil {
				return err
			}
		default:
			return ErrSchema
		}
	}
	if page[head] == interior {
		return w.page(int(binary.BigEndian.Uint32(page[head+8:])), depth+1)
	}
	return nil
}

// The kinds of pages of a table.
const (
	interior = 5
	leaf     = 13
)

// row reads a row of the schema, which lies whole in its page.
func row(cell []byte) (Entry, error) {
	size, n := varint(cell)
	if n == 0 || size > pageSize-35 {
		return Entry{}, ErrSchema
	}
	cell = cell[n:]
	if _, n = varint(cell); n == 0 || n+int(size) > len(cell) {
		return Entry{}, ErrSchema
	}
	data := cell[n : n+int(size)]
	header, n := varint(data)
	if n == 0 || header < uint64(n) || header > uint64(len(data)) {
		return Entry{}, ErrSchema
	}
	var texts [5]string
	at, body := n, int(header)
	for i := range texts {
		kind, n := varint(data[at:header])
		if n == 0 {
			return Entry{}, ErrSchema
		}
		at += n
		length := 0
		switch {
		case kind <= 4:
			length = int(kind)
		case kind == 5:
			length = 6
		case kind == 6 || kind == 7:
			length = 8
		case kind == 10 || kind == 11:
			return Entry{}, ErrSchema
		case kind > 12:
			length = int(kind-12) / 2
		}
		if body+length > len(data) || body+length < body {
			return Entry{}, ErrSchema
		}
		if kind > 12 && kind%2 == 1 {
			texts[i] = string(data[body : body+length])
		} else if i != 3 && kind != 0 {
			return Entry{}, ErrSchema // a row of the schema holds text
		}
		body += length
	}
	return Entry{Type: texts[0], Name: texts[1], Table: texts[2], SQL: texts[4]}, nil
}

// varint reads a number the way SQLite writes it, and how many bytes it took.
func varint(b []byte) (v uint64, n int) {
	for n < len(b) && n < 9 {
		c := b[n]
		n++
		if n == 9 {
			return v<<8 | uint64(c), n
		}
		v = v<<7 | uint64(c&0x7f)
		if c < 0x80 {
			return v, n
		}
	}
	return 0, 0
}
