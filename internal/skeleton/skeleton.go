// Package skeleton is what the compiler makes of a project for the runtime:
// its files, its routes and the shell the pages stand in. It holds no code of
// the project, so the runtime can show any page without running anything the
// project's author wrote: the HTML of the pages is kept when they are
// computed.
package skeleton

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"unicode/utf8"
)

// Version changes when an older runtime could not read the format any more,
// or this one an older format: 2 is the skeleton of Svelte templates, with
// snippets and <svelte:element>; 3 writes addresses as they are, as Svelte
// does, and has no operation of its own for them; 4 puts the head of a page
// together where the <head> ends, and layouts show no head of their own; 5
// puts every page into the shell of the site; 7 writes Svelte islands and
// keeps the programs of those shown on request, with the searches they are
// bound to; 8 has no templates: Svelte renders the pages, and they are kept
// as HTML; 9 tells of a file that is shared where the place gives it no
// context of Svelte; 10 has SPAs, which live in the browser. 6 was a format
// of the experiment with islands.
const Version = 10

// Site is a whole compiled project.
type Site struct {
	Version int `json:"version"`
	// Files are the templates, the modules among the pages and the SPAs, by
	// number.
	Files  []File  `json:"files"`
	Routes []Route `json:"routes"`
	// Shell is the document every page stands in.
	Shell Shell `json:"shell"`
	// Mounts is markup the framework adds to pages by name: under "head" at
	// the end of the head, as the link to the style sheet of the pages, and
	// under "body" at the end of the body.
	Mounts map[string]string `json:"mounts,omitempty"`
	// Redirects sends one path to another.
	Redirects map[string]string `json:"redirects,omitempty"`
	// Assets lists the public files the compiler made for this build. The
	// assets folder keeps those of earlier builds too, for a server that
	// still shows them; an export copies the files of this list alone.
	Assets []string `json:"assets"`
	// IslandPrograms holds the precompiled markup of request-bound islands
	// and the component views they call. Keys are source-relative paths.
	IslandPrograms map[string][]IslandOp `json:"islandPrograms,omitempty"`
	// Search tells that the project searches tables: the indices of its
	// searches are kept up to date while it is computed.
	Search bool `json:"search,omitempty"`
}

// File is one compiled template, a module among the pages, or an SPA: its
// folder, or its file.
type File struct {
	Path string `json:"path"`
	// Shared tells that the template shows the same on every page when it is
	// given the same props: it reads nothing of the page it is on, and
	// nothing of the place it stands at. Such a block is computed and kept
	// once for the whole site.
	Shared bool `json:"shared,omitempty"`
	// Contextual tells that it shows the same on every page for the same
	// props where the place it stands at gives it no context of Svelte and
	// no snippet: it takes the context, and a shared block is rendered
	// without one.
	Contextual bool `json:"contextual,omitempty"`
}

// Route is one file among the pages and the addresses it gives: a page of
// templates, a module that gives files of another type, or an SPA.
type Route struct {
	File     int       `json:"file"`
	Pattern  string    `json:"pattern"` // "/products/[slug]", "/sitemap.xml"
	Segments []Segment `json:"segments"`
	// Extension ends the addresses of a route whose file is a module: it
	// gives files of that type, ".xml", and not pages of HTML.
	Extension string `json:"extension,omitempty"`
	// Layouts are the files wrapped around the page, the outermost first.
	Layouts []int `json:"layouts"`
	// Spa is set for the route of an SPA, which has one page: the document
	// that shows all its screens, in the browser.
	Spa *Spa `json:"spa,omitempty"`
}

// Spa is what the server knows of an SPA: at which addresses it has a
// screen. It answers all of them with one document, and what the document
// shows there, the browser knows alone.
type Spa struct {
	// Below tells that the addresses below that of the SPA are its own too,
	// with a screen or without: it is a folder, and not a page.
	Below   bool     `json:"below,omitempty"`
	Screens []Screen `json:"screens"`
	// AssetsPrefix is the base URL of the files built for this SPA.
	AssetsPrefix string `json:"assetsPrefix,omitempty"`
	// Shell is an optional document of the SPA itself.
	Shell *Shell `json:"shell,omitempty"`
	// Head is the markup the framework adds at the end of the head of the
	// document, in place of that of the pages: see Mounts.
	Head string `json:"head,omitempty"`
}

// Screen is a screen of an SPA, by the addresses it is shown at.
type Screen struct {
	Pattern  string    `json:"pattern"` // "/admin/products/[id]"
	Segments []Segment `json:"segments"`
	File     string    `json:"file,omitempty"`
}

// Spa returns the SPA that an address, as a request writes it, belongs to:
// the address of its document, and whether a screen of it is shown there. ok
// is false for an address of no SPA. The browser looks an address up the same
// way: find in internal/jsrt/spa/find.js.
func (s *Site) Spa(escaped string) (document string, screen, ok bool) {
	var parts []string
	if escaped != "/" {
		for _, part := range strings.Split(strings.TrimPrefix(escaped, "/"), "/") {
			part, err := url.PathUnescape(part)
			if err != nil || part == "" {
				return "", false, false
			}
			parts = append(parts, part)
		}
	}
	for i := range s.Routes {
		r := &s.Routes[i]
		if r.Spa == nil || len(parts) < len(r.Segments) || (len(parts) > len(r.Segments) && !r.Spa.Below) || !fits(r.Segments, parts[:len(r.Segments)]) {
			continue
		}
		for _, one := range r.Spa.Screens {
			if fits(one.Segments, parts) {
				return r.Pattern, true, true
			}
		}
		return r.Pattern, false, true
	}
	return "", false, false
}

