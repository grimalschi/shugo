// Package evaluate is the second stage: it has the compiled JavaScript of a
// project compute pages and shared blocks, and keeps the result in the
// store.
//
// Go leads: it asks the JavaScript side which pages there are, names the
// pages and the shared blocks to compute, and takes their records. What it
// takes is compared with what the store has, and only what differs is
// written. An update may compute any part of the site: everything it does
// not name stays in the store as it is.
//
// Which part to compute, the data database of the project tells. Every page
// and shared block left a note of the rows it read from the database, and
// the database keeps a journal of the rows that change. An update computes
// what read a row that has changed, and nothing else: its cost follows the
// size of the change, not of the site. A project without a data database
// has no data to change: an update computes nothing unless the project
// itself has changed, and then everything.
package evaluate

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"sort"
	"time"

	"github.com/grimalschi/shugo/internal/compile"
	"github.com/grimalschi/shugo/internal/data"
	"github.com/grimalschi/shugo/internal/project"
	"github.com/grimalschi/shugo/internal/store"
)

// Report tells what one update did.
type Report struct {
	// Build names the compiled project. Rebuilt tells that the store held
	// the result of another one, so everything was computed anew.
	Build   string `json:"build"`
	Rebuilt bool   `json:"rebuilt"`

	// Data tells what the data database of the project said, if it has one.
	Data *DataReport `json:"data,omitempty"`

	// Computed counts the pages and the shared blocks the update computed,
	// Blocks the blocks they consist of. Pages and Shared tell what became
	// of the records: computing a record again often gives the same one.
	Computed struct {
		Pages  int `json:"pages"`
		Shared int `json:"shared"`
	} `json:"computed"`
	Blocks int     `json:"blocks"`
	Pages  Changes `json:"pages"`
	Shared Changes `json:"shared"`
	// Render counts the pages whose HTML is not what it was: the pages that
	// are new or have changed themselves, and the pages that show a shared
	// block that has. RenderNames are the first of them.
	Render      int      `json:"render"`
	RenderNames []string `json:"renderNames,omitempty"`
	// Shadowed counts addresses that a dynamic page gave and a more exact
	// page had already taken.
	Shadowed int `json:"shadowed"`
	// Checked tells that everything was computed to check what a plain
	// update would have done. Unseen are the pages and shared blocks whose
	// record came out different although no row they read has changed: they
	// show something that Shugo does not see them read.
	Checked bool     `json:"checked,omitempty"`
	Unseen  []string `json:"unseen,omitempty"`
	// Warnings tell what the run found worth knowing about the project,
	// such as a component that is kept apart for nothing.
	Warnings compile.Errors `json:"warnings,omitempty"`
	// SearchIndexes counts the indices of searches built in this update.
	SearchIndexes int `json:"searchIndexes,omitempty"`
	// SearchRetries counts attempts discarded because the data database
	// changed while the searches and the pages were computed.
	SearchRetries int `json:"searchRetries,omitempty"`
	// Time is how long every step took, in milliseconds.
	Time map[string]float64 `json:"time"`
}

// DataReport tells what an update learned from the data database.
type DataReport struct {
	// Whole tells that everything was computed: the first time, after the
	// project or the tables of the database changed, on request, or when the
	// journal of the database could not tell what had changed.
	Whole bool `json:"whole"`
	// Rows counts the rows that are not what they were at the previous update.
	Rows int `json:"rows"`
	// Routes counts the routes whose list of pages was read again.
	Routes int `json:"routes"`
	// Indexes are the indexes that were made in the database for questions
	// of the project that had none to find their rows by.
	Indexes []string `json:"indexes,omitempty"`
	// Position is where the journal of the database stood when the update
	// read it: every change up to there is in the site.
	Position int64 `json:"position"`
}

// Changes tells what happened to the pages or to the shared blocks.
type Changes struct {
	Total   int `json:"total"`
	Added   int `json:"added"`
	Changed int `json:"changed"`
	Removed int `json:"removed"`
	// The names of the first of them, sorted; Names limits how many.
	AddedNames   []string `json:"addedNames,omitempty"`
	ChangedNames []string `json:"changedNames,omitempty"`
	RemovedNames []string `json:"removedNames,omitempty"`
}

