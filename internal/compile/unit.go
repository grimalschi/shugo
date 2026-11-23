// Package compile turns the sources of a project into what the next stages
// run: one JavaScript bundle in which the code Svelte compiled from the
// templates renders the pages, reading the data database of the project
// through query from the module shugo, and the skeleton of the site.
package compile

import (
	"slices"

	"github.com/grimalschi/shugo/internal/svelte"
)

// role is what a template is to the site.
type role int

const (
	component role = iota
	page
	layout
)

// unit is one regular .svelte file, compiled by Svelte for a server.
type unit struct {
	path, source string
	role         role
	*svelte.Template
}

// warnings are what Svelte warns about in the file and, when the file is a
// part of a static page, where it uses what works only in a browser, each
// with its place.
func (u *unit) warnings(static bool) []string {
	found := u.Warnings
	if static {
		found = slices.Concat(found, u.BrowserOnly)
	}
	out := make([]string, len(found))
	for i, w := range found {
		out[i] = (&Error{Path: u.path, Line: w.Line, Column: w.Column, Message: w.Text}).Error()
	}
	return out
}

// own tells that the file itself cannot be computed once for all pages: it
// shows what differs from page to page.
func (u *unit) own() bool {
	return u.Facts.Page
}

// placed tells that what the file shows depends on the place it stands at
// wherever it stands: it calls $props.id(), whose ids count the components
// rendered before it, or shows a snippet inside a <select>, whose value
// marks the <option> the snippet shows. Such a component is rendered where
// it stands, and so is any that shows it. One that takes the context of
// Svelte, which the components around it give, depends on its place only
// where the place gives a context or a snippet: see Facts.Context.
func (u *unit) placed() bool {
	return placedBy(u.Facts)
}

// placedBy tells, by what Svelte read of a component, that what it shows
// depends on the place it stands at wherever it stands; see placed.
func placedBy(f svelte.Facts) bool {
	return f.ID || f.Select
}
