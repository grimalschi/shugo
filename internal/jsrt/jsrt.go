// Package jsrt holds the JavaScript side of the framework: the library that
// shows the components Svelte compiled from the templates, cuts the pages
// they render into blocks and hands them to the Go side, and the queries to
// the data database of the project. It is bundled into every project and
// runs on Bun or on Node. What SPAs run in the browser is here too.
package jsrt

import _ "embed"

// Source is the library as an ECMAScript module, known to the bundle as
// "shugo:runtime".
//
//go:embed runtime.js
var Source string

// Query is the module the library reads the data database with:
// "shugo:query".
//
//go:embed query.js
var Query string

// Search is the module of searches of tables: "shugo:search", which the
// module shugo gives search from.
//
//go:embed search.js
var Search string

//go:embed wire.js
var Wire string

// SpaModules are the modules of the framework an SPA runs in the browser,
// by the names the bundle knows them by: "shugo:spa" is what its document
// starts, and "shugo:spa-page" what the module shugo gives its files. Svelte
// compiles those whose files end with .svelte or .svelte.js.
var SpaModules = map[string]Module{
	"shugo:spa":         {"start.js", spaStart},
	"shugo:spa-find":    {"find.js", spaFind},
	"shugo:spa-state":   {"state.svelte.js", spaState},
	"shugo:spa-view":    {"View.svelte", spaView},
	"shugo:spa-failed":  {"Failed.svelte", spaFailed},
	"shugo:spa-missing": {"Missing.svelte", spaMissing},
	"shugo:spa-page":    {"page.js", `export { page } from "shugo:spa-state";`},
}

// Module is a module of the framework.
type Module struct{ File, Source string }

//go:embed spa/start.js
var spaStart string

//go:embed spa/find.js
var spaFind string

//go:embed spa/state.svelte.js
var spaState string

//go:embed spa/View.svelte
var spaView string

//go:embed spa/Failed.svelte
var spaFailed string

//go:embed spa/Missing.svelte
var spaMissing string
