// Package onlyread opens the files of a site for reading, and nothing else. The
// folder of the site is a path that is trusted, and everything below it is not:
// a file is looked for from the folder every time, and is a regular file that
// lies in it. So a link leads nowhere else, whatever folder on the way it stands
// for, a pipe does not hold the reader, and a folder that another took the place
// of is not read.
//
// A SQLite file is read with nothing beside it: no journal, no file that SQLite
// keeps there, no lock and no map into memory. SQLite sees of a file only what
// this package reads of it, and the schema is checked and kept before SQLite
// sees anything: SQLite parses what a schema says, however much that is, and
// runs what it says whenever a table is read.
package onlyread

import (
	"database/sql"
	"errors"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"

	_ "modernc.org/sqlite"
	"modernc.org/sqlite/vfs"
)

// File is a file that is open for reading.
type File struct {
	*os.File
	Info         fs.FileInfo // as it was when it was opened
	folder, name string

	number string // what SQLite asks for it by
	kept   map[int][]byte
	db     *sql.DB
}

// Open opens a file of a folder. Its name has slashes in it.
func Open(folder, name string) (*File, error) {
	f := &File{folder: folder, name: name}
	err := within(folder, name, func(root *os.Root, name string) (err error) {
		// A pipe is opened without waiting for anyone to write into it.
		if f.File, err = root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0); err != nil {
			return err
		}
		if f.Info, err = f.Stat(); err == nil && !f.Info.Mode().IsRegular() {
			err = errors.New("not a regular file")
		}
		if err != nil {
			f.File.Close()
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return f, nil
}

// Quiet is how far the last change before the file was opened is from now. A
// file can have a time that is yet to come.
func (f *File) Quiet() time.Duration { return time.Since(f.Info.ModTime()).Abs() }

// Changed tells whether the file has changed since it was opened.
func (f *File) Changed() bool {
	now, err := f.File.Stat()
	return err != nil || now.Size() != f.Info.Size() || !now.ModTime().Equal(f.Info.ModTime())
}

// Replaced tells whether the name of the file leads to another now, or nowhere.
func (f *File) Replaced() bool {
	err := within(f.folder, f.name, func(root *os.Root, name string) error {
		info, err := root.Stat(name)
		if err == nil && !os.SameFile(info, f.Info) {
			err = fs.ErrNotExist
		}
		return err
	})
	return err != nil
}

// within opens a folder to find a name in it, and nowhere else.
func within(folder, name string, find func(root *os.Root, name string) error) error {
	name, err := filepath.Localize(name)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(folder)
	if err != nil {
		return err
	}
	defer root.Close()
	return find(root, name)
}

// Check decides by the schema of a file whether it is read.
type Check func(schema []Entry) error

// SQLite asks for the files that are read by their numbers, and for no other.
var (
	mu      sync.Mutex
	last    int
	reading = map[string]*File{}
	numbers = sync.OnceValues(func() (string, error) {
		name, _, err := vfs.New(files{})
		return name, err
	})
)

// SQLite gives the database of the file, if check takes its schema. Closing the
// file closes it.
func (f *File) SQLite(check Check) (*sql.DB, error) {
	entries, kept, err := schema(func(page int) ([]byte, error) {
		data := make([]byte, pageSize)
		_, err := f.ReadAt(data, int64(page-1)*pageSize)
		return data, err
	})
	if err != nil {
		return nil, err
	}
	if err := check(entries); err != nil {
		return nil, err
	}
	system, err := numbers()
	if err != nil {
		return nil, err
	}
	mu.Lock()
	defer mu.Unlock()
	last++
	number := strconv.Itoa(last)
	// What a query sorts stays in memory: there is no place for it among files
	// that are only read.
	options := url.Values{"vfs": {system}, "mode": {"ro"}, "immutable": {"1"}, "_pragma": {"trusted_schema(0)", "cell_size_check(1)", "temp_store(2)"}}
	if f.db, err = sql.Open("sqlite", "file:"+number+"?"+options.Encode()); err != nil {
		return nil, err
	}
	f.number, f.kept, reading[number] = number, kept, f
	return f.db, nil
}

// Close closes the file, and its database if it has one.
func (f *File) Close() error {
	if f.db == nil {
		return f.File.Close()
	}
	mu.Lock()
	delete(reading, f.number)
	mu.Unlock()
	return errors.Join(f.db.Close(), f.File.Close())
}

// files is the file system of SQLite's.
type files struct{}

func (files) Open(number string) (fs.File, error) {
	mu.Lock()
	defer mu.Unlock()
	if f := reading[number]; f != nil {
		return &reader{of: f}, nil
	}
	return nil, fs.ErrNotExist
}

// reader is a file as a connection reads it. The pages of the schema are those
// that were checked, whatever has become of them.
type reader struct {
	of *File
	at int64
}

func (r *reader) Stat() (fs.FileInfo, error) { return r.of.Info, nil }

func (r *reader) Close() error { return nil } // the others read it still

func (r *reader) Seek(offset int64, whence int) (int64, error) {
	if whence != io.SeekStart {
		return 0, errors.New("only from the start")
	}
	r.at = offset
	return offset, nil
}

func (r *reader) Read(b []byte) (int, error) {
	n, err := r.of.ReadAt(b, r.at)
	for page, data := range r.of.kept {
		start := int64(page-1) * pageSize
		if from, to := max(start, r.at), min(start+pageSize, r.at+int64(n)); from < to {
			copy(b[from-r.at:to-r.at], data[from-start:to-start])
		}
	}
	r.at += int64(n)
	return n, err
}