// note counts one page or shared block under what happened to it.
func (c *Changes) note(count *int, names *[]string, name string, limit int) {
	if *count++; len(*names) < limit {
		*names = append(*names, name)
	}
}

// Options tune a run.
type Options struct {
	// Log receives what the project's code prints.
	Log io.Writer
	// Names is how many names of pages a report lists at most.
	Names int
	// Whole has everything computed, whatever the data database says has
	// changed: what a page reads from elsewhere is read again.
	Whole bool
	// Check computes every page and shared block too, and reports those
	// that came out different although no row they read has changed.
	Check bool
	// RequireBuild rejects records from a different build instead of
	// replacing them with the result of a full computation.
	RequireBuild bool
}

// ErrBuildMismatch tells that the store has no records for the compiled site.
var ErrBuildMismatch = errors.New("the site store does not match the compiled project")

// Run brings the store up to date with the project. If it fails, the store
// stays as it was.
func Run(p *project.Project, compiled *compile.Result, st *store.Store, options Options) (*Report, error) {
	if !compiled.Site.Search {
		return run(p, compiled, st, options)
	}
	// The indices of searches and the pages read the data database on
	// connections of their own: a write between those reads could leave
	// them at two states of the data, so the run starts over.
	started := time.Now()
	const attempts = 3
	for retry := range attempts {
		report, err := run(p, compiled, st, options)
		if errors.Is(err, sourceMoved) {
			continue
		}
		if err == nil && retry > 0 {
			report.SearchRetries = retry
			report.Time["total"] = float64(time.Since(started).Microseconds()) / 1000
		}
		return report, err
	}
	return nil, fmt.Errorf("the data database changed during all %d attempts to compute the searches; update again once it settles", attempts)
}

var sourceMoved = errors.New("the data database changed while the searches were computed")

func run(p *project.Project, compiled *compile.Result, st *store.Store, options Options) (*Report, error) {
	started := time.Now()
	lap := started
	report := &Report{Build: compiled.ID, Time: map[string]float64{}}
	took := func(step string) {
		report.Time[step] += float64(time.Since(lap).Microseconds()) / 1000
		lap = time.Now()
	}
	if options.Log == nil {
		options.Log = os.Stderr
	}
	if options.Names == 0 {
		options.Names = 1000
	}

	u, err := st.Update()
	if err != nil {
		return nil, err
	}
	defer u.Rollback()
	k, err := newKeeper(compiled.Site, u, report, options.Names)
	if err != nil {
		return nil, err
	}
	kept, err := u.BuildID()
	if err != nil {
		return nil, err
	}
	if options.RequireBuild && kept != compiled.ID {
		return nil, ErrBuildMismatch
	}
	if kept != compiled.ID && kept != "" {
		// Records name templates by their numbers in the compiled project,
		// so those of another one say nothing here.
		report.Rebuilt = true
		if err := k.clear(); err != nil {
			return nil, err
		}
	}
	took("open")

	k.check, report.Checked = options.Check, options.Check
	w := &worker{project: p, log: options.Log}
	defer w.stop()
	defer func() {
		if w.search != nil {
			w.search.discard()
		}
	}()
	if compiled.Site.Search && p.Data() == "" {
		return nil, errors.New(`search() reads a table of the data database, and this project has none: give it tables in data/, or name a database that a program writes in shugo.json: { "database": "site.db" }`)
	}
	if !compiled.Site.Search && kept != compiled.ID {
		if err := clearSearch(u); err != nil {
			return nil, err
		}
	}
	switch path := p.Data(); {
	case path != "":
		err = tracked(w, k, path, options.Whole || kept != compiled.ID, took)
	case options.Whole || options.Check || kept != compiled.ID:
		if options.Check {
			// Nothing tells to compute anything: a record that comes out
			// otherwise reads something past the data.
			k.reached = map[string]struct{}{}
		}
		err = everything(w, k, took)
	}
	if err == nil {
		err = w.end()
	}
	if err != nil {
		return nil, err
	}
	took("compute")

	if err := k.finish(); err != nil {
		// A shared block that failed earlier is an error only now.
		var script *ScriptError
		if errors.As(err, &script) {
			script.locate(p)
		}
		return nil, err
	}
	if w.search != nil {
		if err := w.search.publish(u); err != nil {
			return nil, err
		}
		report.SearchIndexes = w.search.built
	}
	if kept != compiled.ID {
		site, err := compiled.Site.Encode()
		if err != nil {
			return nil, err
		}
		if err := u.SetBuild(compiled.ID, site); err != nil {
			return nil, err
		}
	}
	if err := u.Commit(); err != nil {
		return nil, err
	}
	took("save")
	report.Time["total"] = float64(time.Since(started).Microseconds()) / 1000
	return report, nil
}

