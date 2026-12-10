package store

import (
	"database/sql"
	"fmt"
	"slices"
	"testing"
)

// The paths of a route come in portions, in the order of their bytes, whatever
// pages of other routes lie among them, with the marks of their records.
func TestRoutePaths(t *testing.T) {
	path := laid(t)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	routes := map[int][]string{
		0: {"/products/p1", "/products/p2", "/products/p3", "/products/p4", "/products/é"},
		1: {"/products/p1/reviews", "/products/p3/reviews"},
		2: {"/about", "/café", "/productsale", "/zebra"},
		3: {"/"},
	}
	closed := []string{"/products/p2", "/products/p4", "/about"}
	for route, pages := range routes {
		for i := range pages {
			at := pages[len(pages)-1-i]
			if _, err := db.Exec("INSERT INTO page (path, route, noindex, hash, record, reads, version) VALUES (?, ?, ?, zeroblob(16), x'', x'', 1)", at, route, slices.Contains(closed, at)); err != nil {
				t.Fatal(err)
			}
		}
	}
	db.Close()

	err = shownAt(t, path).View(func(v *View) error {
		counts, err := v.RouteCounts(t.Context())
		if want := map[int]Count{0: {5, 2}, 1: {2, 0}, 2: {4, 1}, 3: {1, 0}}; err != nil || fmt.Sprint(counts) != fmt.Sprint(want) {
			t.Errorf("counts: %v %v", counts, err)
		}
		for route, want := range routes {
			for limit := 1; limit <= 6; limit++ {
				var got []string
				for after, more := "", true; more; {
					before := len(got)
					err := v.RoutePaths(t.Context(), route, after, limit, func(path string, noindex bool) error {
						if noindex != slices.Contains(closed, path) {
							t.Errorf("%s: noindex %v", path, noindex)
						}
						got = append(got, path)
						return nil
					})
					if err != nil {
						return err
					}
					if more = len(got) == before+limit; more {
						after = got[len(got)-1]
					}
				}
				if !slices.Equal(got, want) {
					t.Errorf("route %d by %d: %v", route, limit, got)
				}
			}
		}
		for at, want := range map[string]bool{"/about": true, "/abou": false, "/products": false} {
			if found, err := v.HasPage(t.Context(), at); err != nil || found != want {
				t.Errorf("a page at %s: %v %v", at, found, err)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
