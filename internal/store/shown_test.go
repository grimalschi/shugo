package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// laid makes an empty store and gives its path.
func laid(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "store.db")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

// update changes pages as an update does, in a process of its own: it opens
// the store, commits and closes it, which puts the journal into the file.
func update(t *testing.T, path string, pages map[string]string) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_txlock=immediate")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	for at, record := range pages {
		if _, err := tx.Exec("INSERT OR REPLACE INTO page (path, hash, record, route, reads, version) VALUES (?, zeroblob(16), ?, 0, x'', 1)", at, []byte(record)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

func shownAt(t *testing.T, path string) *Store {
	t.Helper()
	st := OpenShown(filepath.Dir(path), filepath.Base(path))
	t.Cleanup(func() {
		if err := st.Close(); err != nil {
			t.Error(err)
		}
	})
	return st
}

// page reads a page of a store that is shown.
func page(st *Store, at string) (string, error) {
	var got string
	err := st.View(func(v *View) error {
		data, _, found, err := v.Page(at)
		if err == nil && !found {
			err = errors.New("there is no such page")
		}
		got = string(data)
		return err
	})
	return got, err
}

func fingerprint(t *testing.T, dir string) string {
	t.Helper()
	list, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := ""
	for _, e := range list {
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		info, _ := e.Info()
		out += fmt.Sprintf("%s %x %v\n", e.Name(), sha256.Sum256(data), info.ModTime())
	}
	return out
}

// Showing a store leaves its folder as it was, whatever is in it.
func TestShownTouchesNothing(t *testing.T) {
	path := laid(t)
	update(t, path, map[string]string{"/": "one"})
	time.Sleep(2 * quiet)
	before := fingerprint(t, filepath.Dir(path))
	st := shownAt(t, path)
	for range 20 {
		if got, err := page(st, "/"); err != nil || got != "one" {
			t.Fatalf("%q %v", got, err)
		}
	}
	if after := fingerprint(t, filepath.Dir(path)); after != before {
		t.Errorf("the folder was\n%s\nand is\n%s", before, after)
	}

	// Even where an update has left its journal, unfinished.
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)&_pragma=wal_autocheckpoint(0)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec("UPDATE page SET record = 'two'"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * quiet)
	before = fingerprint(t, filepath.Dir(path))
	if !strings.Contains(before, "store.db-wal") {
		t.Fatal("there is no journal")
	}
	if got, err := page(st, "/"); err != nil || got != "one" {
		t.Errorf("with a journal beside it: %q %v", got, err)
	}
	if after := fingerprint(t, filepath.Dir(path)); after != before {
		t.Errorf("the folder was\n%s\nand is\n%s", before, after)
	}
}

func TestShownSeesUpdates(t *testing.T) {
	path := laid(t)
	update(t, path, map[string]string{"/": "one"})
	st := shownAt(t, path)
	for _, value := range []string{"one", "two", "three", "four"} {
		update(t, path, map[string]string{"/": value})
		start := time.Now()
		if got, err := page(st, "/"); err != nil || got != value {
			t.Fatalf("%q %v", got, err)
		}
		if took := time.Since(start); took > quiet+10*time.Second {
			t.Errorf("it took %v", took)
		}
	}
	// The files of the states before are closed.
	if held := held(path); held > 1 {
		t.Errorf("%d files of the store are open", held)
	}
}

// held tells how many times a file is open.
func held(path string) (count int) {
	if runtime.GOOS != "linux" {
		return 1
	}
	fds, _ := os.ReadDir("/proc/self/fd")
	for _, fd := range fds {
		if to, _ := os.Readlink("/proc/self/fd/" + fd.Name()); to == path {
			count++
		}
	}
	return count
}

// The file is opened once, however many come for it.
func TestShownOpensOnce(t *testing.T) {
	path := laid(t)
	update(t, path, map[string]string{"/": "one"})
	st := shownAt(t, path)
	var group sync.WaitGroup
	for range 50 {
		group.Add(1)
		go func() {
			defer group.Done()
			if got, err := page(st, "/"); err != nil || got != "one" {
				t.Errorf("%q %v", got, err)
			}
		}()
	}
	group.Wait()
	if held := held(path); held > 1 {
		t.Errorf("the file is open %d times", held)
	}
}

