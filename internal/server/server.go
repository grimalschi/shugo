package server

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync"

	"github.com/grimalschi/shugo/internal/compile"
	"github.com/grimalschi/shugo/internal/onlyread"
	"github.com/grimalschi/shugo/internal/project"
	"github.com/grimalschi/shugo/internal/render"
	"github.com/grimalschi/shugo/internal/store"
)

// Server answers requests for the pages and the files of one site. A page
// is built anew for every request from what the store has at that moment.
type Server struct {
	Pages *Pages
	// Origin is the public address when serving a single site.
	Origin string
	// Inject adds caller-provided HTML to rendered documents of a single site.
	Inject []render.Injection
	// Root is the folder of the project: its files of the public folder are
	// published as they are, and those the compiler made, under
	// compile.AssetsURL.
	Root string
	// Space is the folder of the project the site was built into:
	// project.Output unless it is development mode's.
	Space string
	// Live, when set, tells open pages to reload after every update.
	Live *Live
	// Search answers the searches of the site from their published indices.
	Search *Search
	// Failed is called with every error that a visitor sees as a status 500.
	Failed func(error)
}

// OpenPublished prepares a server for the published output of a project.
// The caller releases its readers after the server has stopped serving requests.
func OpenPublished(root string) (*Server, func(), error) {
	st := store.OpenShown(root, path.Join(project.Output, store.Filename))
	st.Limit(MaxRead)
	pages := NewPages(st)
	if err := pages.Ready(); err != nil {
		st.Close()
		return nil, nil, err
	}
	search := NewShownSearch(root, project.Output)
	return &Server{Pages: pages, Root: root, Search: search}, func() {
		search.Close()
		st.Close()
	}, nil
}

// The page shown for an address that has no page.
const notFound = "/404"

var buffers = sync.Pool{New: func() any { return new([]byte) }}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.serveHTTP(w, r, render.Publication{Origin: s.Origin, Inject: s.Inject})
}

func (s *Server) serveHTTP(w http.ResponseWriter, r *http.Request, publication render.Publication) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "this site only answers GET and HEAD", http.StatusMethodNotAllowed)
		return
	}
	address := r.URL.Path
	switch {
	case strings.HasPrefix(address, compile.AssetsURL):
		name := compiledAssetName(r.URL)
		if name == "" {
			http.NotFound(w, r)
			return
		}
		// The name of such a file changes with its content.
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		space := s.Space
		if space == "" {
			space = project.Output
		}
		if !s.file(w, r, path.Join(space, compile.Assets), name) {
			w.Header().Del("Cache-Control")
			http.NotFound(w, r)
		}
		return
	case s.Live != nil && address == livePath:
		s.Live.serve(w, r)
		return
	case len(address) > 1 && strings.HasSuffix(address, "/"):
		// A page has one address, the one without a slash at the end.
		target := strings.TrimRight(address, "/")
		if target == "" {
			target = "/"
		}
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, target, http.StatusPermanentRedirect)
		return
	}
	// A request has only so much time, and none once its visitor has left.
	ctx, done := context.WithTimeout(r.Context(), maxTime)
	defer done()
	if s.Search != nil && s.searchIndex(w, r.WithContext(ctx)) {
		return
	}

	buffer := buffers.Get().(*[]byte)
	defer buffers.Put(buffer)
	var forRequest func() replaceIsland
	filtered := false
	if s.Search != nil && r.URL.RawQuery != "" {
		forRequest = func() replaceIsland { return s.forRequest(ctx, r.URL, &filtered) }
	}
	page, err := s.Pages.render(ctx, (*buffer)[:0], address, forRequest, publication)
	if errors.Is(err, errSearchTooLong) {
		http.Error(w, errSearchTooLong.Error(), http.StatusRequestURITooLong)
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	// An SPA answers all its addresses with one document. The status tells
	// whether a screen of it is shown at this one; at the address of the
	// document there may be none.
	var document string
	status := http.StatusOK
	if page.Site != nil && (!page.Found || page.Site.Routes[page.Route].Spa != nil) {
		if spa, screen, ok := page.Site.Spa(r.URL.EscapedPath()); ok {
			document = spa
			if !screen {
				status = http.StatusNotFound
			}
		}
	}
	if page.Found && address != notFound && status == http.StatusOK {
		*buffer = page.Body
		if filtered {
			w.Header().Set("X-Robots-Tag", "noindex")
			w.Header().Set("Link", fmt.Sprintf("<%s>; rel=\"canonical\"", (&url.URL{Path: address}).EscapedPath()))
		}
		s.answer(w, r, status, page)
		return
	}
	if page.Site != nil {
		if target, ok := page.Site.Redirects[address]; ok {
			http.Redirect(w, r, target, http.StatusMovedPermanently)
			return
		}
	}
	if s.file(w, r, project.Public, address) {
		return
	}
	// The sitemap and robots.txt of a project that writes none.
	if document == "" {
		about, found, err := s.about(ctx, address, publication)
		if err != nil {
			s.fail(w, err)
			return
		}
		if found {
			s.answer(w, r, http.StatusOK, about)
			return
		}
	}
	// No page and no file: the document of the SPA the address belongs to,
	// the page for what is not there, or a plain answer.
	if document == "" {
		document, status, forRequest = notFound, http.StatusNotFound, nil
	}
	page, err = s.Pages.render(ctx, (*buffer)[:0], document, forRequest, publication)
	if err != nil {
		s.fail(w, err)
		return
	}
	if !page.Found {
		http.Error(w, "404 page not found", http.StatusNotFound)
		return
	}
	*buffer = page.Body
	s.answer(w, r, status, page)
}