// Fits tells whether an address is one the route can give.
func (r *Route) Fits(path string) bool {
	if r.Extension != "" {
		var named bool
		if path, named = strings.CutSuffix(path, r.Extension); !named || strings.HasSuffix(path, "/") {
			return false
		}
	}
	var parts []string
	if path != "/" {
		parts = strings.Split(path[1:], "/")
	}
	return fits(r.Segments, parts)
}

// fits tells whether the parts of an address are what segments name.
func fits(segments []Segment, parts []string) bool {
	for at, segment := range segments {
		switch {
		case segment.Rest != "":
			// The rest takes what the segments after it leave, be it nothing.
			return len(parts) >= len(segments)-at-1
		case len(parts) == 0 || (segment.Text != "" && segment.Text != parts[0]):
			return false
		}
		parts = parts[1:]
	}
	return len(parts) == 0
}

// Params reads the parameters of a page from its address, as page.params
// has them: what the address was made of, backwards. A rest that took
// nothing is not among them. The address must fit the route: see Fits. The
// runtime reads them the same way: parameters in internal/jsrt/runtime.js.
func (r *Route) Params(path string) map[string]string {
	path = strings.TrimSuffix(path, r.Extension)
	var parts []string
	if path != "/" {
		parts = strings.Split(path[1:], "/")
	}
	params := map[string]string{}
	for at, segment := range r.Segments {
		switch {
		case segment.Rest != "":
			// The rest takes what the segments after it leave.
			taken := len(parts) - (len(r.Segments) - at - 1)
			if taken > 0 {
				params[segment.Rest] = strings.Join(parts[:taken], "/")
			}
			parts = parts[taken:]
			continue
		case segment.Param != "":
			params[segment.Param] = parts[0]
		}
		parts = parts[1:]
	}
	return params
}

// Span returns two addresses that every address of the route lies between,
// in the order of their bytes. Every one starts with the text of the segments
// before the first parameter, /products of /products/[slug], and goes on
// with a slash, with the dot of its extension, or with nothing.
func (r *Route) Span() (after, before string) {
	start := ""
	for _, segment := range r.Segments {
		if segment.Text == "" {
			break
		}
		start += "/" + segment.Text
	}
	if start == "" {
		return "", "0" // every address starts with a slash, and "0" follows it
	}
	_, last := utf8.DecodeLastRuneInString(start)
	return start[:len(start)-last], start + "0"
}

// FileRoute tells whether a route of the site is that of a module among the
// pages, which gives files that are not HTML.
func (s *Site) FileRoute(route int) bool {
	return route >= 0 && route < len(s.Routes) && s.Routes[route].Extension != ""
}

// Segment is one part of an address between slashes: text, a parameter that
// stands for one part, or a parameter that stands for all the parts left.
type Segment struct {
	Text  string `json:"text,omitempty"`
	Param string `json:"param,omitempty"`
	Rest  string `json:"rest,omitempty"`
}

// Shell is the document every page stands in, src/document.html: its markup
// before the place of the head, %shugo.head%, between it and the place of
// the body, %shugo.body%, and after that.
type Shell struct {
	Before string `json:"before"`
	Middle string `json:"middle"`
	After  string `json:"after"`
}

// The places of a shell.
const (
	HeadPlace   = "%shugo.head%"
	BodyPlace   = "%shugo.body%"
	OriginPlace = "%shugo.origin%"
)

// DefaultShell is the document of a project without src/document.html.
const DefaultShell = `<!doctype html>
<html>
  <head>
    <meta charset="utf-8">
    <meta name="viewport" content="width=device-width, initial-scale=1">
    %shugo.head%
  </head>
  <body>
    %shugo.body%
  </body>
</html>
`

// ParseShell cuts the text of a document at its two places.
func ParseShell(text string) (Shell, error) {
	for _, p := range []struct{ place, what string }{{HeadPlace, "what the templates give the <head>"}, {BodyPlace, "the page"}} {
		if n := strings.Count(text, p.place); n != 1 {
			return Shell{}, fmt.Errorf("%s must stand once, where %s goes, and stands %d times", p.place, p.what, n)
		}
	}
	before, rest, _ := strings.Cut(text, HeadPlace)
	middle, after, found := strings.Cut(rest, BodyPlace)
	if !found {
		return Shell{}, fmt.Errorf("%s must stand before %s", HeadPlace, BodyPlace)
	}
	return Shell{Before: before, Middle: middle, After: after}, nil
}

// marshal writes JSON without escaping "<", ">" and "&": a shell is markup.
func marshal(value any) ([]byte, error) {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return bytes.TrimRight(out.Bytes(), "\n"), nil
}

// Decode reads a site and checks that this runtime can show it.
func Decode(data []byte) (*Site, error) {
	site := &Site{}
	if err := json.Unmarshal(data, site); err != nil {
		return nil, err
	}
	if site.Version != Version {
		return nil, fmt.Errorf("skeleton: the project was compiled for format %d, this runtime reads format %d: run `shugo build`", site.Version, Version)
	}
	return site, nil
}

// Encode writes a site.
func (s *Site) Encode() ([]byte, error) {
	s.Version = Version
	return marshal(s)
}
