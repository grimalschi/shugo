package search

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/grimalschi/shugo/internal/onlyread"
)

// An index of a site that is shown is read as any other, and nothing else of
// its folder is touched.
func TestOpenShown(t *testing.T) {
	d := definition(t, declaration)
	_, path, index := builds(t, d)
	before, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	shown, err := OpenShown(filepath.Dir(path), filepath.Base(path))
	if err != nil {
		t.Fatal(err)
	}
	defer shown.Close()
	for _, query := range []url.Values{{"q": {"cup"}}, {"kind": {"serve"}}, {"sort": {"expensive"}}, {"cost_to": {"20"}}} {
		want := asks(t, index, d, query)
		if got := asks(t, shown, d, query); !reflect.DeepEqual(got, want) {
			t.Errorf("%v gave\n%+v\nwant\n%+v", query, got, want)
		}
	}
	if after, err := os.ReadDir(filepath.Dir(path)); err != nil || len(after) != len(before) {
		t.Errorf("the folder holds %d files, and held %d", len(after), len(before))
	}
}

// What a search has to sort can be more than SQLite keeps in memory by itself.
func TestOpenShownSortsMuch(t *testing.T) {
	d := definition(t, `{"table":"inventory","options":{"text":["heading"],"fields":["slug"],"sorts":{"byname":{"heading":"asc"}},"defaultSort":"byname","pageSize":100}}`)
	source, path, index := builds(t, d)
	index.Close()
	db, err := openFile(source, nil)
	if err != nil {
		t.Fatal(err)
	}
	const rows = 60_000
	_, err = db.Exec(`WITH RECURSIVE n(x) AS (SELECT 1 UNION ALL SELECT x + 1 FROM n WHERE x < ?)
		INSERT OR REPLACE INTO inventory SELECT 'k' || x, 'slug of product ' || x, 'Cup ' || abs(random()), 'd', 'kind', 1, 1, 1, 'one', 1, '' FROM n`, rows)
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	if err := Build(t.Context(), source, path+".many", d); err != nil {
		t.Fatal(err)
	}
	shown, err := OpenShown(filepath.Dir(path), filepath.Base(path)+".many")
	if err != nil {
		t.Fatal(err)
	}
	defer shown.Close()
	for _, page := range []string{"1", "600"} {
		if got, err := shown.Search(t.Context(), d, url.Values{"q": {"cup"}, "page": {page}}); err != nil || len(got.Hits) != 100 {
			t.Errorf("page %s: %d hits, %v", page, len(got.Hits), err)
		}
	}
}

// Whatever a search index is not, is not read.
func TestOpenShownRefuses(t *testing.T) {
	d := definition(t, declaration)
	for what, change := range map[string]string{
		"a view":                "CREATE VIEW v AS SELECT c0 FROM records",
		"a trigger":             "CREATE TRIGGER t AFTER INSERT ON meta BEGIN SELECT 1; END",
		"another table":         "CREATE TABLE other (x)",
		"another kind of table": "CREATE VIRTUAL TABLE v USING fts5(x)",
		"a generated column":    "ALTER TABLE records ADD COLUMN g GENERATED ALWAYS AS (zeroblob(9)) VIRTUAL",
		"a missing table":       "DROP TABLE meta",
		"another index":         "CREATE INDEX records_c0_twice ON records(c0) WHERE c0 > 1",
		"the same index twice":  "CREATE INDEX records_x ON records(c1, c0)",
	} {
		_, path, index := builds(t, d)
		index.Close()
		db, err := openFile(path, url.Values{"mode": {"rw"}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(change); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		db.Close()
		if index, err := OpenShown(filepath.Dir(path), filepath.Base(path)); !errors.Is(err, errFormat) {
			t.Errorf("%s: %v", what, err)
			if index != nil {
				index.Close()
			}
		}
		fds, _ := os.ReadDir("/proc/self/fd")
		for _, fd := range fds {
			if to, _ := os.Readlink("/proc/self/fd/" + fd.Name()); to == path {
				t.Errorf("%s: the file is open still", what)
			}
		}
	}
	// A schema that says the same thing twice is not one that SQLite makes.
	_, path, _ := builds(t, d)
	var schema []onlyread.Entry
	file, err := onlyread.Open(filepath.Dir(path), filepath.Base(path))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.SQLite(func(entries []onlyread.Entry) error { schema = entries; return nil }); err != nil {
		t.Fatal(err)
	}
	file.Close()
	if err := checkSchema(schema); err != nil {
		t.Errorf("the schema of an index: %v", err)
	}
	for i := range schema {
		if err := checkSchema(append(slices.Clone(schema), schema[i])); err == nil {
			t.Errorf("%s twice", schema[i].Name)
		}
		// Every part of it is needed, but for those that the search may not have.
		if i < 2 {
			if err := checkSchema(slices.Delete(slices.Clone(schema), i, i+1)); err == nil {
				t.Errorf("without %s", schema[i].Name)
			}
		}
	}

	if _, err := OpenShown(t.TempDir(), "none.sqlite"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("an index that is not there: %v", err)
	}
}