// everything computes all pages and every shared block they show, and drops
// the pages the project no longer has.
func everything(w *worker, k *keeper, took func(string)) error {
	pages, err := w.list(nil, k)
	if err != nil {
		return err
	}
	took("list")
	if err := k.computeAll(); err != nil {
		return err
	}

	units := make([]unit, len(pages))
	there := make(map[string]struct{}, len(pages))
	k.whole = pages
	for i, page := range pages {
		units[i] = unit{name: page.path, route: page.route}
		there[page.path] = struct{}{}
	}
	if k.reached != nil {
		// What read a list of pages that came out otherwise was told to
		// be computed again.
		if err := reachedByLists(k); err != nil {
			return err
		}
	}
	if err := w.compute(units, k); err != nil {
		return err
	}
	if err := shared(w, k); err != nil {
		return err
	}
	for path := range k.pages {
		if _, still := there[path]; !still {
			if err := k.remove(path); err != nil {
				return err
			}
		}
	}
	return nil
}

// shared computes the shared blocks that the records of this run show and
// that are still to be computed. A shared block is computed once it is
// known that something shows it; what it shows itself comes with the next
// round.
func shared(w *worker, k *keeper) error {
	for names := k.take(); len(names) > 0; names = k.take() {
		units := make([]unit, len(names))
		for i, name := range names {
			units[i] = unit{shared: true, name: name}
		}
		if err := w.compute(units, k); err != nil {
			return err
		}
	}
	return nil
}

// tracked brings a project with a data database up to date: it computes
// what read the rows that the journal of the database tells have changed.
// whole has it compute everything instead; so has a journal that cannot
// tell what has changed since the records were computed.
func tracked(w *worker, k *keeper, path string, whole bool, took func(string)) error {
	var opened os.FileInfo
	if k.site.Search {
		// Search projections and evaluation open their own connections
		// using this path. The journal belongs to the file we open here.
		opened, _ = os.Stat(path)
	}
	source, err := data.Open(path)
	if err != nil {
		return err
	}
	defer source.Close()
	if k.shapes, err = newShapes(k.update, source); err != nil {
		return err
	}
	state, err := k.update.Data()
	if err != nil {
		return err
	}
	var journal string
	var at int64
	fmt.Sscanf(state, "%s %d", &journal, &at)
	k.report.Data = &DataReport{}

	// The changes are read a batch at a time, and of them only what the
	// update needs is kept: who read the rows, and which columns of every
	// table changed, for the searches. A change of any size takes the
	// memory of one batch.
	rows := 0
	readers := map[string]struct{}{}
	changed := map[*data.Table][]bool{}
	now := at
	if whole = whole || journal != source.ID; !whole {
		// Where the journal stands is read before the data is: a row that
		// changes while the pages are computed is computed again next time.
		var lost bool
		now, lost, err = source.EachChange(at, func(changes []data.Change) error {
			rows += len(changes)
			for i := range changes {
				c := &changes[i]
				columns := changed[c.Table]
				if columns == nil {
					columns = make([]bool, len(c.Table.Columns))
					changed[c.Table] = columns
				}
				for at := range columns {
					columns[at] = columns[at] || c.Differs(at)
				}
			}
			return k.shapes.reached(changes, readers)
		})
		if err != nil {
			return err
		}
		whole = lost
	}
	if whole {
		if now, err = source.Position(); err != nil {
			return err
		}
	}
	if k.site.Search {
		took("data")
		w.search, err = prepareSearch(w.project, k.update, source, changed, whole)
		if err != nil {
			return err
		}
		took("search")
	}
	if whole {
		k.report.Data.Whole = true
		took("data")
		err = everything(w, k, took)
	} else {
		k.report.Data.Rows = rows
		if w.search != nil {
			for _, id := range w.search.changed {
				if err := k.update.Readers(store.SearchResultShape, []byte(id), func(reader string) {
					readers[reader] = struct{}{}
				}); err != nil {
					return err
				}
			}
		}
		took("data")
		if k.check {
			err = checked(w, k, readers, took)
		} else {
			err = part(w, k, readers, took)
		}
	}
	if err != nil {
		return err
	}
	if k.site.Search {
		// Journal deltas, search projections and page scripts can
		// read on different connections. Any write in this window may
		// have made one of those reads see a different source generation.
		current, err := os.Stat(path)
		if errors.Is(err, os.ErrNotExist) {
			return sourceMoved
		}
		if err != nil {
			return err
		}
		if opened == nil || !os.SameFile(opened, current) {
			return sourceMoved
		}
		moved, err := source.Moved(now)
		if err != nil {
			return err
		}
		if moved {
			return sourceMoved
		}
	}
	k.report.Data.Position = now
	return k.update.SetData(fmt.Sprintf("%s %d", source.ID, now))
}

