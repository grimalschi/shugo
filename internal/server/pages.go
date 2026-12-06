// Package server shows a site from its store: it answers requests with pages
// built on the fly, and it can write the pages out as files.
package server

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"sync"
	"time"

	"github.com/grimalschi/shugo/internal/record"
	"github.com/grimalschi/shugo/internal/render"
	"github.com/grimalschi/shugo/internal/skeleton"
	"github.com/grimalschi/shugo/internal/store"
)

// What one request may take. An ordinary page takes a few dozen steps and a
// few kilobytes of the store; a page that lists twenty thousand products takes
// all the steps there are.
const (
	// MaxRead is how many bytes of the store a request may read, and so the
	// longest record a server shows.
	MaxRead  = 16 << 20
	maxSteps = 100_000
	maxTime  = 2 * time.Second
)

// Pages builds the pages of a site from its store.
//
// Nothing of the site is kept in memory: every page is read from the store
// when it is asked for, its record and the records of the shared blocks it
// shows, all in one read of the store. So a page always comes whole from one
// state of the site, and an update is seen by the next page asked for, at
// no cost to the server. Only the skeleton of the site is kept, decoded once
// for every compiled project: it is code, not data, and does not change
// between builds.
type Pages struct {
	store *store.Store
	// Mounts is markup added to every page by the name of its place, on top
	// of what the compiled project has there.
	Mounts map[string]string

	mu    sync.Mutex
	build string
	of    any // what the skeleton was read from
	site  *skeleton.Site
}

// NewPages returns the pages of the site kept in st.
func NewPages(st *store.Store) *Pages {
	return &Pages{store: st}
}

// ErrEmpty tells that the store holds no site.
var ErrEmpty = errors.New("the store holds no site yet: run `shugo build` first")

// Ready tells whether the store holds a site that can be shown.
func (p *Pages) Ready() error {
	return p.store.View(func(v *store.View) error {
		_, err := p.skeleton(v)
		return err
	})
}

// skeleton returns the skeleton of the compiled project the store holds.
func (p *Pages) skeleton(v *store.View) (*skeleton.Site, error) {
	build, err := v.BuildID()
	if err != nil {
		return nil, err
	}
	if build == "" {
		return nil, ErrEmpty
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.site != nil && p.build == build && p.of == v.Of() {
		return p.site, nil
	}
	_, data, err := v.Build()
	if err != nil {
		return nil, err
	}
	site, err := skeleton.Decode(data)
	if err != nil {
		return nil, err
	}
	for name, markup := range p.Mounts {
		if site.Mounts == nil {
			site.Mounts = map[string]string{}
		}
		site.Mounts[name] += markup
	}
	p.build, p.of, p.site = build, v.Of(), site
	return site, nil
}

// source gives the renderer the shared blocks a page shows, read from the
// same state of the store as the page. A block shown twice is read once.
type source struct {
	budget *render.Budget
	view   *store.View
	shared map[int64]*record.Record
}

func (s *source) Shared(id int64) (*record.Record, error) {
	if rec, read := s.shared[id]; read {
		return rec, nil
	}
	data, found, err := s.view.Shared(id)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, fmt.Errorf("there is no shared block %d", id)
	}
	rec, err := decode(s.budget, data)
	if err != nil {
		return nil, fmt.Errorf("shared block %d: %w", id, err)
	}
	if s.shared == nil {
		s.shared = map[int64]*record.Record{}
	}
	s.shared[id] = rec
	return rec, nil
}

// Page is one page as the store has it at some moment.
type Page struct {
	// Body is the page: its HTML, or the file a module gives.
	Body []byte
	// Type is the media type of the body: "text/html; charset=utf-8" for
	// a page of templates.
	Type  string
	Found bool
	// Route is the route of a page that was found, by its place among the
	// routes.
	Route int
	// Site is the skeleton the page was built by.
	Site *skeleton.Site
}

// Render appends the page at path to dst, as for a request.
func (p *Pages) Render(dst []byte, path string) (Page, error) {
	return p.render(context.Background(), dst, path, nil, render.Publication{})
}

// RenderAt is Render for a site published at origin, which fills the
// address of the site in where a page writes it, as page.url does.
func (p *Pages) RenderAt(dst []byte, path, origin string) (Page, error) {
	return p.render(context.Background(), dst, path, nil, render.Publication{Origin: origin})
}

// render is Render for a request that ends with ctx, and that may give islands
// of the page other input: what forRequest makes gives it to them.
func (p *Pages) render(ctx context.Context, dst []byte, path string, forRequest func() replaceIsland, publication render.Publication) (Page, error) {
	var page Page
	err := p.store.View(func(v *store.View) error {
		// The store may be read again, and nothing is left then of the time before.
		page = Page{Body: dst}
		budget := render.NewBudget(ctx, maxSteps, MaxRead)
		site, err := p.skeleton(v)
		if err != nil {
			return err
		}
		page.Site = site
		data, route, found, err := v.Page(path)
		if err != nil || !found {
			return err
		}
		var update func(*render.Island) error
		if forRequest != nil {
			replace := forRequest()
			update = func(island *render.Island) error { return replace(budget, v, site, island) }
		}
		body, err := build(budget, dst, site, route, data, &source{budget: budget, view: v}, update, publication)
		if err != nil {
			return fmt.Errorf("page %s: %w", path, err)
		}
		page.Body, page.Type, page.Found, page.Route = body, mediaType(site, route), true, route
		return nil
	})
	return page, err
}

// build builds a page from its record, within the budget of a request if any.
func build(budget *render.Budget, dst []byte, site *skeleton.Site, route int, data []byte, src *source, replace func(*render.Island) error, publication render.Publication) ([]byte, error) {
	rec, err := decode(budget, data)
	if err != nil {
		return dst, err
	}
	return render.PageWithIslands(budget, dst, site, route, rec, src, replace, publication)
}

// decode reads a record. Its parts count as steps before there is room made
// for them.
func decode(budget *render.Budget, data []byte) (*record.Record, error) {
	if budget == nil {
		return record.Decode(data)
	}
	if err := budget.Read(len(data)); err != nil {
		return nil, err
	}
	rec, parts, err := record.DecodeWithin(data, budget.Left())
	if errors.Is(err, record.ErrTooLarge) {
		return nil, render.ErrTooMuch
	}
	if err != nil {
		return nil, err
	}
	return rec, budget.Step(parts)
}

// mediaType tells what a page of a route is: HTML, or for a module the
// type of the files it gives, as their extension names it for a file of
// the public folder.
func mediaType(site *skeleton.Site, route int) string {
	if !site.FileRoute(route) {
		return "text/html; charset=utf-8"
	}
	if t := mime.TypeByExtension(site.Routes[route].Extension); t != "" {
		return t
	}
	return "application/octet-stream"
}
