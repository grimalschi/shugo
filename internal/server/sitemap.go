package server

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/grimalschi/shugo/internal/render"
	"github.com/grimalschi/shugo/internal/skeleton"
	"github.com/grimalschi/shugo/internal/store"
)

// The sitemap of a site and its robots.txt are files about the site, not
// pages of it. A page knows nothing of the site it is a page of, so the code
// of the pages cannot list them; the server and the export, which have the
// store and the address of the publication, make both files themselves:
//
//	/sitemap.xml              the index: the files below
//	/sitemap-pages-1.xml      the pages whose files have no parameters
//	/sitemap-products-slug-1.xml, -2.xml, …
//	                          the pages of src/pages/products/[slug].svelte,
//	                          50,000 in a file, in the order of the addresses
//	/robots.txt               everything allowed, and where the sitemap is
//
// A project that answers /sitemap.xml itself, with a module among the pages,
// a file of public/ or a redirect, has no sitemap of the server at all, and
// keeps its own in step with its pages by itself. The same goes for
// /robots.txt, each on its own.
//
// The sitemap lists the pages a search engine may index: not the page for
// missing addresses, not SPAs, whose documents say noindex, not the files of
// modules, and not a page with the tag <meta name="robots" content="noindex">,
// whether the page itself gives it, a layout, a component, the document of the
// project or the host. So a page is closed to search in one place, with the
// tag the search engine reads. Nothing is computed for the files and nothing
// kept: they are read of the site as it is shown, as a page is.

const (
	sitemapFile = "sitemap.xml"
	robotsFile  = "robots.txt"
)

// perSitemap is how many addresses a file of a sitemap holds at most: the
// limit of the protocol, https://www.sitemaps.org/protocol.html. A test sets
// less.
var perSitemap = 50_000

// aboutSite makes the files about a site, from one state of its store.
type aboutSite struct {
	ctx         context.Context
	view        *store.View
	site        *skeleton.Site
	publication render.Publication
	public      func(name string) bool // tells whether public/ has a file
	closed      map[string]int         // see closedPages; nil until they are read
}

// aboutName tells whether a file about the site may have the name.
func aboutName(name string) bool {
	return name == robotsFile || name == sitemapFile || strings.HasPrefix(name, "sitemap-") && strings.HasSuffix(name, ".xml")
}

// own tells whether the project answers the address of a file itself.
func (a *aboutSite) own(name string) (bool, error) {
	if _, redirected := a.site.Redirects["/"+name]; redirected || a.public(name) {
		return true, nil
	}
	return a.view.HasPage(a.ctx, "/"+name)
}

// file makes the file of a name that the project does not answer itself.
// found is false if there is none: the sitemap is the project's own, or there
// is no page to list, and an empty sitemap is not a valid one.
func (a *aboutSite) file(name string) (body []byte, found bool, err error) {
	own, err := a.own(sitemapFile)
	switch {
	case err != nil:
		return nil, false, err
	case name == robotsFile:
		return a.robots(own), true, nil
	case own:
		return nil, false, nil
	case name == sitemapFile:
		parts, err := a.parts()
		return a.index(parts), len(parts) > 0, err
	}
	return a.part(name)
}

// files calls write with every file about the site that file makes.
func (a *aboutSite) files(write func(name string, body []byte) error) error {
	parts, err := a.parts()
	if err != nil {
		return err
	}
	for _, name := range append([]string{robotsFile, sitemapFile}, parts...) {
		if own, err := a.own(name); err != nil {
			return err
		} else if own {
			continue
		}
		body, found, err := a.file(name)
		if err != nil {
			return err
		}
		if found {
			if err := write(name, body); err != nil {
				return err
			}
		}
	}
	return nil
}

// robots writes a robots.txt: everything may be crawled, and the sitemap is
// where it is. A page is closed to search with noindex of its own and not
// here: a robot kept from a page does not see what the page says. Robots ask
// for this file before any other, so the pages are not read for it: the
// sitemap is named when the site has pages it could list.
func (a *aboutSite) robots(ownSitemap bool) []byte {
	text := "User-agent: *\nAllow: /\n"
	if ownSitemap || slices.ContainsFunc(a.groups(), func(g sitemapGroup) bool { return len(g.routes) > 0 }) {
		text += "\nSitemap: " + a.publication.Origin + "/" + sitemapFile + "\n"
	}
	return []byte(text)
}

// sitemapGroup is the routes whose pages go into files of one name,
// sitemap-<name>-<n>.xml with n from 1.
type sitemapGroup struct {
	name   string
	routes []int
}

// groups returns the groups of the sitemap: the routes of pages without
// parameters together, as "pages", and every route with parameters apart,
// named after the route. The names follow from the routes of the site alone:
// they do not change as pages come and go. A route that the document or the
// host closes to search is in no group.
func (a *aboutSite) groups() []sitemapGroup {
	pages := sitemapGroup{name: "pages"}
	taken := map[string]bool{pages.name: true}
	var groups []sitemapGroup
	for i := range a.site.Routes {
		route := &a.site.Routes[i]
		if !listed(route) || route.Extension != "" {
			continue
		}
		open := !a.publication.Noindex(a.site, route)
		if slices.ContainsFunc(route.Segments, func(s skeleton.Segment) bool { return s.Text == "" }) {
			if name := groupName(route, taken); open {
				groups = append(groups, sitemapGroup{name, []int{i}})
			}
		} else if open {
			pages.routes = append(pages.routes, i)
		}
	}
	slices.SortFunc(pages.routes, func(x, y int) int { return strings.Compare(a.site.Routes[x].Pattern, a.site.Routes[y].Pattern) })
	slices.SortFunc(groups, func(x, y sitemapGroup) int { return strings.Compare(x.name, y.name) })
	return append([]sitemapGroup{pages}, groups...)
}