// A state that is given up is read to the end by those who read it.
func TestShownOfAFormerState(t *testing.T) {
	path, other := laid(t), laid(t)
	update(t, path, map[string]string{"/": "one"})
	update(t, other, map[string]string{"/": "two"})
	st := shownAt(t, path)
	readings := 0
	if err := st.View(func(v *View) error {
		readings++
		if err := os.Rename(other, path); readings == 1 && err != nil {
			t.Error(err)
		}
		time.Sleep(quiet + 10*time.Millisecond)
		if got, err := page(st, "/"); err != nil || got != "two" {
			t.Errorf("another reads %q %v", got, err)
		}
		data, _, _, err := v.Page("/")
		if string(data) != "one" {
			t.Errorf("a former state holds %q", data)
		}
		return err
	}); err != nil || readings != 1 {
		t.Errorf("%d readings, %v", readings, err)
	}
	if held := held(path); held != 1 {
		t.Errorf("the file is open %d times", held)
	}
}

// A file that has changed while it was opened is opened again, whatever it was.
func TestShownOpensAgain(t *testing.T) {
	path := laid(t)
	update(t, path, map[string]string{"/": "one"})
	change := func(statement string) {
		t.Helper()
		db, _ := sql.Open("sqlite", path)
		defer db.Close()
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	change("CREATE TABLE other (x)")
	time.Sleep(2 * quiet)
	// The check of the schema waits, and the file changes meanwhile.
	checked := make(chan struct{})
	ownSchemaOnce = sync.Once{}
	go ownSchemaOnce.Do(func() { <-checked; ownSchema, ownSchemaErr = schemaOf(schema) })
	time.Sleep(20 * time.Millisecond)
	done := make(chan error)
	st := shownAt(t, path)
	go func() {
		_, err := page(st, "/")
		done <- err
	}()
	time.Sleep(50 * time.Millisecond)
	change("DROP TABLE other")
	close(checked)
	if err := <-done; err != nil {
		t.Error(err)
	}
}

func TestShownWaitsForAQuietFile(t *testing.T) {
	path := laid(t)
	update(t, path, map[string]string{"/": "one"})
	st := shownAt(t, path)
	if _, err := page(st, "/"); err != nil {
		t.Fatal(err)
	}
	touch := func() { now := time.Now(); os.Chtimes(path, now, now) }
	touch()
	start := time.Now()
	if _, err := page(st, "/"); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took < quiet-5*time.Millisecond {
		t.Errorf("a file that has just changed was read after %v", took)
	}

	// A file that never rests is not read, but its visitors are told so.
	touch()
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	go func() {
		for ctx.Err() == nil {
			touch()
			time.Sleep(10 * time.Millisecond)
		}
	}()
	start = time.Now()
	if _, err := page(st, "/"); !errors.Is(err, ErrBusy) {
		t.Errorf("a file that keeps changing: %v", err)
	}
	if took := time.Since(start); took > patience+10*time.Second {
		t.Errorf("it took %v", took)
	}
	stop()

	// Nor is one that rests only as long as nobody has read it.
	start = time.Now()
	if err := st.View(func(*View) error {
		touch()
		time.Sleep(quiet + 10*time.Millisecond)
		return nil
	}); !errors.Is(err, ErrBusy) {
		t.Errorf("a file that changes whenever it is read: %v", err)
	}
	if took := time.Since(start); took > patience+10*time.Second {
		t.Errorf("it took %v", took)
	}
}

// What was read while the file changed is read again.
func TestShownReadsAgain(t *testing.T) {
	path := laid(t)
	update(t, path, map[string]string{"/": "one"})
	st := shownAt(t, path)
	calls := 0
	var got string
	err := st.View(func(v *View) error {
		calls++
		data, _, _, err := v.Page("/")
		got = string(data)
		if calls == 1 {
			update(t, path, map[string]string{"/": "two"})
		}
		return err
	})
	if err != nil || got != "two" || calls != 2 {
		t.Errorf("%q after %d readings, %v", got, calls, err)
	}

	// An error of a reading that the file changed under is not the last word.
	calls = 0
	err = st.View(func(v *View) error {
		calls++
		if calls == 1 {
			update(t, path, map[string]string{"/": "three"})
			return errors.New("the file was in pieces")
		}
		return nil
	})
	if err != nil || calls != 2 {
		t.Errorf("%d readings, %v", calls, err)
	}
	if err = st.View(func(*View) error { return errors.New("wrong in itself") }); err == nil || err.Error() != "wrong in itself" {
		t.Errorf("an error of a reading the file did not change under: %v", err)
	}
}

func TestShownReadsNoStateBetween(t *testing.T) {
	path := laid(t)
	const count = 300
	pages := func(n int) map[string]string {
		out := map[string]string{}
		for i := range count {
			out[fmt.Sprint("/", i)] = fmt.Sprintf("%d %s", n, strings.Repeat("x", 500))
		}
		return out
	}
	update(t, path, pages(0))
	st := shownAt(t, path)
	ctx, stop := context.WithCancel(t.Context())
	var group sync.WaitGroup
	for w := range 4 {
		group.Add(1)
		go func() {
			defer group.Done()
			last := 0
			for ctx.Err() == nil {
				var got [4]string
				err := st.View(func(v *View) error {
					for i := range got {
						data, _, found, err := v.Page(fmt.Sprint("/", (w*7+i*61)%count))
						if err != nil || !found {
							return fmt.Errorf("a page: %v %v", found, err)
						}
						got[i], _, _ = strings.Cut(string(data), " ")
					}
					return nil
				})
				if err != nil && !errors.Is(err, ErrBusy) {
					t.Error(err)
					return
				}
				var n int
				fmt.Sscan(got[0], &n)
				if err == nil && (got[1] != got[0] || got[2] != got[0] || got[3] != got[0] || n < last) {
					t.Errorf("pages of %v, after %d", got, last)
					return
				}
				last = max(last, n)
			}
		}()
	}
	for n := 1; n <= 15; n++ {
		update(t, path, pages(n))
		time.Sleep(90 * time.Millisecond)
	}
	stop()
	group.Wait()
	if got, err := page(st, "/7"); err != nil || !strings.HasPrefix(got, "15 ") {
		t.Errorf("in the end %.5q %v", got, err)
	}
}

func TestShownRefusesOthers(t *testing.T) {
	for what, change := range map[string]string{
		"a view":             "CREATE VIEW v AS SELECT path FROM page",
		"a trigger":          "CREATE TRIGGER t AFTER INSERT ON page BEGIN SELECT 1; END",
		"another table":      "CREATE TABLE other (x)",
		"a missing table":    "DROP TABLE reads",
		"a generated column": "ALTER TABLE gone ADD COLUMN g GENERATED ALWAYS AS (zeroblob(1)) VIRTUAL",
		"another column":     "ALTER TABLE gone ADD COLUMN g TEXT",
		"another index":      "CREATE INDEX i ON page (hash)",
	} {
		path := laid(t)
		update(t, path, map[string]string{"/": "one"})
		db, _ := sql.Open("sqlite", path)
		if _, err := db.Exec(change); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		db.Close()
		st := shownAt(t, path)
		if _, err := page(st, "/"); !errors.Is(err, errFormat) {
			t.Errorf("%s: %v", what, err)
		}
	}
	for what, path := range map[string]string{
		"a folder that is not there": filepath.Join(t.TempDir(), "nothing", "store.db"),
		"a store that is not there":  filepath.Join(t.TempDir(), "store.db"),
	} {
		if _, err := page(shownAt(t, path), "/"); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: %v", what, err)
		}
	}
}