// checked computes everything where the journal told to compute only the
// readers given, and has the keeper note what came out different without
// having been told: a page that reads its data past the database, or takes
// it from what another page left in a module.
func checked(w *worker, k *keeper, readers map[string]struct{}, took func(string)) error {
	k.reached = map[string]struct{}{}
	for reader := range readers {
		// A list of pages that is read again has its new pages computed:
		// they are new, not changed, and need no telling.
		if _, is := store.ReaderRoute(reader); !is {
			k.reached[reader] = struct{}{}
		}
	}
	return everything(w, k, took)
}

// part computes the readers that a change of the data has reached: pages,
// shared blocks, and lists of pages of routes.
func part(w *worker, k *keeper, readers map[string]struct{}, took func(string)) error {
	var routes []int
	blocks := map[string]struct{}{}
	pages := map[string]int{} // the route of every page to compute
	for reader := range readers {
		if route, is := store.ReaderRoute(reader); is {
			routes = append(routes, route)
		} else if id, is := store.UserShared(reader); is {
			name, err := k.update.SharedName(id)
			if err != nil {
				return err
			}
			blocks[name] = struct{}{}
		} else if kept, found, err := k.page(reader); err != nil {
			return err
		} else if found {
			pages[reader] = kept.Route
		}
	}
	if err := relist(w, k, routes, pages, blocks); err != nil {
		return err
	}
	took("list")

	units := make([]unit, 0, len(pages)+len(blocks))
	for path, route := range pages {
		units = append(units, unit{name: path, route: route})
	}
	for name := range blocks {
		units = append(units, unit{shared: true, name: name})
	}
	// The order is of no matter to the result; a fixed one makes runs alike.
	sort.Slice(units, func(a, b int) bool { return units[a].name < units[b].name })
	if err := w.compute(units, k); err != nil {
		return err
	}
	return shared(w, k)
}

