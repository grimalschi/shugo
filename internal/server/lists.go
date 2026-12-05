package server

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/grimalschi/shugo/internal/skeleton"
	"github.com/grimalschi/shugo/internal/store"
)

// The lists of a site are its routes and the paths of their pages, as
// site.routes() and site.paths() of shugo give them to the code of the site.
// `shugo site` tells them to the host of the site, which gives them to code
// of its own: Creai to the functions of a project, as env.SITE. They are read
// of the site as it is shown, and nothing is computed for them. The paths
// come in portions, after an address and up to a limit.

// MaxPaths is how many paths a portion has at most.
const MaxPaths = 1000

// Route is a route of the site as site.routes() gives it.
type Route struct {
	Route string `json:"route"`
	File  string `json:"file"`
	Count int    `json:"count"`
}

// Path is a page of a route as site.paths() gives it.
type Path struct {
	Path   string            `json:"path"`
	Params map[string]string `json:"params"`
}

// Paths is a portion of the paths of a route, and whether more follow it.
type Paths struct {
	Paths   []Path `json:"paths"`
	HasMore bool   `json:"hasMore"`
}

// QuestionError is a question the lists have no answer to, such as a route
// the site does not have. Its text tells why.
type QuestionError string

func (q QuestionError) Error() string { return string(q) }

// errTooLong tells that the paths of a portion are longer than one request
// may read: only a store that was not made by Shugo has such.
var errTooLong = errors.New("the paths take more than one request may read")

// listed tells whether site.routes() tells of a route: not the page for
// missing addresses, which is shown at any of them, nor an SPA, whose screens
// open at addresses nobody lists ahead. The runtime tells the same: listable
// in internal/jsrt/runtime.js.
func listed(route *skeleton.Route) bool {
	return route.Spa == nil && !(route.Extension == "" && route.Pattern == notFound)
}

// Routes lists the routes of the site as site.routes() does: those of pages
// and of files, in the order of their routes, each with its file and how many
// pages it has.
func (p *Pages) Routes(ctx context.Context) ([]Route, error) {
	var routes []Route
	err := p.store.View(func(v *store.View) error {
		site, err := p.skeleton(v)
		if err != nil {
			return err
		}
		counts, err := v.RouteCounts(ctx)
		if err != nil {
			return err
		}
		routes = make([]Route, 0, len(site.Routes))
		for i := range site.Routes {
			route := &site.Routes[i]
			if !listed(route) {
				continue
			}
			if route.File < 0 || route.File >= len(site.Files) {
				return fmt.Errorf("the route %s has no file", route.Pattern)
			}
			routes = append(routes, Route{route.Pattern, site.Files[route.File].Path, counts[i]})
		}
		return nil
	})
	slices.SortFunc(routes, func(a, b Route) int { return strings.Compare(a.Route, b.Route) })
	return routes, err
}

// Paths lists the pages of the route named pattern as site.paths() does, in
// the order of their addresses, from the one after the address after: at most
// limit of them, from 1 to MaxPaths, and whether more follow.
func (p *Pages) Paths(ctx context.Context, pattern, after string, limit int) (Paths, error) {
	if limit < 1 || limit > MaxPaths {
		return Paths{}, QuestionError(fmt.Sprintf("the limit is how many paths to give, from 1 to %d; got %d", MaxPaths, limit))
	}
	if after != "" && !strings.HasPrefix(after, "/") {
		return Paths{}, QuestionError(fmt.Sprintf("the paths go on after the path of a page, which starts with a slash; got %q", after))
	}
	var answer Paths
	err := p.store.View(func(v *store.View) error {
		site, err := p.skeleton(v)
		if err != nil {
			return err
		}
		index := slices.IndexFunc(site.Routes, func(route skeleton.Route) bool { return route.Pattern == pattern })
		if index < 0 || !listed(&site.Routes[index]) {
			return unlisted(site, index, pattern)
		}
		route := &site.Routes[index]
		from, before := route.Span()
		answer = Paths{Paths: []Path{}}
		read := 0
		return v.RoutePaths(ctx, index, max(from, after), before, limit+1, func(path string) error {
			if read += len(path); read > MaxRead {
				return errTooLong
			}
			if len(answer.Paths) == limit {
				answer.HasMore = true
				return nil
			}
			if !strings.HasPrefix(path, "/") || !route.Fits(path) {
				return fmt.Errorf("the store has the page %q under the route %s, which cannot give it", path, pattern)
			}
			answer.Paths = append(answer.Paths, Path{path, route.Params(path)})
			return nil
		})
	})
	return answer, err
}

// unlisted tells why the lists have no route named pattern, and which routes
// they have.
func unlisted(site *skeleton.Site, index int, pattern string) error {
	why := fmt.Sprintf("the site has no route %q", pattern)
	if index >= 0 && site.Routes[index].Spa != nil {
		why = pattern + " is an SPA, whose screens open at addresses nobody lists ahead"
	} else if index >= 0 {
		why = pattern + " is the page for missing addresses, shown at any of them"
	}
	var names []string
	for i := range site.Routes {
		if listed(&site.Routes[i]) {
			names = append(names, site.Routes[i].Pattern)
		}
	}
	if len(names) == 0 {
		return QuestionError(why + "; the site has no routes to list")
	}
	slices.Sort(names)
	shown := strings.Join(names[:min(len(names), 12)], ", ")
	if len(names) > 12 {
		shown += ", …"
	}
	return QuestionError(why + "; the routes are named as their files name them: " + shown)
}
