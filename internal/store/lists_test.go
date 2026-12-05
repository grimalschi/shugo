package store

import (
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// The paths of a route come in portions, in the order of their bytes, the
// same whether the route has few pages, read by their route, or many, read in
// the order of the addresses among the pages of other routes.
func TestRoutePaths(t *testing.T) {
	path := laid(t)
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(10000)&_txlock=immediate")
	if err != nil {
		t.Fatal(err)
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	routes := map[int][]string{}
	put := func(route int, at string) {
		if _, err := tx.Exec("INSERT INTO page (path, hash, record, route, reads, version) VALUES (?, zeroblob(16), x'', ?, x'', 1)", at, route); err != nil {
			t.Fatal(err)
		}
		routes[route] = append(routes[route], at)
	}
	// /products/[slug] has more than fewPages pages, and its reviews, under
	// the same start, a few; /[slug] lies among all of them.
	for i := range fewPages + 2000 {
		put(0, fmt.Sprintf("/products/p%05d", i))
	}
	for i := range 5 {
		put(1, fmt.Sprintf("/products/p%05d/reviews", i*1000))
	}
	for _, slug := range []string{"about", "café", "contacts", "productsale", "zebra"} {
		put(2, "/"+slug)
	}
	put(3, "/")
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	db.Close()

	st := shownAt(t, path)
	err = st.View(func(v *View) error {
		counts, err := v.RouteCounts(t.Context())
		if err != nil {
			return err
		}
		if want := map[int]int{0: fewPages + 2000, 1: 5, 2: 5, 3: 1}; fmt.Sprint(counts) != fmt.Sprint(want) {
			t.Errorf("counts: %v", counts)
		}
		for _, c := range []struct {
			route         int
			after, before string
		}{
			{0, "/product", "/products0"}, {1, "/product", "/products0"}, {2, "", "0"}, {3, "", "0"},
		} {
			want := slices.Clone(routes[c.route])
			slices.Sort(want)
			limits := []int{1, 7, 1000}
			if len(want) > fewPages {
				limits = []int{999, 5000} // a portion of many pages asks how many there are first
			}
			for _, limit := range limits {
				var got []string
				for from := c.after; ; {
					var portion []string
					err := v.RoutePaths(t.Context(), c.route, from, c.before, limit, func(path string) error {
						portion = append(portion, path)
						return nil
					})
					if err != nil {
						return err
					}
					got = append(got, portion...)
					if len(portion) < limit {
						break
					}
					from = portion[len(portion)-1]
				}
				if !slices.Equal(got, want) {
					t.Errorf("route %d by %d: %d paths, %s…", c.route, limit, len(got), strings.Join(got[:min(len(got), 3)], " "))
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