// relist reads again which pages routes have, a round at a time. A page a
// route no longer gives is dropped, and a page it gives for the first time
// is added to pages, to be computed. So is a page it takes over from a less
// exact route.
//
// What read the list of a route that got or lost a page is computed again:
// a page or a shared block, added to pages or to blocks, and the list of
// another route, read again in the next round. A list read in the same
// round as the route it read was read after it, as the project's code lists
// the routes of one request: it needs nothing more.
func relist(w *worker, k *keeper, routes []int, pages map[string]int, blocks map[string]struct{}) error {
	listed := map[int]int{} // the round a route was listed in last
	times := map[int]int{}  // how many times a route was listed
	for round := 1; len(routes) > 0; round++ {
		sort.Ints(routes)
		var queue []int
		inQueue := map[int]bool{}
		for _, route := range routes {
			if !inQueue[route] {
				inQueue[route] = true
				queue = append(queue, route)
			}
		}
		for _, route := range queue {
			if times[route]++; times[route] > len(k.site.Routes)+1 {
				return fmt.Errorf("the list of pages of %s and the lists it reads keep changing each other", k.site.Routes[route].Pattern)
			}
		}
		k.report.Data.Routes += len(queue)
		found, err := w.list(queue, k)
		if err != nil {
			return err
		}
		given := map[int]map[string]struct{}{}
		for _, route := range queue {
			listed[route] = round
			given[route] = map[string]struct{}{}
		}
		for _, page := range found {
			given[page.route][page.path] = struct{}{}
		}

		var next []int
		changed := map[int]bool{}
		for _, route := range queue {
			before, err := k.pagesOf(route)
			if err != nil {
				return err
			}
			had := make(map[string]struct{}, len(before))
			for _, path := range before {
				had[path] = struct{}{}
				if _, still := given[route][path]; still {
					continue
				}
				if err := k.remove(path); err != nil {
					return err
				}
				delete(pages, path)
				delete(k.moved, path)
				changed[route] = true
				// A less exact route may give the same address: it was
				// hidden behind this one so far.
				for other := route + 1; other < len(k.site.Routes); other++ {
					if listed[other] == 0 && k.site.Routes[other].Fits(path) {
						next = append(next, other)
					}
				}
			}
			// A page the route gave before is computed from its address, as
			// before: the list has nothing more to tell it.
			for path := range given[route] {
				if _, ok := had[path]; ok {
					continue
				}
				owner, has, err := k.ownerOf(path)
				switch {
				case err != nil:
					return err
				case !has || owner > route:
					pages[path] = route
					k.moved[path] = route
					changed[route] = true
					if has {
						changed[owner] = true
					}
				case owner < route:
					// A more exact route has the address.
					k.report.Shadowed++
				}
			}
		}

		// What read the lists that changed. A route that read a list of
		// this round from the store, before the change, reads it again.
		type reading struct {
			reader string
			stale  bool
		}
		var readers []reading
		for _, route := range slices.Sorted(maps.Keys(changed)) {
			stale := !inQueue[route]
			if err := k.update.Readers(store.RouteListShape, store.RouteListKey(route), func(reader string) {
				readers = append(readers, reading{reader, stale})
			}); err != nil {
				return err
			}
		}
		for _, one := range readers {
			if other, is := store.ReaderRoute(one.reader); is {
				if listed[other] < round || one.stale {
					next = append(next, other)
				}
			} else if id, is := store.UserShared(one.reader); is {
				name, err := k.update.SharedName(id)
				if err != nil {
					return err
				}
				blocks[name] = struct{}{}
			} else if _, set := pages[one.reader]; !set {
				kept, found, err := k.page(one.reader)
				if err != nil {
					return err
				}
				if found {
					pages[one.reader] = kept.Route
				}
			}
		}
		routes = next
	}
	return nil
}

// reachedByLists notes, for a run that checks, what read a list of pages
// that came out otherwise than the store has it: a plain update would have
// computed it again.
func reachedByLists(k *keeper) error {
	before := map[int][]string{}
	for path, kept := range k.pages {
		before[kept.Route] = append(before[kept.Route], path)
	}
	for route := range k.site.Routes {
		was := before[route]
		sort.Strings(was)
		now, err := k.listOf(route)
		if err != nil {
			return err
		}
		if slices.Equal(was, now) {
			continue
		}
		err = k.update.Readers(store.RouteListShape, store.RouteListKey(route), func(reader string) {
			if _, is := store.ReaderRoute(reader); !is {
				k.reached[reader] = struct{}{}
			}
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// unit names what is computed as one: a page, by its address and the route
// that gives it, or a shared block, by its name.
type unit struct {
	shared bool
	name   string
	route  int
}

func (u unit) String() string {
	if u.shared {
		return "the shared block " + u.name
	}
	return "the page " + u.name
}

// errorf makes an error about what the project's code sent.
func errorf(format string, arguments ...any) error {
	return fmt.Errorf("the project's code sent "+format, arguments...)
}
