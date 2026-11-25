package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/grimalschi/shugo/internal/record"
	"github.com/grimalschi/shugo/internal/skeleton"
	"github.com/grimalschi/shugo/internal/store"
)

// stored makes a store that holds records as they come, and a server of it.
// Nothing that computes pages would keep most of them; whoever writes the file
// can.
func stored(t *testing.T, pages map[string][]byte, shared map[int64]*record.Record) *Server {
	t.Helper()
	path := filepath.Join(t.TempDir(), "store.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	run := func(query string, arguments ...any) {
		t.Helper()
		if _, err := db.Exec(query, arguments...); err != nil {
			t.Fatal(err)
		}
	}
	skeleton, _ := json.Marshal(skeleton.Site{Version: skeleton.Version, Routes: []skeleton.Route{{Pattern: "/"}}})
	run("INSERT INTO meta (name, value) VALUES ('build', 'b'), ('site', ?)", skeleton)
	hash := make([]byte, 16)
	for path, data := range pages {
		run("INSERT INTO page (path, hash, record, route, reads, version) VALUES (?, ?, ?, 0, x'', 1)", path, hash, data)
	}
	for id, r := range shared {
		if err := r.Check(); err != nil {
			t.Fatal(err)
		}
		run("INSERT INTO shared (id, name, hash, record, reads, version) VALUES (?, ?, ?, ?, x'', 1)", id, fmt.Sprint("s", id), hash, r.Encode())
	}
	st.Limit(MaxRead)
	return &Server{Pages: NewPages(st), Failed: func(err error) { t.Log(err) }}
}

func TestWhatOneRequestMayTake(t *testing.T) {
	use := func(id int64) record.Block { return record.Block{Use: true, Shared: id} }
	holes := func(blocks ...int) record.Fragment {
		f := record.Fragment{Texts: make([][]byte, len(blocks)+1)}
		for _, block := range blocks {
			f.Holes = append(f.Holes, record.Hole{Kind: record.Child, Block: block})
		}
		return f
	}
	shows := func(id int64) []byte {
		return (&record.Record{Blocks: []record.Block{{Body: holes(1)}, use(id)}}).Encode()
	}
	shared := map[int64]*record.Record{
		1:   {Blocks: []record.Block{{Body: record.Text([]byte("<p>hello</p>"))}}},
		60:  {Blocks: []record.Block{{}}},
		100: {Blocks: []record.Block{{Head: holes(1, 2)}, use(100), use(100)}},
		101: {Blocks: []record.Block{{Body: record.Text([]byte(strings.Repeat("x", 9<<20)))}}},
		102: {Blocks: []record.Block{{Body: record.Text([]byte(strings.Repeat("y", 9<<20)))}}},
	}
	for i := int64(2); i < 60; i++ { // each shows the next one twice, and nothing is written
		shared[i] = &record.Record{Blocks: []record.Block{{Body: holes(1, 2)}, use(i + 1), use(i + 1)}}
	}
	const count = 2_000_000
	blocks := []byte{0, count&0x7f | 0x80, count>>7&0x7f | 0x80, count >> 14}
	for range count {
		blocks = append(blocks, 'b', 0, 0, 0, 0, 0)
	}
	s := stored(t, map[string][]byte{
		"/":       shows(1),
		"/twice":  shows(2),
		"/head":   shows(100),
		"/blocks": blocks,
		"/large":  (&record.Record{Blocks: []record.Block{{Body: record.Text([]byte(strings.Repeat("z", 17<<20)))}}}).Encode(),
		"/two":    (&record.Record{Blocks: []record.Block{{Body: holes(1, 2)}, use(101), use(102)}}).Encode(),
	}, shared)
	ask := func(path string) (int, time.Duration) {
		w := httptest.NewRecorder()
		start := time.Now()
		s.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w.Code, time.Since(start)
	}
	if status, _ := ask("/"); status != http.StatusOK {
		t.Fatalf("an ordinary page: %d", status)
	}
	for path, page := range map[string]struct {
		what string
		mb   uint64 // how much memory it may take to find out
	}{
		"/twice":  {"shared blocks that show one another twice", 20},
		"/head":   {"a shared block that shows itself in its head", 20},
		"/blocks": {"a record of two million blocks", 40}, // of 11 MB, which are read
		"/large":  {"a record of 17 MB", 4},               // which is not
		"/two":    {"two shared blocks of 9 MB each", 80},
	} {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		status, took := ask(path)
		runtime.ReadMemStats(&after)
		if status != http.StatusInternalServerError || took > 20*time.Second {
			t.Errorf("%s: %d after %v", page.what, status, took)
		}
		if mb := (after.TotalAlloc - before.TotalAlloc) >> 20; mb > page.mb {
			t.Errorf("%s took %d MB", page.what, mb)
		}
	}
	if status, _ := ask("/"); status != http.StatusOK {
		t.Fatalf("an ordinary page afterwards: %d", status)
	}

	// Nobody is told of the page of a visitor who has left.
	ctx, leave := context.WithCancel(t.Context())
	leave()
	s.Failed = func(err error) { t.Errorf("told of a visitor who left: %v", err) }
	s.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/twice", nil).WithContext(ctx))
}