// compiledAssetName keeps every SPA's files under its canonical URL prefix.
// File names below that prefix may still use ordinary URL escaping.
func compiledAssetName(u *url.URL) string {
	name := strings.TrimPrefix(u.Path, compile.AssetsURL)
	if name == "." || !fs.ValidPath(name) {
		return ""
	}
	dir, rest, _ := strings.Cut(name, "/")
	if strings.EqualFold(dir, compile.SPAAssetsDir) {
		key, _, hasFile := strings.Cut(rest, "/")
		if !hasFile || key != strings.ToLower(key) || !strings.HasPrefix(u.EscapedPath(), compile.SPAAssetsURL+key+"/") {
			return ""
		}
	}
	return name
}

// answer answers with a page. The page may differ at the next request, so
// the browser asks every time, with the tag of the page it has: the same
// page is answered with 304 and no body.
func (s *Server) answer(w http.ResponseWriter, r *http.Request, status int, page Page) {
	header := w.Header()
	header.Set("Content-Type", page.Type)
	header.Set("Cache-Control", "no-cache")
	if status == http.StatusOK {
		tag := pageTag(page.Body)
		header.Set("ETag", tag)
		if hasTag(r.Header.Get("If-None-Match"), tag) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}
	write(w, r, status, page.Body)
}

func (s *Server) fail(w http.ResponseWriter, err error) {
	// Nobody reads the answer to a visitor who has left.
	if s.Failed != nil && !errors.Is(err, context.Canceled) {
		s.Failed(err)
	}
	if errors.Is(err, store.ErrBusy) {
		w.Header().Set("Retry-After", "1")
		http.Error(w, "503 the site is being updated", http.StatusServiceUnavailable)
		return
	}
	http.Error(w, "500 the page could not be built", http.StatusInternalServerError)
}

// about makes the file about the site at an address, if the server has one
// to give there: the sitemap, one of its files, or robots.txt. See sitemap.go.
func (s *Server) about(ctx context.Context, address string, publication render.Publication) (page Page, found bool, err error) {
	name := strings.TrimPrefix(address, "/")
	if publication.Origin == "" || !aboutName(name) {
		return page, false, nil
	}
	public := func(name string) bool {
		if s.Root == "" {
			return false
		}
		file, err := onlyread.Open(s.Root, path.Join(project.Public, name))
		if err != nil {
			return false
		}
		file.Close()
		return true
	}
	err = s.Pages.store.View(func(v *store.View) error {
		site, err := s.Pages.skeleton(v)
		if err != nil {
			return err
		}
		about := aboutSite{ctx: ctx, view: v, site: site, publication: publication, public: public}
		page.Body, found, err = about.file(name)
		return err
	})
	if page.Type = mime.TypeByExtension(path.Ext(name)); page.Type == "" {
		page.Type = "text/plain; charset=utf-8"
	}
	return page, found, err
}

// file answers with a file of a folder of the project if there is one at the
// address: a regular file that lies in the project. A link that leads out of it
// is none.
func (s *Server) file(w http.ResponseWriter, r *http.Request, folder, address string) bool {
	if s.Root == "" {
		return false
	}
	// Clean keeps the path inside the folder whatever the address holds.
	file, err := onlyread.Open(s.Root, path.Join(folder, path.Clean("/"+address)))
	if err != nil {
		return false
	}
	defer file.Close()
	serveFile(w, r, file)
	return true
}
