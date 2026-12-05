package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"
	"unicode/utf8"

	"github.com/grimalschi/shugo/internal/project"
	"github.com/grimalschi/shugo/internal/server"
	"github.com/grimalschi/shugo/internal/store"
)

// site tells the routes of the site, or the paths of the pages of one of them,
// as site.routes() and site.paths() of shugo give them to the code of the
// site. It is for the host of the site, which gives them to code of its own:
// Creai to the functions of a project, as env.SITE. It reads the site as it is
// shown and computes nothing: the built site as serve reads it, from a folder
// whose files the host need not trust, or with -dev the site of development
// mode, which may be running and updating it meanwhile.
func (c *command) site() error {
	if c.paged && !c.routed {
		return server.QuestionError("-after and -limit tell which paths of a route to give: name the route with -route, as shugo site names it")
	}
	var st *store.Store
	if c.toDev {
		var err error
		if st, err = store.OpenReading(c.project.Out(store.Filename)); err != nil {
			return c.unshown(err)
		}
	} else {
		st = store.OpenShown(c.project.Root, path.Join(project.Output, store.Filename))
	}
	defer st.Close()
	st.Limit(server.MaxRead)
	pages := server.NewPages(st)
	if !c.routed {
		routes, err := pages.Routes(c.ctx)
		if err != nil {
			return c.unshown(err)
		}
		return c.print(routes, func() string { return routesInWords(routes) })
	}
	paths, err := pages.Paths(c.ctx, c.route, c.after, c.limit)
	if err != nil {
		return c.unshown(err)
	}
	return c.print(paths, func() string { return pathsInWords(paths, c.after) })
}

// unshown tells why the site cannot be read, if there is none yet.
func (c *command) unshown(err error) error {
	switch {
	case c.toDev && (errors.Is(err, fs.ErrNotExist) || errors.Is(err, server.ErrEmpty)):
		return errors.New("development mode has computed no site yet: start it with shugo dev")
	case errors.Is(err, fs.ErrNotExist):
		return errors.New("there is no site yet: run `shugo build` first")
	}
	return err
}

// routesInWords tells the routes, each with its file, and with how many pages
// it has where it may have more than one.
func routesInWords(routes []server.Route) string {
	if len(routes) == 0 {
		return "the site has no routes to list"
	}
	total, width := 0, 0
	for _, r := range routes {
		total += r.Count
		width = max(width, utf8.RuneCountInString(r.Route))
	}
	var out strings.Builder
	fmt.Fprintf(&out, "%s in %s", counted(total, "page"), counted(len(routes), "route"))
	for _, r := range routes {
		fmt.Fprintf(&out, "\n  %-*s  %s", width, r.Route, r.File)
		if r.Count != 1 || strings.Contains(r.Route, "[") {
			fmt.Fprintf(&out, ", %s", counted(r.Count, "page"))
		}
	}
	return out.String()
}

// pathsInWords tells a portion of paths, one in a line, and where the next
// portion starts if there is more.
func pathsInWords(p server.Paths, after string) string {
	if len(p.Paths) == 0 && after != "" {
		return "no pages after " + after
	} else if len(p.Paths) == 0 {
		return "no pages"
	}
	var out strings.Builder
	for i, page := range p.Paths {
		if i > 0 {
			out.WriteString("\n")
		}
		out.WriteString(page.Path)
	}
	if p.HasMore {
		fmt.Fprintf(&out, "\nand more: -after %s", p.Paths[len(p.Paths)-1].Path)
	}
	return out.String()
}
