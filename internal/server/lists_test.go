package server

import (
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/grimalschi/shugo/internal/skeleton"
	"github.com/grimalschi/shugo/internal/store"
)

// listing makes a store of a skeleton, of pages by their routes and of what
// statements do to it, as whoever writes the file can, and opens it as serve
// does.
func listing(t *testing.T, site skeleton.Site, pages map[string]int, statements ...string) *Pages {
	t.Helper()
	path := filepath.Join(t.TempDir(), "store.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	st.Close()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	site.Version = skeleton.Version
	data, _ := json.Marshal(site)
	if _, err := db.Exec("INSERT INTO meta (name, value) VALUES ('build', 'b'), ('site', ?)", data); err != nil {
		t.Fatal(err)
	}
	for at, route := range pages {
		if _, err := db.Exec("INSERT INTO page (path, hash, record, route, reads, version) VALUES (?, zeroblob(16), x'', ?, x'', 1)", at, route); err != nil {
			t.Fatal(err)
		}
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(statement, err)
		}
	}
	shown := store.OpenShown(filepath.Dir(path), filepath.Base(path))
	shown.Limit(MaxRead)
	t.Cleanup(func() { shown.Close() })
	return NewPages(shown)
}

// A store that Shugo did not make gives no list Shugo could not have made: a
// page its route cannot give, a route without a file, or paths longer than
// one request may read are an error, and take no more memory than a request
// may. They are no wrong question either.
func TestListsOfAStoreNotMadeByShugo(t *testing.T) {
	slug := skeleton.Route{File: 0, Pattern: "/[slug]", Segments: []skeleton.Segment{{Param: "slug"}}}
	files := []skeleton.File{{Path: "src/pages/[slug].svelte"}}
	failed := func(what string, err error) {
		t.Helper()
		var question QuestionError
		if err == nil || errors.As(err, &question) {
			t.Errorf("%s: %v", what, err)
		}
	}
	lost := skeleton.Route{File: 7, Pattern: "/lost", Segments: []skeleton.Segment{{Text: "lost"}}}
	_, err := listing(t, skeleton.Site{Files: files, Routes: []skeleton.Route{slug, lost}}, nil).Routes(t.Context())
	failed("a route without a file", err)

	wrong := listing(t, skeleton.Site{Files: files, Routes: []skeleton.Route{slug}}, map[string]int{"/a": 0, "/b/c": 0})
	_, err = wrong.Paths(t.Context(), "/[slug]", "", MaxPaths)
	failed("a page its route cannot give", err)
	if got, err := wrong.Paths(t.Context(), "/[slug]", "", 1); err != nil || len(got.Paths) != 1 || !got.HasMore {
		t.Errorf("the pages before it: %+v %v", got, err)
	}

	long := map[string]int{}
	for i := range 20 {
		long["/"+string(rune('a'+i))+strings.Repeat("x", 1<<20)] = 0
	}
	pages := listing(t, skeleton.Site{Files: files, Routes: []skeleton.Route{slug}}, long)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, err = pages.Paths(t.Context(), "/[slug]", "", MaxPaths)
	runtime.ReadMemStats(&after)
	failed("paths of 20 MB", err)
	if mb := (after.TotalAlloc - before.TotalAlloc) >> 20; mb > 60 {
		t.Errorf("paths of 20 MB took %d MB", mb)
	}
	if got, err := pages.Paths(t.Context(), "/[slug]", "", 10); err != nil || len(got.Paths) != 10 {
		t.Errorf("paths of 10 MB: %d %v", len(got.Paths), err)
	}
}