// groupName names a route with parameters: /products/[slug] is products-slug.
// A name another route has taken gets a number, so every route has its own.
func groupName(route *skeleton.Route, taken map[string]bool) string {
	parts := make([]string, len(route.Segments))
	for i, segment := range route.Segments {
		parts[i] = segment.Text + segment.Param + segment.Rest
	}
	name := strings.Join(parts, "-")
	for unique, n := name, 2; ; unique, n = name+"-"+strconv.Itoa(n), n+1 {
		if !taken[unique] {
			taken[unique] = true
			return unique
		}
	}
}

func partName(group string, n int) string {
	return "sitemap-" + group + "-" + strconv.Itoa(n) + ".xml"
}

// closedPages returns the pages that a shared block closes to search, such as
// a layout that says noindex, however deep they show it, each with its route.
// The pages whose own records say so are not among them.
func (a *aboutSite) closedPages() (map[string]int, error) {
	if a.closed != nil {
		return a.closed, nil
	}
	closed, met := map[string]int{}, map[int64]bool{}
	var read reading
	var blocks []int64
	meet := func(id int64) error {
		if !met[id] {
			met[id] = true
			blocks = append(blocks, id)
		}
		return read.take(8)
	}
	err := a.view.SharedNoindex(a.ctx, meet)
	for err == nil && len(blocks) > 0 {
		from := blocks
		blocks = nil
		err = a.view.ShownBy(a.ctx, from, func(user string, route int, noindex bool) error {
			if id, shared := store.UserShared(user); shared {
				return meet(id)
			}
			if !noindex {
				closed[user] = route
			}
			return read.take(len(user))
		})
	}
	if err != nil {
		return nil, err
	}
	a.closed = closed
	return closed, nil
}

// parts returns the names of the files that the index of the sitemap lists.
func (a *aboutSite) parts() ([]string, error) {
	counts, err := a.view.RouteCounts(a.ctx)
	if err != nil {
		return nil, err
	}
	closed, err := a.closedPages()
	if err != nil {
		return nil, err
	}
	closedOf := map[int]int{}
	for _, route := range closed {
		closedOf[route]++
	}
	var names []string
	for _, group := range a.groups() {
		open := 0
		for _, route := range group.routes {
			open += counts[route].Pages - counts[route].Noindex - closedOf[route]
		}
		for n := 1; (n-1)*perSitemap < open; n++ {
			names = append(names, partName(group.name, n))
		}
	}
	return names, nil
}

const sitemapSchema = `xmlns="http://www.sitemaps.org/schemas/sitemap/0.9"`

// index writes the index of the sitemap.
func (a *aboutSite) index(parts []string) []byte {
	var out bytes.Buffer
	out.WriteString(xml.Header + "<sitemapindex " + sitemapSchema + ">\n")
	for _, name := range parts {
		out.WriteString("<sitemap><loc>")
		a.writeAddress(&out, "/"+name)
		out.WriteString("</loc></sitemap>\n")
	}
	out.WriteString("</sitemapindex>\n")
	return out.Bytes()
}

// part writes a file that the index lists. found is false for a name it does
// not list.
func (a *aboutSite) part(name string) (body []byte, found bool, err error) {
	for _, group := range a.groups() {
		number := strings.TrimSuffix(strings.TrimPrefix(name, "sitemap-"+group.name+"-"), ".xml")
		if n, err := strconv.ParseInt(number, 10, 32); err == nil && n > 0 && name == partName(group.name, int(n)) {
			return a.addresses(group, (int(n)-1)*perSitemap)
		}
	}
	return nil, false, nil
}

// addresses writes a file of the pages of a group, after as many of them as
// the files before it hold. found is false if none are left.
func (a *aboutSite) addresses(group sitemapGroup, before int) (body []byte, found bool, err error) {
	closed, err := a.closedPages()
	if err != nil {
		return nil, false, err
	}
	var out bytes.Buffer
	out.WriteString(xml.Header + "<urlset " + sitemapSchema + ">\n")
	var read reading
	left, full := perSitemap, errors.New("the file is full")
	for _, index := range group.routes {
		route := &a.site.Routes[index]
		err := a.view.RoutePaths(a.ctx, index, "", math.MaxInt32, func(path string, noindex bool) error {
			if _, closes := closed[path]; closes || noindex {
				return nil
			}
			if before > 0 {
				before--
				return nil
			}
			if err := gives(route, path); err != nil {
				return err
			}
			if err := read.take(len(path)); err != nil {
				return err
			}
			out.WriteString("<url><loc>")
			a.writeAddress(&out, path)
			out.WriteString("</loc></url>\n")
			if left--; left == 0 {
				return full
			}
			return nil
		})
		if err == full {
			break
		} else if err != nil {
			return nil, false, err
		}
	}
	out.WriteString("</urlset>\n")
	return out.Bytes(), left < perSitemap, nil
}

// writeAddress writes a full address as a sitemap holds it: escaped as an
// address, then as XML.
func (a *aboutSite) writeAddress(out *bytes.Buffer, path string) {
	xml.EscapeText(out, []byte(a.publication.Origin+(&url.URL{Path: path}).EscapedPath()))
}