// The folder of a store can be made anew while it is shown, and another can be
// put in its place, which is seen after a moment. Only a link that leads out of
// the site is not followed.
func TestShownFolderInItsPlace(t *testing.T) {
	site := t.TempDir()
	out := filepath.Join(site, "out")
	lay := func(dir, text string) {
		t.Helper()
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		st, err := Open(filepath.Join(dir, "store.db"))
		if err != nil {
			t.Fatal(err)
		}
		if err := st.Close(); err != nil {
			t.Fatal(err)
		}
		update(t, filepath.Join(dir, "store.db"), map[string]string{"/": text})
	}
	st := OpenShown(site, "out/store.db")
	defer st.Close()
	shows := func(want string) {
		t.Helper()
		time.Sleep(quiet + 10*time.Millisecond)
		if got, err := page(st, "/"); err != nil || got != want {
			t.Errorf("shows %q %v, want %q", got, err, want)
		}
	}
	if _, err := page(st, "/"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("before it is there: %v", err)
	}
	lay(out, "one")
	shows("one")
	if err := os.RemoveAll(out); err != nil {
		t.Fatal(err)
	}
	time.Sleep(quiet + 10*time.Millisecond)
	if _, err := page(st, "/"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a folder that is gone: %v", err)
	}
	lay(out, "two")
	shows("two")
	lay(out+".new", "three")
	os.Rename(out, out+".old")
	os.Rename(out+".new", out)
	shows("three")
	other := t.TempDir()
	lay(filepath.Join(other, "out"), "of another site")
	time.Sleep(2 * quiet)
	os.Rename(out, out+".three")
	os.Symlink(filepath.Join(other, "out"), out)
	if got, err := page(st, "/"); err == nil {
		t.Errorf("shows %q", got)
	}
	os.Remove(out)
	os.Symlink("out.old", out)
	shows("two")
}

