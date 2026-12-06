package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/grimalschi/shugo/internal/record"
	"github.com/grimalschi/shugo/internal/render"
	"github.com/grimalschi/shugo/internal/skeleton"
	"github.com/grimalschi/shugo/internal/store"
)

// A page of a store that changes while it is read is read again, and nothing is
// left of the time before.
func TestNothingIsLeftOfAReading(t *testing.T) {
	path := filepath.Join(t.TempDir(), "store.db")
	made, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := made.Close(); err != nil {
		t.Fatal(err)
	}
	change := func(query string, arguments ...any) {
		t.Helper()
		db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)")
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		if _, err := db.Exec(query, arguments...); err != nil {
			t.Fatal(err)
		}
	}
	site := func(redirect string) []byte {
		raw, _ := json.Marshal(skeleton.Site{Version: skeleton.Version, Routes: []skeleton.Route{{Pattern: "/"}}, Redirects: map[string]string{"/old": redirect}})
		return raw
	}
	page := func(text string) []byte {
		return (&record.Record{Blocks: []record.Block{{Body: record.Text([]byte(text))}}}).Encode()
	}
	change("INSERT INTO meta (name, value) VALUES ('build', 'b'), ('site', ?)", site("/first"))
	change("INSERT INTO page (path, hash, record, route, reads, version) VALUES ('/', zeroblob(16), ?, 0, x'', 1)", page("first"))

	st := store.OpenShown(filepath.Dir(path), filepath.Base(path))
	defer st.Close()
	s := &Server{Pages: NewPages(st)}
	// read reads the page, and does something while it is read for the first time.
	read := func(meanwhile func()) (Page, int) {
		t.Helper()
		readings := 0
		got, err := s.Pages.render(t.Context(), nil, "/", func() replaceIsland {
			if readings++; readings == 1 {
				meanwhile()
			}
			return nil
		}, render.Publication{})
		if err != nil {
			t.Fatal(err)
		}
		return got, readings
	}
	if got, readings := read(func() {}); !got.Found || !strings.Contains(string(got.Body), "first") || readings != 1 {
		t.Fatalf("%v %q after %d readings", got.Found, got.Body, readings)
	}
	// The code of a site is read anew even if it is told to be the same: what was
	// read while the file changed can be of two states.
	got, readings := read(func() { change("UPDATE meta SET value = ? WHERE name = 'site'", site("/second")) })
	if readings != 2 || got.Site.Redirects["/old"] != "/second" {
		t.Errorf("after %d readings the site is %v", readings, got.Site.Redirects)
	}
	// A reading has the limits of a request to itself.
	long := strings.Repeat("x", MaxRead*2/3)
	change("UPDATE page SET record = ? WHERE path = '/'", page(long))
	if got, readings = read(func() { change("UPDATE meta SET value = ? WHERE name = 'site'", site("/third")) }); readings != 2 || len(got.Body) < len(long) {
		t.Errorf("a long page: %d bytes after %d readings", len(got.Body), readings)
	}
	// The page is gone.
	if got, readings = read(func() { change("DELETE FROM page") }); got.Found || len(got.Body) != 0 || readings != 1 {
		t.Errorf("a page that is gone: %v %d bytes after %d readings", got.Found, len(got.Body), readings)
	}

	// What a search has put into a page is not taken for the next reading's.
	filtered := true
	if s.forRequest(context.Background(), &url.URL{}, &filtered); filtered {
		t.Error("a page that is not filtered is told to be")
	}
}
