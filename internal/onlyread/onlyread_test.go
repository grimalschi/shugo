package onlyread

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"
)

// file makes a SQLite file of statements in a folder and gives its path.
func file(t *testing.T, statements ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "a.db")
	write(t, path, statements...)
	return path
}

func write(t *testing.T, path string, statements ...string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, s := range statements {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
}

// entries reads the schema of a file, through a connection that is closed.
func entries(t *testing.T, path string) ([]Entry, error) {
	t.Helper()
	f, err := Open(filepath.Dir(path), filepath.Base(path))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var got []Entry
	db, err := f.SQLite(func(schema []Entry) error { got = schema; return nil })
	if err == nil {
		_, err = db.Exec("SELECT count(*) FROM sqlite_schema")
	}
	return got, err
}

func TestReadsTheSchema(t *testing.T) {
	path := file(t, "CREATE TABLE a (x TEXT PRIMARY KEY, y INTEGER)", "CREATE INDEX a_y ON a (y)", "CREATE VIEW v AS SELECT x FROM a", "INSERT INTO a VALUES ('one', 1)")
	got, err := entries(t, path)
	if err != nil {
		t.Fatal(err)
	}
	want := []Entry{
		{"table", "a", "a", "CREATE TABLE a (x TEXT PRIMARY KEY, y INTEGER)"},
		{"index", "sqlite_autoindex_a_1", "a", ""},
		{"index", "a_y", "a", "CREATE INDEX a_y ON a (y)"},
		{"view", "v", "v", "CREATE VIEW v AS SELECT x FROM a"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("read\n%v\nwant\n%v", got, want)
	}

	// A schema that takes more than a page.
	many := []string{"CREATE TABLE b (x)"}
	for i := range 200 {
		many = append(many, fmt.Sprintf("CREATE INDEX b_%03d ON b (x) WHERE x > %d", i, i))
	}
	path = file(t, many...)
	if got, err = entries(t, path); err != nil || len(got) != 201 {
		t.Errorf("a schema of several pages: %d entries, %v", len(got), err)
	}
}

func TestReadsTheData(t *testing.T) {
	statements := []string{"CREATE TABLE a (x INTEGER PRIMARY KEY, y BLOB)"}
	for i := range 50 {
		statements = append(statements, fmt.Sprintf("INSERT INTO a VALUES (%d, zeroblob(3000))", i))
	}
	path := file(t, statements...)
	f, err := Open(filepath.Dir(path), "a.db")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	db, err := f.SQLite(func([]Entry) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	var n, size int
	if err := db.QueryRow("SELECT count(*), sum(length(y)) FROM a").Scan(&n, &size); err != nil || n != 50 || size != 150_000 {
		t.Errorf("%d rows of %d bytes, %v", n, size, err)
	}
	if _, err := db.Exec("INSERT INTO a VALUES (99, 'x')"); err == nil {
		t.Error("a database opened for reading was written")
	}
	if _, err := db.Exec("CREATE TABLE c (x)"); err == nil {
		t.Error("a table was made in it")
	}
	left, _ := os.ReadDir(filepath.Dir(path))
	if len(left) != 1 {
		t.Errorf("files beside it: %v", left)
	}
}

// A schema of many pages is told of before SQLite parses it, and so is one that
// lies about itself.
func TestRefuses(t *testing.T) {
	bomb := file(t, "CREATE TABLE a (x)")
	db, err := sql.Open("sqlite", bomb)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"PRAGMA writable_schema=ON", "WITH RECURSIVE c(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM c WHERE i < 20000) INSERT INTO sqlite_schema (type, name, tbl_name, rootpage, sql) SELECT 'table', 't'||i, 't'||i, 2, 'CREATE TABLE t'||i||'(a)' FROM c"} {
		if _, err := db.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	start := time.Now()
	if _, err := entries(t, bomb); !errors.Is(err, ErrSchema) {
		t.Errorf("a schema of 20000 tables: %v", err)
	}
	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("it took %v", took)
	}

	one := file(t, "CREATE TABLE a (x)")
	data, err := os.ReadFile(one)
	if err != nil {
		t.Fatal(err)
	}
	for what, change := range map[string]func(b []byte) []byte{
		"another size of page":            func(b []byte) []byte { b[16], b[17] = 0x20, 0; return b },
		"bytes set aside on every page":   func(b []byte) []byte { b[20] = 32; return b },
		"text that is not UTF-8":          func(b []byte) []byte { b[59] = 2; return b },
		"another name":                    func(b []byte) []byte { b[0] = 'x'; return b },
		"a page of the schema of no kind": func(b []byte) []byte { b[100] = 0; return b },
		"a cell outside the page":         func(b []byte) []byte { b[108], b[109] = 0x0f, 0xff; return b },
		"a cell longer than the page":     func(b []byte) []byte { at := int(b[108])<<8 | int(b[109]); b[at] = 0x7f; return b },
		"a schema of no page":             func(b []byte) []byte { b[103], b[104] = 0xff, 0xff; return b },
		"a file of half a page":           func(b []byte) []byte { return b[:2048] },
		"an empty file":                   func(b []byte) []byte { return nil },
	} {
		path := filepath.Join(t.TempDir(), "a.db")
		if err := os.WriteFile(path, change(append([]byte(nil), data...)), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := entries(t, path); err == nil {
			t.Errorf("%s: read", what)
		}
	}
	if got, err := entries(t, one); err != nil || len(got) != 1 {
		t.Errorf("the file itself: %v %v", got, err)
	}

	// Pages that lead to one another.
	loop := append([]byte(nil), data...)
	loop[100], loop[103], loop[104] = interior, 0, 0
	copy(loop[108:], []byte{0, 0, 0, 1})
	path := filepath.Join(t.TempDir(), "a.db")
	os.WriteFile(path, loop, 0o644)
	if _, err := entries(t, path); !errors.Is(err, ErrSchema) {
		t.Errorf("pages in a circle: %v", err)
	}
}

// Whatever becomes of the file, SQLite sees the schema that was checked.
func TestKeepsTheSchemaItChecked(t *testing.T) {
	path := file(t, "CREATE TABLE a (x)", "INSERT INTO a VALUES (1), (2), (3)")
	old := time.Now().Add(-time.Hour)
	os.Chtimes(path, old, old)
	f, err := Open(filepath.Dir(path), "a.db")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	db, err := f.SQLite(func(schema []Entry) error {
		// The file is changed as soon as it has been looked at.
		return rewrite(path, "CREATE TABLE a (x)", "CREATE VIEW a")
	})
	if err != nil {
		t.Fatal(err)
	}
	// Whatever connection reads it.
	for range 3 {
		conn, err := db.Conn(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		var n int
		if err := conn.QueryRowContext(t.Context(), "SELECT count(*) FROM a").Scan(&n); err != nil || n != 3 {
			t.Errorf("%d rows, %v", n, err)
		}
	}
	if !f.Changed() {
		t.Error("the file is told not to have changed")
	}
}

// rewrite puts another text of the same length into the first page.
func rewrite(path, old, with string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	out, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	defer out.Close()
	for i := 0; i+len(old) <= 4096; i++ {
		if string(data[i:i+len(old)]) == old {
			with := []byte(with)
			for len(with) < len(old) {
				with = append(with, ' ')
			}
			_, err := out.WriteAt(with, int64(i))
			return err
		}
	}
	return fmt.Errorf("%q is not in the first page", old)
}

// Only a regular file that lies in the folder is opened, whatever stands for a
// link on the way to it.
func TestLinksAndPipes(t *testing.T) {
	outside, dir := t.TempDir(), t.TempDir()
	write(t, filepath.Join(outside, "a.db"), "CREATE TABLE a (x)")
	os.Mkdir(filepath.Join(dir, "sub"), 0o755)
	write(t, filepath.Join(dir, "a.db"), "CREATE TABLE a (x)")
	write(t, filepath.Join(dir, "sub", "a.db"), "CREATE TABLE a (x)")
	for link, to := range map[string]string{
		"in.db": "a.db", "in": "sub", "sub/up.db": "../a.db", "sub/here.db": "a.db",
		"out.db": filepath.Join(outside, "a.db"), "host.db": "/etc/hostname", "out": outside, "up": "..", "sub/out": "../../" + filepath.Base(outside),
		"loop.db": "loop.db", "loop": "loop",
	} {
		if err := os.Symlink(to, filepath.Join(dir, filepath.FromSlash(link))); err != nil {
			t.Fatal(err)
		}
	}
	syscall.Mkfifo(filepath.Join(dir, "pipe.db"), 0o644)
	os.Mkdir(filepath.Join(dir, "folder.db"), 0o755)
	back := "../" + filepath.Base(dir) + "/a.db"

	want := map[string]bool{
		"a.db": true, "in.db": true, "sub/a.db": true, "in/a.db": true, "sub/up.db": true, "sub/here.db": true,
		"out.db": false, "host.db": false, "out/a.db": false, "sub/out/a.db": false, "up/" + filepath.Base(dir) + "/a.db": false,
		"pipe.db": false, "folder.db": false, "sub": false, "loop.db": false, "loop/a.db": false, "none.db": false, "none/a.db": false, "a.db/a.db": false,
		"../a.db": false, back: false, "sub/../a.db": false, "/etc/hostname": false, filepath.Join(dir, "a.db"): false, "": false, ".": false, "a.db\x00": false,
	}
	done := make(chan map[string]error, 1)
	go func() {
		got := map[string]error{}
		for name := range want {
			f, err := Open(dir, name)
			if err == nil {
				_, err = f.SQLite(func([]Entry) error { return nil })
				f.Close()
			}
			got[name] = err
		}
		done <- got
	}()
	select {
	case got := <-done:
		for name, err := range got {
			if (err == nil) != want[name] {
				t.Errorf("%q: %v, want %v", name, err, want[name])
			}
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a reader is held")
	}
}

// A folder that another takes the place of is not read any more.
func TestFolderInItsPlace(t *testing.T) {
	site := t.TempDir()
	out := filepath.Join(site, "out")
	lay := func(dir, table string) {
		t.Helper()
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(dir, "a.db"), "CREATE TABLE "+table+" (x)")
	}
	open := func(want string) *File {
		t.Helper()
		f, err := Open(site, "out/a.db")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.Close() })
		if _, err := f.SQLite(func(schema []Entry) error {
			if schema[0].Name != want {
				t.Errorf("%s was read, not %s", schema[0].Name, want)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if f.Replaced() || f.Changed() {
			t.Error("a file that has just been opened")
		}
		return f
	}
	// replaced tells of a file that another has taken the place of, which it does
	// not know of itself.
	replaced := func(f *File) {
		t.Helper()
		if !f.Replaced() || f.Changed() {
			t.Errorf("replaced %v, changed %v", f.Replaced(), f.Changed())
		}
	}
	lay(out, "first")
	first := open("first")
	// Removed and made anew, put in place of the other, or a link now.
	if err := os.RemoveAll(out); err != nil {
		t.Fatal(err)
	}
	replaced(first)
	if _, err := Open(site, "out/a.db"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a folder that is gone: %v", err)
	}
	lay(out, "second")
	replaced(first)
	second := open("second")
	lay(out+".new", "third")
	os.Rename(out, out+".old")
	os.Rename(out+".new", out)
	replaced(second)
	third := open("third")
	other := t.TempDir()
	lay(filepath.Join(other, "out"), "another")
	os.Rename(out, out+".third")
	os.Symlink(filepath.Join(other, "out"), out)
	replaced(third)
	if f, err := Open(site, "out/a.db"); err == nil {
		t.Error("the file of another site was opened")
		f.Close()
	}
	os.Remove(out)
	os.Symlink(out+".third", out)
	if !third.Replaced() {
		t.Error("a link that starts outside of the site was followed")
	}
	os.Remove(out)
	os.Symlink("out.third", out)
	if third.Replaced() {
		t.Error("a link within the site leads to the same file")
	}
	open("third")
	// A file that has become longer, or that another is written into, is the same
	// file and has changed.
	old := time.Now().Add(-time.Hour)
	os.Chtimes(filepath.Join(out, "a.db"), old, old)
	if third.Replaced() || !third.Changed() {
		t.Error("a file of another time")
	}
	f := open("third")
	if err := os.Truncate(filepath.Join(out, "a.db"), 100); err != nil {
		t.Fatal(err)
	}
	os.Chtimes(filepath.Join(out, "a.db"), old, old)
	if f.Replaced() || !f.Changed() {
		t.Error("a file of another size")
	}
	// The folder of the site itself may be a link, which is the host's.
	link := filepath.Join(t.TempDir(), "current")
	os.Symlink(other, link)
	if f, err := Open(link, "out/a.db"); err != nil {
		t.Error(err)
	} else {
		f.Close()
	}
}

// Nothing is kept of a file that is closed.
func TestClosed(t *testing.T) {
	path := file(t, "CREATE TABLE a (x)")
	f, err := Open(filepath.Dir(path), "a.db")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.SQLite(func([]Entry) error { return errors.New("not this one") }); err == nil || err.Error() != "not this one" {
		t.Error(err)
	}
	db, err := f.SQLite(func([]Entry) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("SELECT 1"); err != nil {
		t.Error(err)
	}
	if err := f.Close(); err != nil {
		t.Error(err)
	}
	if _, err := (files{}).Open(f.number); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the number of a closed file: %v", err)
	}
	if _, err := f.Stat(); err == nil || !f.Changed() {
		t.Errorf("a file that is closed: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(reading) != 0 {
		t.Errorf("%d files are known", len(reading))
	}
}

// A name with what means something in an address is a name.
func TestNames(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a #?%2F&b.db")
	db, err := sql.Open("sqlite", "file:"+strings.NewReplacer("#", "%23", "?", "%3f", "%", "%25", " ", "%20").Replace(path))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("CREATE TABLE a (x)"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if got, err := entries(t, path); err != nil || len(got) != 1 {
		t.Errorf("%v %v", got, err)
	}
}

func TestQuiet(t *testing.T) {
	path := file(t, "CREATE TABLE a (x)")
	quiet := func() time.Duration {
		t.Helper()
		f, err := Open(filepath.Dir(path), "a.db")
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		return f.Quiet()
	}
	now := time.Now()
	os.Chtimes(path, now, now)
	if q := quiet(); q > 10*time.Second {
		t.Errorf("a file that has just changed: %v", q)
	}
	for _, at := range []time.Duration{-time.Hour, time.Hour} { // a time that is yet to come is none of a change just made
		os.Chtimes(path, now.Add(at), now.Add(at))
		if q := quiet(); q < 50*time.Minute || q > 70*time.Minute {
			t.Errorf("a file that changed %v from now: %v", at, q)
		}
	}
}