// Nothing holds back a store whose time is yet to come.
func TestShownOfATimeToCome(t *testing.T) {
	path := laid(t)
	update(t, path, map[string]string{"/": "one"})
	ahead := time.Now().Add(time.Hour)
	os.Chtimes(path, ahead, ahead)
	st := shownAt(t, path)
	if got, err := page(st, "/"); err != nil || got != "one" {
		t.Errorf("%q %v", got, err)
	}
	update(t, path, map[string]string{"/": "two"})
	if got, err := page(st, "/"); err != nil || got != "two" {
		t.Errorf("%q %v", got, err)
	}
}

// What was read of one state of a file is not taken for another's.
func TestShownOf(t *testing.T) {
	path := laid(t)
	update(t, path, map[string]string{"/": "one"})
	st := shownAt(t, path)
	of := func() (of any) {
		t.Helper()
		if err := st.View(func(v *View) error { of = v.Of(); return nil }); err != nil {
			t.Fatal(err)
		}
		return of
	}
	first := of()
	if of() != first {
		t.Error("the same state twice")
	}
	var during []any
	if err := st.View(func(v *View) error {
		if during = append(during, v.Of()); len(during) == 1 {
			update(t, path, map[string]string{"/": "two"})
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(during) != 2 || during[0] != first || during[1] == first || of() != during[1] {
		t.Errorf("%v, at first %v", during, first)
	}
}

// A shown store refuses to read long values, as Limit tells it to.
func TestShownLimit(t *testing.T) {
	path := laid(t)
	update(t, path, map[string]string{"/long": strings.Repeat("x", 100_000), "/short": "short"})
	st := shownAt(t, path)
	st.Limit(1000)
	if got, err := page(st, "/short"); err != nil || got != "short" {
		t.Errorf("%q %v", got, err)
	}
	if _, err := page(st, "/long"); err == nil || !strings.Contains(err.Error(), "too big") {
		t.Errorf("a long value: %v", err)
	}
}

// The connection that was used last is taken first, and there are only so many.
func TestReaders(t *testing.T) {
	st := shownAt(t, laid(t))
	time.Sleep(2 * quiet)
	inner := func() *Store {
		t.Helper()
		var s *Store
		if err := st.View(func(v *View) error { s = v.Of().(*Store); return nil }); err != nil {
			t.Fatal(err)
		}
		return s
	}()
	var taken []*pooled
	for range cap(inner.used) {
		p, err := inner.reading()
		if err != nil {
			t.Fatal(err)
		}
		taken = append(taken, p)
	}
	waited := make(chan *pooled)
	go func() {
		p, _ := inner.reading()
		waited <- p
	}()
	select {
	case <-waited:
		t.Fatal("more connections than there may be")
	case <-time.After(20 * time.Millisecond):
	}
	last := len(taken) - 1
	inner.letGo(taken[last])
	if p := <-waited; p != taken[last] {
		t.Error("not the connection that was let go")
	}
	for _, p := range taken {
		inner.letGo(p)
	}
	for i := range 3 {
		if p, err := inner.reading(); err != nil || p != taken[last-i] {
			t.Errorf("not the one that was used last: %v", err)
		}
	}
	for i := range 3 {
		inner.letGo(taken[last-i])
	}
	// One in an unknown state is closed, and another may be opened in its place.
	p, err := inner.reading()
	if err != nil {
		t.Fatal(err)
	}
	inner.discard(p)
	if p.conn.PingContext(t.Context()) == nil {
		t.Error("a connection that was discarded is open")
	}
	taken = taken[:0]
	for range cap(inner.used) {
		p, err := inner.reading()
		if err != nil {
			t.Fatal(err)
		}
		taken = append(taken, p)
	}
	for _, p := range taken {
		inner.letGo(p)
	}
}
