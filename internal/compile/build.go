package compile

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/evanw/esbuild/pkg/api"

	"github.com/grimalschi/shugo/internal/jsrt"
	"github.com/grimalschi/shugo/internal/project"
	"github.com/grimalschi/shugo/internal/route"
	"github.com/grimalschi/shugo/internal/skeleton"
	"github.com/grimalschi/shugo/internal/sourcemap"
	"github.com/grimalschi/shugo/internal/svelte"
)

// The files a compiled project consists of, under the output folder.
const (
	Bundle  = "eval.mjs"      // the code of the project: renders the pages it is asked for
	Site    = "site.json"     // the skeleton of the site: files, routes, the shell
	Assets  = "assets"        // style sheets, published under AssetsURL
	Sources = "sources.json"  // what the project was compiled from
	Warned  = "warnings.json" // what the compiler warned about
)

// AssetsURL is where the files of the Assets folder are published.
const AssetsURL = "/_assets/"

// SPAAssetsDir and SPAAssetsURL hold the independent asset sets of SPAs.
const (
	SPAAssetsDir = "spa"
	SPAAssetsURL = AssetsURL + SPAAssetsDir + "/"
)

// searchModule is the framework's module of searches; a project takes
// search from the module shugo.
const searchModule = "shugo:search"

// Result is a compiled project.
type Result struct {
	Site *skeleton.Site
	// ID changes whenever the compiled project does.
	ID string
	// Warnings are what the compiler warned about, each at its place.
	Warnings Errors
}

// Build compiles the project and writes the result under its output folder.
func Build(p *project.Project) (*Result, error) {
	if err := checkStrays(p); err != nil {
		return nil, err
	}
	paths, err := p.Templates()
	if err != nil {
		return nil, err
	}
	modules, err := p.PageModules()
	if err != nil {
		return nil, err
	}
	spas, err := p.Spas()
	if err != nil {
		return nil, err
	}
	found, err := svelte.Find(p.Root)
	if err != nil {
		return nil, err
	}
	b := &builder{project: p, paths: paths, modules: modules, found: spas, ids: map[string]int{}, sveltePackage: found}
	for id, path := range paths {
		b.ids[path] = id
	}
	defer b.closeCompilers()
	if err := b.readSpas(spas); err != nil {
		return nil, err
	}
	if err := b.compile(); err != nil {
		return nil, err
	}
	routes, err := b.routes()
	if err != nil {
		return nil, err
	}
	if err := b.findShown(routes); err != nil {
		return nil, err
	}
	output := p.Path(project.Output)
	assets := filepath.Join(output, Assets)
	if err := os.MkdirAll(assets, 0o755); err != nil {
		return nil, err
	}
	islands, err := b.buildIslands()
	if err != nil {
		return nil, err
	}
	inBrowser, err := b.buildSpas()
	if err != nil {
		return nil, err
	}
	bundled, err := b.bundle(routes, islands, inBrowser)
	if err != nil {
		return nil, err
	}
	unseen, err := b.checkUnseen(bundled, islands, inBrowser)
	if err != nil {
		return nil, err
	}
	bundled.files = append(bundled.files, unseen...)
	shell, err := b.readDocument()
	if err != nil {
		return nil, err
	}
	site := &skeleton.Site{
		Origin: p.Config.Site, Redirects: p.Config.Redirects, Routes: routes, Shell: shell, Assets: []string{},
		Search: bundled.search,
	}
	if site.Origin == "" {
		site.Origin = "http://localhost"
	}
	// What works only in a browser does nothing in a file a page shows. A
	// file an island or an SPA shows too, by any chain of imports, is left
	// alone: it works there. The bundles of both list the files of their
	// graphs.
	works := map[string]bool{}
	if islands != nil {
		for _, file := range islands.files {
			works[file] = true
		}
	}
	if inBrowser != nil {
		for _, file := range inBrowser.files {
			works[file] = true
		}
	}
	var warnings Errors
	for i, path := range paths {
		site.Files = append(site.Files, skeleton.File{Path: path, Shared: bundled.shared[path], Contextual: bundled.contextual[path]})
		static := bundled.shown[path] && !works[path]
		warnings = append(warnings, b.units[i].warnings(static)...)
	}
	for _, path := range b.modules {
		site.Files = append(site.Files, skeleton.File{Path: path})
	}
	for _, one := range b.spas {
		site.Files = append(site.Files, skeleton.File{Path: one.Path})
	}

	sheets, err := b.sheets(append([]styleSet{{styles: bundled.styles}}, b.spaStyles(routes, inBrowser, bundled)...))
	if err != nil {
		return nil, err
	}
	stylesheet := sheets[0]
	site.Assets = append(site.Assets, stylesheet.assets...)
	bundled.files = append(bundled.files, stylesheet.inputs...)
	if islands != nil {
		for _, file := range islands.assets {
			if err := writeHashedFile(file.Path, file.Contents); err != nil {
				return nil, err
			}
			site.Assets = append(site.Assets, filepath.Base(file.Path))
		}
		site.IslandPrograms = islands.programs
		bundled.files = append(bundled.files, islands.files...)
		warnings = append(warnings, islands.warnings...)
	}
	if inBrowser != nil {
		if err := b.spaHeads(routes, inBrowser, sheets[1:]); err != nil {
			return nil, err
		}
		for _, file := range inBrowser.assets {
			if err := writeHashedFile(file.Path, file.Contents); err != nil {
				return nil, err
			}
			name, err := filepath.Rel(assets, file.Path)
			if err != nil {
				return nil, err
			}
			site.Assets = append(site.Assets, filepath.ToSlash(name))
		}
		site.Assets = append(site.Assets, inBrowser.sheets...)
		bundled.files = append(bundled.files, inBrowser.files...)
		warnings = append(warnings, inBrowser.warnings...)
	}
	if sheet := stylesheet.sheet; sheet != nil {
		name := "styles." + digest(sheet)[:10] + ".css"
		if err := writeHashedFile(filepath.Join(assets, name), sheet); err != nil {
			return nil, err
		}
		site.Assets = append(site.Assets, name)
		site.Mounts = map[string]string{"head": `<link rel="stylesheet" href="` + AssetsURL + name + `">`}
	}
	slices.Sort(site.Assets)
	site.Assets = slices.Compact(site.Assets)

	data, err := site.Encode()
	if err != nil {
		return nil, err
	}
	sources, err := json.Marshal(b.sources(bundled.files))
	if err != nil {
		return nil, err
	}
	// The warnings are kept with what the compiler made: whoever asks how
	// the site stands learns them without compiling it again.
	warnings = append(warnings, bundled.warnings...).once()
	warned, err := json.Marshal(warnings)
	if err != nil {
		return nil, err
	}
	for name, content := range map[string][]byte{Bundle: bundled.code, Bundle + ".map": bundled.smap, Site: data, Sources: sources, Warned: warned} {
		if err := os.WriteFile(filepath.Join(output, name), content, 0o644); err != nil {
			return nil, err
		}
	}
	return &Result{Site: site, ID: digest(data, bundled.code), Warnings: warnings}, nil
}

// A running server can still render a previously built store. Publish new
// hashed files without truncating the assets it refers to.
func writeHashedFile(path string, contents []byte) error {
	if current, err := os.ReadFile(path); err == nil && bytes.Equal(current, contents) {
		return nil
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".shugo-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if err := f.Chmod(0o644); err != nil {
		return err
	}
	if _, err := f.Write(contents); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// Load reads a project that Build has compiled before.
func Load(p *project.Project) (*Result, error) {
	data, err := os.ReadFile(p.Path(project.Output, Site))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errors.New("the project is not compiled yet: run `shugo build` first")
	} else if err != nil {
		return nil, err
	}
	code, err := os.ReadFile(p.Path(project.Output, Bundle))
	if err != nil {
		return nil, err
	}
	site, err := skeleton.Decode(data)
	if err != nil {
		return nil, err
	}
	result := &Result{Site: site, ID: digest(data, code)}
	// A project compiled by an older Shugo has no warnings kept, and a
	// damaged list of them is no reason not to show the site.
	if warned, err := os.ReadFile(p.Path(project.Output, Warned)); err == nil {
		json.Unmarshal(warned, &result.Warnings)
	}
	return result, nil
}

// sources is the list of what a project was compiled from: its templates,
// the modules among its pages, the files of its SPAs, and every file that
// went into the bundles with a hash of its content; and the format of the
// skeleton, the version of Svelte and the revision of the compiler that made
// it.
type sources struct {
	Templates []string          `json:"templates"`
	Modules   []string          `json:"modules"`
	Spas      []project.Spa     `json:"spas"`
	Files     map[string]string `json:"files"`
	// Below are the addresses of the SPAs that others lie below, and Beside
	// the files of public/ that do: see besideSpas.
	Below    []string `json:"below"`
	Beside   []string `json:"beside"`
	Format   int      `json:"format"`
	Svelte   string   `json:"svelte"`
	Revision int      `json:"revision"`
}

// The compiler can need a fresh build even when the format of the skeleton
// and the version of Svelte stay the same. Revision 2 adds the search build
// protocol to the generated bundle, along with the current compiler input
// tracking; 3 takes search from the module shugo and drops shugo:catalog; 4
// has Svelte compile the templates; 5 counts the files of the package
// manager in every project; 6 bundles the packages of npm with the code; 7
// takes Svelte from its package, which the package shugo depends on; 8 reads
// the document from src/document.html; 9 has SPAs, and takes into the code
// of the pages what they show alone; 15 lets projects use the publication
// origin in their output. Revision 16 isolates each SPA's assets.
const sourcesRevision = 16

// packageFiles tell which packages of npm the project has. The packages
// that the code of the site imports are bundled with it, and their files
// count one by one; these count too, for what reads node_modules past the
// bundle, such as Tailwind.
var packageFiles = []string{"package.json", "bun.lock", "package-lock.json", "pnpm-lock.yaml", "yarn.lock"}

// sources hashes the files of the project that the compiled result depends on.
func (b *builder) sources(bundled []string) sources {
	out := sources{Templates: b.paths, Modules: b.modules, Spas: b.found, Below: b.below, Beside: b.beside, Files: map[string]string{}, Format: skeleton.Version, Svelte: svelte.Version, Revision: sourcesRevision}
	// A template and the document count as they were read: they may have
	// changed since.
	for _, unit := range b.units {
		out.Files[unit.path] = digest([]byte(unit.source))
	}
	out.Files[project.Document] = b.document
	for _, spa := range b.spas {
		if spa.below {
			out.Files[spa.documentPath()] = spa.document
		}
	}
	// A file that would be taken for the document is not there: one that
	// comes to be is a change, for the build to tell of it.
	for _, stray := range strays {
		out.Files[stray.path] = ""
	}
	for _, name := range slices.Concat(bundled, []string{project.Settings}, packageFiles) {
		if _, read := out.Files[name]; !read {
			out.Files[name] = hashFile(b.project.Path(filepath.FromSlash(name)))
		}
	}
	return out
}

// readDocument reads the document every page stands in, src/document.html,
// or takes the one of the framework, and cuts it into the shell of the
// pages. It keeps the hash of what it read, as hashFile writes it.
func (b *builder) readDocument() (skeleton.Shell, error) {
	text := skeleton.DefaultShell
	data, err := os.ReadFile(b.project.Path(filepath.FromSlash(project.Document)))
	switch {
	case err == nil:
		text, b.document = string(data), digest(data)
	case !errors.Is(err, fs.ErrNotExist):
		return skeleton.Shell{}, err
	}
	shell, err := skeleton.ParseShell(text)
	if err != nil {
		return skeleton.Shell{}, fmt.Errorf("%s: %w", project.Document, err)
	}
	return shell, nil
}

// strays are the files that would be taken for the document, and that
// nothing reads: what the document was called before 24 November 2026, and
// what SvelteKit calls it.
var strays = []struct{ path, why, rename string }{
	{"src/site.html", "the document every page stands in is called " + project.Document + " now", "rename this file"},
	{"src/app.html", "this is how SvelteKit names the document every page stands in, and Shugo names it " + project.Document,
		"rename this file, and write " + skeleton.HeadPlace + " and " + skeleton.BodyPlace + " in it"},
}

// checkStrays tells of the strays a project has: without a word, its pages
// would stand in another document than its author wrote.
func checkStrays(p *project.Project) error {
	is := func(name string) bool {
		info, err := os.Stat(p.Path(filepath.FromSlash(name)))
		return err == nil && !info.IsDir()
	}
	var errs Errors
	for _, stray := range strays {
		switch {
		case !is(stray.path):
		case is(project.Document):
			errs = append(errs, &Error{Path: stray.path, Message: stray.why + "; the project has it: remove this file"})
		default:
			errs = append(errs, &Error{Path: stray.path, Message: stray.why + ": " + stray.rename})
		}
	}
	if len(errs) > 0 {
		return errs
	}
	return nil
}

// hashFile returns a hash of the content of a file, or nothing if it cannot
// be read: a file that is not there is a state of its own.
func hashFile(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return digest(data)
}

var (
	ErrUncompiled   = errors.New("the project has no compiled source manifest")
	ErrIncompatible = errors.New("the compiled source manifest is incompatible with this version of Shugo")
	ErrOutdated     = errors.New("the project has changed since it was compiled")
)

// Changed tells whether the project needs compilation. Development commands
// rebuild for any of the conditions that Check reports.
func Changed(p *project.Project) (bool, error) {
	err := Check(p)
	switch err {
	case ErrUncompiled, ErrIncompatible, ErrOutdated:
		return true, nil
	default:
		return false, err
	}
}

// Check verifies that a compiled project matches its inputs and this version
// of Shugo.
func Check(p *project.Project) error {
	data, err := os.ReadFile(p.Path(project.Output, Sources))
	if errors.Is(err, fs.ErrNotExist) {
		return ErrUncompiled
	} else if err != nil {
		return err
	}
	var compiled sources
	if err := json.Unmarshal(data, &compiled); err != nil || compiled.Format != skeleton.Version ||
		compiled.Svelte != svelte.Version || compiled.Revision != sourcesRevision {
		return ErrIncompatible
	}
	templates, err := p.Templates()
	if err != nil {
		return err
	}
	modules, err := p.PageModules()
	if err != nil {
		return err
	}
	spas, err := p.Spas()
	if err != nil {
		return err
	}
	same := func(a, b project.Spa) bool {
		return a.Path == b.Path && slices.Equal(a.Files, b.Files) && slices.Equal(a.Modules, b.Modules)
	}
	if !slices.Equal(templates, compiled.Templates) || !slices.Equal(modules, compiled.Modules) || !slices.EqualFunc(spas, compiled.Spas, same) {
		return ErrOutdated
	}
	beside, err := besideSpas(p, compiled.Below)
	if err != nil {
		return err
	}
	if !slices.Equal(beside, compiled.Beside) {
		return ErrOutdated
	}
	// The files are read several at once: a package of icons brings
	// thousands.
	type file struct{ name, hash string }
	files := make(chan file)
	var differ atomic.Bool
	var group sync.WaitGroup
	for range runtime.GOMAXPROCS(0) {
		group.Go(func() {
			for f := range files {
				if !differ.Load() && hashFile(p.Path(filepath.FromSlash(f.name))) != f.hash {
					differ.Store(true)
				}
			}
		})
	}
	for name, hash := range compiled.Files {
		if differ.Load() {
			break
		}
		files <- file{name, hash}
	}
	close(files)
	group.Wait()
	if differ.Load() {
		return ErrOutdated
	}
	return nil
}

func digest(parts ...[]byte) string {
	sum := sha256.New()
	for _, part := range parts {
		sum.Write(part)
	}
	return hex.EncodeToString(sum.Sum(nil))[:32]
}

type builder struct {
	project *project.Project
	paths   []string       // the regular .svelte files, sorted
	ids     map[string]int // the number of every template: its place in paths
	units   []*unit
	// modules are the modules among the pages that give files, sorted.
	// Their numbers follow those of the templates.
	modules []string
	// document is the hash of src/document.html as it was read; empty
	// without it.
	document string
	// sveltePackage is the package svelte the build takes Svelte from, and
	// svelte its compilers, which compile the templates, the islands and the
	// modules with runes; see compilers.
	sveltePackage  *svelte.Package
	svelte         *svelte.Pool
	svelteFailed   error
	startCompilers sync.Once
	// islands are the parts of the graphs of the islands Svelte compiled.
	islands islandParts
	// found are the SPAs of the project, spas what the build knows of those
	// that have an address, and browser the parts of their graphs Svelte
	// compiled. The numbers of their files follow those of the modules.
	found   []project.Spa
	spas    []*spa
	browser browserParts
	// below are the addresses of the SPAs that others lie below, and beside
	// the files of public/ that do: see besideSpas.
	below, beside []string
	// shown are the files that pages show, when it matters before anything
	// is bundled; nil when it does not. See findShown.
	shown map[string]bool
	// packages are what the build has read of the packages of npm the code
	// imports, and libraries the components of packages Svelte compiled
	// for the pages, by their paths from the root of the project.
	packages  npmPackages
	libraries sync.Map
	// loaded are the components of packages and the modules with runes
	// Svelte compiled for the pages, and the modules of the framework it
	// compiled for SPAs, as the bundler takes them.
	loaded loadedFiles
}

// roleOf tells what a file is by where it lies.
func roleOf(path string) role {
	rel, inPages := strings.CutPrefix(path, project.Pages+"/")
	switch {
	case !inPages:
		return component
	case pathBase(rel) == route.Layout:
		return layout
	}
	if _, routed, err := route.Parse(rel); err == nil && !routed {
		return component
	}
	return page
}

// compile has Svelte compile every template, several at a time.
func (b *builder) compile() error {
	b.units = make([]*unit, len(b.paths))
	if len(b.paths) == 0 {
		return nil
	}
	failures := make([]error, len(b.paths))
	var group sync.WaitGroup
	for id, path := range b.paths {
		group.Go(func() { b.units[id], failures[id] = b.compileTemplate(path) })
	}
	group.Wait()

	var errs Errors
	for _, err := range failures {
		switch err := err.(type) {
		case nil:
		case Errors:
			errs = append(errs, err...)
		default:
			return err
		}
	}
	if len(errs) > 0 {
		return errs
	}
	return nil
}

// compilers returns the compilers of Svelte of the build, which start when
// they are first needed. A compiler compiles one file at a time, in a
// millisecond or two, and takes longer to start: a large project has a few
// work at once.
func (b *builder) compilers() (*svelte.Pool, error) {
	b.startCompilers.Do(func() {
		files := len(b.paths)
		for _, one := range b.found {
			files += len(one.Files)
		}
		b.svelte, b.svelteFailed = b.sveltePackage.StartPool(b.project.Runtime(), b.project.Root, min(runtime.NumCPU(), 1+files/32, 4))
	})
	return b.svelte, b.svelteFailed
}

func (b *builder) closeCompilers() {
	if b.svelte != nil {
		b.svelte.Close()
	}
}

func (b *builder) compileTemplate(path string) (*unit, error) {
	source, err := os.ReadFile(b.project.Path(filepath.FromSlash(path)))
	if err != nil {
		return nil, err
	}
	compilers, err := b.compilers()
	if err != nil {
		return nil, err
	}
	compiled, err := compilers.Compile(path, string(source))
	var found svelte.Mistakes
	if errors.As(err, &found) {
		return nil, mistakes(path, found)
	}
	if err != nil {
		return nil, err
	}
	u := &unit{path: path, source: string(source), role: roleOf(path), Template: compiled}
	if len(u.IslandErrors) > 0 && (u.role != component || len(b.spas) == 0) {
		return nil, mistakes(path, u.IslandErrors)
	}
	if u.role == layout && !u.Facts.Renders {
		return nil, Errors{{Path: path, Line: 1, Column: 1, Message: "a layout shows the page inside itself: put {@render children()} where the page goes, with let { children } = $props()"}}
	}
	return u, nil
}

// segmentsOf returns the segments of a route as the skeleton has them, and
// whether there is a parameter among them.
func segmentsOf(r route.Route) (out []skeleton.Segment, dynamic bool) {
	out = []skeleton.Segment{}
	for _, s := range r.Segments {
		switch s.Kind {
		case route.Param:
			out, dynamic = append(out, skeleton.Segment{Param: s.Name}), true
		case route.Rest:
			out, dynamic = append(out, skeleton.Segment{Rest: s.Name}), true
		default:
			out = append(out, skeleton.Segment{Text: s.Name})
		}
	}
	return out, dynamic
}

// layoutsAround returns the layouts around a file among the pages, the
// outermost first: every folder from src/pages/ down to it may hold one.
func (b *builder) layoutsAround(file string) []int {
	out := []int{}
	for _, dir := range foldersTo(file, project.Pages) {
		if layout, found := b.ids[dir+"/"+route.Layout]; found {
			out = append(out, layout)
		}
	}
	return out
}

// foldersTo returns the folders from top down to the one a file lies in.
func foldersTo(file, top string) []string {
	relative, inside := strings.CutPrefix(file, top+"/")
	if !inside {
		return nil
	}
	out := []string{top}
	for dir := top; ; {
		name, rest, deeper := strings.Cut(relative, "/")
		if !deeper {
			return out
		}
		dir += "/" + name
		out = append(out, dir)
		relative = rest
	}
}

// routes makes a route of every page, of every module among the pages and of
// every SPA, and finds the layouts around the pages and the SPAs.
func (b *builder) routes() ([]skeleton.Route, error) {
	// A file among the pages: a page of templates, or a module, which has
	// no unit and whose number follows those of the templates.
	type source struct {
		id   int
		path string
		unit *unit
	}
	var sources []source
	for id, path := range b.paths {
		if b.units[id].role == page {
			sources = append(sources, source{id, path, b.units[id]})
		}
	}
	for i, path := range b.modules {
		sources = append(sources, source{len(b.paths) + i, path, nil})
	}

	var errs Errors
	var out []skeleton.Route
	parsed := map[int]route.Route{} // by file
	shapes := map[string]string{}
	for _, f := range sources {
		errorf := func(format string, arguments ...any) {
			errs = append(errs, &Error{Path: f.path, Line: 1, Column: 1, Message: fmt.Sprintf(format, arguments...)})
		}
		p, _, err := route.Parse(strings.TrimPrefix(f.path, project.Pages+"/"))
		if err != nil {
			errorf("%s", err)
			continue
		}
		if other, taken := shapes[p.Shape()]; taken {
			errorf("this file and %s give the same addresses", other)
			continue
		}
		shapes[p.Shape()] = f.path

		segments, dynamic := segmentsOf(p)
		r := skeleton.Route{File: f.id, Pattern: p.Pattern(), Segments: segments, Extension: p.Extension, Layouts: []int{}}
		// What a module exports is known when it runs.
		if f.unit != nil && dynamic && !f.unit.Facts.Paths {
			errorf(`the name of this page has a parameter, so its <script module> must say which pages there are: import { query } from "shugo"; export function getStaticPaths() { return query("products").select("slug").all().map((row) => ({ params: { slug: row.slug } })) }; without a data database, return the list itself: [{ params: { … } }]`)
		}
		// A module gives files that are not HTML, and has no layouts.
		if f.unit != nil {
			r.Layouts = b.layoutsAround(f.path)
		}
		parsed[f.id] = p
		out = append(out, r)
	}
	pathOf := func(id int) string { return slices.Concat(b.paths, b.modules)[id] }
	out, more := b.spaRoutes(out, parsed, shapes, pathOf)
	if errs = append(errs, more...); len(errs) > 0 {
		return nil, errs
	}
	route.Sort(out, func(r skeleton.Route) route.Route { return parsed[r.File] })
	return out, nil
}

// bundled is what the bundler made of the modules of all files.
type bundled struct {
	code, smap []byte
	files      []string        // the files of the project that went into the bundle
	shared     map[string]bool // which files can be computed once for all pages
	contextual map[string]bool // which can, where the place gives them no context
	// shown are the modules that the pages and their layouts import, by any
	// chain of imports: the templates among them are shown on static pages.
	// An island ends a chain, since what it imports is bundled apart.
	shown    map[string]bool
	styles   []style                         // the style sheets in the order they apply
	stylesOf func(modules ...string) []style // those that modules bring, alone
	warnings Errors
	search   bool
}

// bundle links the modules of the pages, the code they import and the
// library of the framework into one file.
func (b *builder) bundle(routes []skeleton.Route, islands *islandOutput, spas *spaOutput) (*bundled, error) {
	// The entry names the modules of the pages, of their layouts, of the
	// modules among them and of the documents of the SPAs: a page is computed
	// from its route, and a shared block from a component that one of them
	// shows. A component comes in with what shows it, so one that only
	// islands and SPAs show stays out with all it imports: that is code for
	// the browser. The rest of what the run needs to know is in the skeleton
	// of the site.
	//
	// The files come in their order: style sheets apply in the order of
	// imports.
	imported := routed(routes)
	var entry strings.Builder
	entry.WriteString("import { run } from \"shugo:runtime\";\n")
	var table, pages []string
	files := slices.Concat(b.paths, b.modules)
	for id, path := range files {
		if imported[id] {
			fmt.Fprintf(&entry, "import * as $%d from %s;\n", id, quote("./"+path))
			table = append(table, fmt.Sprintf("[%d, $%d]", id, id))
			pages = append(pages, path)
		}
	}
	for i := range b.spas {
		id := len(files) + i
		fmt.Fprintf(&entry, "import * as $%d from %s;\n", id, quote(fmt.Sprintf("%s%d", spaDocument, id)))
		table = append(table, fmt.Sprintf("[%d, $%d]", id, id))
	}
	fmt.Fprintf(&entry, "await run([%s]);\n", strings.Join(table, ", "))

	compiled := map[string]bool{} // see lazily
	result := lazily(b.serverOptions(entry.String(), islands, spas, compiled), compiled)
	if len(result.Errors) > 0 {
		return nil, b.diagnoseAll(result.Errors)
	}
	out := &bundled{}
	for _, file := range result.OutputFiles {
		if strings.HasSuffix(file.Path, ".map") {
			out.smap = file.Contents
		} else {
			out.code = file.Contents
		}
	}
	for _, message := range result.Warnings {
		// A page without getStaticPaths is what most pages are.
		if message.ID != "import-is-undefined" {
			out.warnings = append(out.warnings, b.warning(message))
		}
	}
	if err := b.graph(result.Metafile, pages, out, compiled); err != nil {
		return nil, err
	}
	return out, nil
}

// serverOptions are the options of a bundle of code for the server that
// starts from entry. compiled are the files of packages that Svelte compiles
// which the bundle takes in, see lazily.
func (b *builder) serverOptions(entry string, islands *islandOutput, spas *spaOutput, compiled map[string]bool) api.BuildOptions {
	root := b.project.Root
	plugin := api.Plugin{Name: "shugo", Setup: func(build api.PluginBuild) {
		rejectOldTemplates(build)
		// A layout wraps the pages of its folder by itself; the entry
		// imports it, and no file of the project does.
		build.OnResolve(api.OnResolveOptions{Filter: `(^|/)\+layout\.svelte$`, Namespace: "file"}, func(args api.OnResolveArgs) (api.OnResolveResult, error) {
			return api.OnResolveResult{}, fmt.Errorf("%s is a layout, which wraps the pages of its folder by itself, and no file imports it: markup that pages share goes into a component of src/components/", args.Path)
		})
		// The code Svelte compiled takes svelte/internal/server through
		// the framework, which gives it its own {@html}; the rest of Svelte
		// comes from the package svelte that the build runs.
		build.OnResolve(api.OnResolveOptions{Filter: `^svelte/internal/server$`}, func(args api.OnResolveArgs) (api.OnResolveResult, error) {
			if _, resolving := args.PluginData.(svelte.Resolving); resolving || args.Namespace == "shugo" {
				return api.OnResolveResult{}, nil
			}
			return api.OnResolveResult{Path: svelteServer, Namespace: "shugo"}, nil
		})
		b.sveltePackage.Runtime(build, false)
		// shugo is the module the code of a project imports from; shugo:…
		// are the framework's own, and a template is shown through
		// shugo:runtime. A search came from shugo:search, and from
		// shugo:catalog in the experiment with islands, before 22 November
		// 2026: such an import is told where search is now.
		build.OnResolve(api.OnResolveOptions{Filter: `^shugo(:|$)`}, func(args api.OnResolveArgs) (api.OnResolveResult, error) {
			path := args.Path
			switch {
			case path == "shugo":
				path = shugoModule
			case args.Namespace == "file" && (path == searchModule || path == "shugo:catalog"):
				return api.OnResolveResult{}, fmt.Errorf(`search comes from the module shugo: import { search } from "shugo", and names its table: search("products", { … })`)
			}
			return api.OnResolveResult{Path: path, Namespace: "shugo"}, nil
		})
		build.OnLoad(api.OnLoadOptions{Filter: `.*`, Namespace: "shugo"}, func(args api.OnLoadArgs) (api.OnLoadResult, error) {
			var contents string
			switch args.Path {
			case "shugo:runtime":
				contents = jsrt.Source
			case "shugo:entry":
				contents = entry
			case "shugo:query":
				contents = jsrt.Query
			case shugoModule:
				contents = shugoExports
			case "shugo:wire":
				contents = jsrt.Wire
			case searchModule:
				contents = jsrt.Search
			case svelteServer:
				contents = "export * from \"svelte/internal/server\";\nexport { html } from \"shugo:runtime\";"
			case "shugo:island-eval":
				if islands == nil {
					return api.OnLoadResult{}, fmt.Errorf("the Svelte island evaluation module needs a %s import", project.IslandSuffix)
				}
				contents = islands.eval
			default:
				id, err := strconv.Atoi(strings.TrimPrefix(args.Path, spaDocument))
				if at := id - len(b.paths) - len(b.modules); err == nil && spas != nil && at >= 0 && at < len(spas.bundles) {
					contents = spaModule(id, spas.bundles[at].place)
					break
				}
				return api.OnLoadResult{}, fmt.Errorf(`there is no module %s: a project imports from "shugo"`, args.Path)
			}
			return api.OnLoadResult{Contents: &contents, Loader: api.LoaderJS, ResolveDir: root}, nil
		})
		// A template is two modules: the component Svelte compiled, under
		// the suffix ?svelte, and the module the others import, which shows
		// that component through the framework.
		build.OnLoad(api.OnLoadOptions{Filter: `\.svelte$`}, func(args api.OnLoadArgs) (api.OnLoadResult, error) {
			rel := b.relative(args.Path)
			if project.IsIsland(rel) {
				if islands == nil || (islands.names[rel].path == "" && !islands.any) {
					return api.OnLoadResult{}, fmt.Errorf("import the island %s as a default component directly in a regular %s template", rel, project.TemplateExtension)
				}
				contents := `import { island } from "shugo:runtime"; import { islands } from "shugo:island-eval"; export default island(islands.get(` + quote(rel) + `));`
				return api.OnLoadResult{Contents: &contents, Loader: api.LoaderJS, ResolveDir: filepath.Dir(args.Path)}, nil
			}
			id, known := b.ids[rel]
			switch {
			case known:
			case project.SpaOf(rel) != "":
				return api.OnLoadResult{}, fmt.Errorf("%s is a part of the SPA %s, which lives in the browser alone, and a page cannot show it: what both show goes into a component of src/components/", rel, project.SpaOf(rel))
			case args.Suffix == "":
				if name, _ := project.PackageOf(args.Path); name != "" {
					if stand, ok := later(args.Path, compiled); ok {
						return stand, nil
					}
					return b.library(args.Path)
				}
				fallthrough
			case !strings.HasPrefix(rel, project.Source+"/"):
				return api.OnLoadResult{}, fmt.Errorf("%s lies outside %s/: the templates of a project are in %s/, components in %s/components/", rel, project.Source, project.Source, project.Source)
			default:
				return api.OnLoadResult{}, fmt.Errorf("this file is not among the sources of the project")
			}
			var contents string
			if args.Suffix == compiledSuffix {
				u := b.units[id]
				contents = u.Code + "\n//# sourceMappingURL=data:application/json;base64," + base64.StdEncoding.EncodeToString([]byte(u.Map)) + "\n"
			} else {
				compiled := quote("./" + pathBase(rel) + compiledSuffix)
				contents = fmt.Sprintf("import { component } from \"shugo:runtime\";\nimport compiled from %s;\nexport * from %s;\nexport default component(%d, compiled);\n", compiled, compiled, id)
			}
			return api.OnLoadResult{Contents: &contents, Loader: api.LoaderJS, ResolveDir: filepath.Dir(args.Path)}, nil
		})
		build.OnLoad(api.OnLoadOptions{Filter: `\.svelte\.(js|ts)$`, Namespace: "file"}, func(args api.OnLoadArgs) (api.OnLoadResult, error) {
			if stand, ok := later(args.Path, compiled); ok {
				return stand, nil
			}
			return b.runeModule(args.Path)
		})
		b.checkPackages(build)
		leaveOut(build)
		// Style sheets do not go into JavaScript: they are collected and
		// built into a file of their own.
		build.OnLoad(api.OnLoadOptions{Filter: `\.css$`}, func(args api.OnLoadArgs) (api.OnLoadResult, error) {
			empty := ""
			return api.OnLoadResult{Contents: &empty, Loader: api.LoaderJS}, nil
		})
	}}
	return api.BuildOptions{
		EntryPoints:   []string{"shugo:entry"},
		Bundle:        true,
		Format:        api.FormatESModule,
		Platform:      api.PlatformNode,
		Target:        api.ESNext,
		Charset:       api.CharsetUTF8,
		Conditions:    conditions,
		External:      []string{"bun:sqlite"}, // built into Bun; Node has node:sqlite
		Alias:         map[string]string{"@": filepath.Join(root, project.Source)},
		Plugins:       []api.Plugin{plugin},
		AbsWorkingDir: root,
		Outfile:       filepath.Join(root, project.Output, Bundle),
		Sourcemap:     api.SourceMapLinked,
		LegalComments: api.LegalCommentsNone,
		Metafile:      true,
		Write:         false,
		LogLevel:      api.LogLevelSilent,
	}
}

// conditions are those of the exports of packages the bundler takes: a
// package of components names them by "svelte", as SvelteKit and Vite take
// them, and Svelte and other packages leave out by "production" what only
// runs in development.
var conditions = []string{"svelte", "production"}

// library compiles a component of a package of npm for the server, once
// for all the builds of lazily. It is shown where it stands, in the block of
// the component that shows it, and never as a shared block of its own; what
// it shows may depend on that place, and then so does what the component
// that shows it shows.
func (b *builder) library(path string) (api.OnLoadResult, error) {
	rel := b.relative(path)
	return b.loaded.once(path, func() (api.OnLoadResult, error) {
		data, err := os.ReadFile(path)
		if err != nil {
			return api.OnLoadResult{}, err
		}
		compilers, err := b.compilers()
		if err != nil {
			return api.OnLoadResult{}, err
		}
		compiled, err := compilers.CompileLibrary(rel, string(data))
		var found svelte.Mistakes
		if errors.As(err, &found) {
			return api.OnLoadResult{Errors: messagesOf(rel, found, nil)}, nil
		}
		if err != nil {
			return api.OnLoadResult{}, err
		}
		b.libraries.Store(rel, compiled)
		contents := compiled.Code + "\n//# sourceMappingURL=data:application/json;base64," + base64.StdEncoding.EncodeToString([]byte(compiled.Map)) + "\n"
		return api.OnLoadResult{Contents: &contents, Loader: api.LoaderJS, ResolveDir: filepath.Dir(path)}, nil
	})
}

// libraryOf returns the component of a package a module of the bundle is,
// by its path from the root of the project, or nil.
func (b *builder) libraryOf(name string) *svelte.Template {
	if compiled, ok := b.libraries.Load(name); ok {
		return compiled.(*svelte.Template)
	}
	return nil
}

// loadedFiles are what Svelte compiled of files for the code of the pages,
// as the bundler takes them, by their paths: lazily runs a build more than
// once, and each file is compiled once.
type loadedFiles struct {
	files sync.Map // string → *loadedFile
}

type loadedFile struct {
	done   sync.Once
	result api.OnLoadResult
	err    error
}

// once returns what load gives of a file, calling load the first time a
// build loads the file and never again.
func (l *loadedFiles) once(path string, load func() (api.OnLoadResult, error)) (api.OnLoadResult, error) {
	found, _ := l.files.LoadOrStore(path, &loadedFile{})
	f := found.(*loadedFile)
	f.done.Do(func() { f.result, f.err = load() })
	return f.result, f.err
}

// runeModule compiles a module with runes, .svelte.js or .svelte.ts, for
// the server, once for all the builds of lazily. Svelte reads JavaScript
// alone: the types of a .svelte.ts file are taken away first, and the source
// map of Svelte is carried through that of the types, so that a place in
// the code is a place in the file. A module of a package is not warned of.
func (b *builder) runeModule(path string) (api.OnLoadResult, error) {
	return b.loaded.once(path, func() (api.OnLoadResult, error) { return b.compileRuneModule(path) })
}

func (b *builder) compileRuneModule(path string) (api.OnLoadResult, error) {
	rel := b.relative(path)
	source, types, err := withoutTypes(path)
	var compiled *svelte.Template
	if err == nil {
		var compilers *svelte.Pool
		if compilers, err = b.compilers(); err != nil {
			return api.OnLoadResult{}, err
		}
		compiled, err = compilers.CompileModule(rel, source)
	}
	var found svelte.Mistakes
	if errors.As(err, &found) {
		return api.OnLoadResult{Errors: messagesOf(rel, found, types)}, nil
	}
	if err != nil {
		return api.OnLoadResult{}, err
	}
	smap := []byte(compiled.Map)
	if types != nil {
		code, err := sourcemap.Parse(smap)
		if err != nil {
			return api.OnLoadResult{}, err
		}
		smap = code.Through(types).JSON()
	}
	contents := compiled.Code + "\n//# sourceMappingURL=data:application/json;base64," + base64.StdEncoding.EncodeToString(smap) + "\n"
	var warnings []api.Message
	if name, _ := project.PackageOf(path); name == "" {
		warnings = messagesOf(rel, compiled.Warnings, types)
	}
	return api.OnLoadResult{Contents: &contents, Loader: api.LoaderJS, ResolveDir: filepath.Dir(path), Warnings: warnings}, nil
}

// withoutTypes reads a file that Svelte compiles and takes the types away from
// a .svelte.ts file: Svelte reads JavaScript alone. types leads from the code
// to the file; nil for a file of another kind. A mistake in the file comes as
// svelte.Mistakes.
func withoutTypes(path string) (code string, types *sourcemap.Map, err error) {
	data, err := os.ReadFile(path)
	if err != nil || !strings.HasSuffix(path, ".svelte.ts") {
		return string(data), nil, err
	}
	stripped := api.Transform(string(data), api.TransformOptions{Loader: api.LoaderTS, Target: api.ESNext, Sourcefile: filepath.Base(path), Sourcemap: api.SourceMapExternal, LogLevel: api.LogLevelSilent})
	if len(stripped.Errors) > 0 {
		var found svelte.Mistakes
		for _, m := range stripped.Errors {
			found = append(found, svelte.Message{Line: m.Location.Line, Column: m.Location.Column + 1, Text: m.Text})
		}
		return "", nil, found
	}
	types, err = sourcemap.Parse(stripped.Map)
	return string(stripped.Code), types, err
}

// messagesOf tells the bundler of mistakes or warnings of Svelte in a file.
// types, when the file is TypeScript, leads from the code Svelte read to the
// file.
func messagesOf(path string, found []svelte.Message, types *sourcemap.Map) []api.Message {
	out := make([]api.Message, len(found))
	for i, m := range found {
		line, column := m.Line, m.Column-1
		if types != nil {
			if _, sourceLine, sourceColumn, ok := types.Find(line-1, column); ok {
				line, column = sourceLine+1, sourceColumn
			}
		}
		out[i] = api.Message{Text: m.Text, Location: &api.Location{File: path, Line: line, Column: column}}
	}
	return out
}

// Report stale imports even when the old file has already been renamed.
func rejectOldTemplates(build api.PluginBuild) {
	build.OnResolve(api.OnResolveOptions{Filter: `\.shugo$`}, func(args api.OnResolveArgs) (api.OnResolveResult, error) {
		if !filepath.IsAbs(args.Path) && !strings.HasPrefix(args.Path, "./") &&
			!strings.HasPrefix(args.Path, "../") && !strings.HasPrefix(args.Path, "@/") {
			return api.OnResolveResult{}, nil // an npm package may have a dot in its name
		}
		return api.OnResolveResult{}, fmt.Errorf("update the import %q to %q; Shugo templates now use %s", args.Path,
			strings.TrimSuffix(args.Path, ".shugo")+project.TemplateExtension, project.TemplateExtension)
	})
}

// unitOf returns the template a module of the bundle is made of: the
// component Svelte compiled from it, or the module that shows it.
func (b *builder) unitOf(name string) *unit {
	if id, known := b.ids[strings.TrimSuffix(name, compiledSuffix)]; known {
		return b.units[id]
	}
	return nil
}

// relative returns the path of a file of the project as the units know it.
func (b *builder) relative(path string) string {
	if !filepath.IsAbs(path) {
		return filepath.ToSlash(path)
	}
	rel, err := filepath.Rel(b.project.Root, path)
	if err != nil {
		return filepath.ToSlash(path)
	}
	return filepath.ToSlash(rel)
}

// diagnoseAll turns the messages of the bundler into errors in the files
// of the project.
func (b *builder) diagnoseAll(messages []api.Message) error {
	var errs Errors
	for _, message := range messages {
		if message.Location == nil {
			return errors.New(message.Text)
		}
		errs = append(errs, b.diagnose(message))
	}
	return errs
}

// warning places a warning of the bundler as diagnose places an error.
func (b *builder) warning(message api.Message) *Error {
	if message.Location == nil {
		return &Error{Message: message.Text}
	}
	return b.diagnose(message)
}

// diagnose turns a message of the bundler about a place in a file into an
// error at that place. A place in the code Svelte compiled from a template,
// or from a component of a package, becomes the place in the file that the
// code was compiled from.
func (b *builder) diagnose(message api.Message) *Error {
	at := message.Location
	path := strings.TrimSuffix(b.relative(at.File), compiledSuffix)
	var compiled string
	if id, known := b.ids[path]; known {
		compiled = b.units[id].Map
	} else if library := b.libraryOf(path); library != nil {
		compiled = library.Map
	} else {
		return &Error{Path: at.File, Line: at.Line, Column: at.Column + 1, Message: b.explained(message.Text)}
	}
	line, column := 1, 1
	if smap, err := sourcemap.Parse([]byte(compiled)); err == nil {
		if _, sourceLine, sourceColumn, found := smap.Find(at.Line-1, at.Column); found {
			line, column = sourceLine+1, sourceColumn+1
		}
	}
	return &Error{Path: path, Line: line, Column: column, Message: b.explained(message.Text)}
}

// explained adds to a message of the bundler what to do, where Shugo knows
// better: a type imported without type is no export of its module, as
// Svelte keeps a plain import of it; and a package brings a file that
// cannot be bundled.
func (b *builder) explained(text string) string {
	if told := notCode(text); told != "" {
		return told
	}
	m := missingExport.FindStringSubmatch(text)
	if m == nil {
		return text
	}
	source, err := os.ReadFile(b.project.Path(filepath.FromSlash(m[1])))
	if err != nil || !regexp.MustCompile(`\b(?:interface|type)\s+`+regexp.QuoteMeta(m[2])+`\b`).Match(source) {
		return text
	}
	return fmt.Sprintf("%s: %s is a type, and a type is imported with type, import type { %s } from …, or import { type %s, … } from …", text, m[2], m[2], m[2])
}

var missingExport = regexp.MustCompile(`^No matching export in "([^"]+)" for import "([^"]+)"`)

// shugoModule is the module shugo as the bundler knows it.
const shugoModule = "shugo:module"

// shugoExports is the module shugo: what the code of a project imports. Its
// types are npm/shugo/index.d.ts, which the package shugo gives a project.
const shugoExports = "export { query, paginate, page, origin } from \"shugo:runtime\";\nexport { search } from \"shugo:search\";"

// svelteServer is svelte/internal/server as the code Svelte compiled takes it.
const svelteServer = "shugo:svelte-server"

// spaDocument, with the number of an SPA among the files, is the module of
// the page that is its document.
const spaDocument = "shugo:spa-document-"

// compiledSuffix names the component Svelte compiled from a template.
const compiledSuffix = "?svelte"

// graph reads from the bundler which module imports which. It gives the
// order of style sheets, tells which files can be computed once for all
// pages: those that do not depend on the page themselves and import nothing
// that does, and which ones the pages show. pages are the files of the
// pages, of their layouts and of the modules among them; compiled are the
// files of packages Svelte compiled: the others it compiles were left out
// of the bundle, and are no sources of it.
func (b *builder) graph(metafile string, pages []string, out *bundled, compiled map[string]bool) error {
	var meta struct {
		Inputs  metaInputs `json:"inputs"`
		Outputs map[string]struct {
			Inputs map[string]struct {
				Bytes int `json:"bytesInOutput"`
			} `json:"inputs"`
		} `json:"outputs"`
	}
	if err := json.Unmarshal([]byte(metafile), &meta); err != nil {
		return err
	}
	// Esbuild's output graph excludes unused imports and tree-shaken code.
	for _, file := range meta.Outputs {
		out.search = out.search || file.Inputs["shugo:"+searchModule].Bytes > 0
	}
	names := slices.Sorted(maps.Keys(meta.Inputs))
	out.files = b.filesIn(meta.Inputs, compiled)

	// A file is shown when a page leads to it. The code of an island imports
	// the islands' own bundle, which holds the modules of their graphs.
	out.shown = map[string]bool{}
	meta.Inputs.walk(func(name string) { out.shown[name] = true }, pages...)

	// A file that depends on the page passes that on to all that import it,
	// and so does a file that depends on the place a component stands at.
	// A template or a component of a package knows it of itself; another
	// module depends on the page when it takes page or paginate from the
	// module shugo, and on the context of its place when it takes the
	// context of Svelte.
	own, placed, context := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, name := range names {
		if u := b.unitOf(name); u != nil {
			own[name], placed[name], context[name] = u.own(), u.placed(), u.Facts.Context
			continue
		}
		if library := b.libraryOf(name); library != nil {
			own[name], placed[name], context[name] = library.Facts.Page, placedBy(library.Facts), library.Facts.Context
			continue
		}
		if strings.Contains(name, ":") || b.sveltePackage.Contains(b.project.Path(filepath.FromSlash(name))) {
			continue // the framework and Svelte are not files of the project
		}
		for _, imported := range meta.Inputs[name].Imports {
			if strings.HasSuffix(imported.Path, shugoModule) || b.sveltePackage.Contains(b.project.Path(filepath.FromSlash(imported.Path))) {
				source, err := os.ReadFile(b.project.Path(filepath.FromSlash(name)))
				if err != nil {
					return err
				}
				own[name], context[name] = importsPage(string(source)), importsContext(string(source))
				break
			}
		}
	}
	for _, flags := range []map[string]bool{own, placed, context} {
		for changed := true; changed; {
			changed = false
			for _, name := range names {
				for _, imported := range meta.Inputs[name].Imports {
					if flags[imported.Path] && !flags[name] {
						flags[name], changed = true, true
					}
				}
			}
		}
	}
	// A layout is kept apart from the pages in any case: once for the site
	// when it reads nothing of the page.
	out.shared, out.contextual = map[string]bool{}, map[string]bool{}
	for name := range meta.Inputs {
		if id, known := b.ids[name]; known {
			switch b.units[id].role {
			case layout:
				out.shared[name] = !own[name]
			case component:
				out.shared[name] = !own[name] && !placed[name] && !context[name]
				out.contextual[name] = !own[name] && !placed[name] && context[name]
			}
		}
	}

	out.stylesOf = func(modules ...string) []style {
		return b.stylesIn(meta.Inputs, func(name string) (style, bool) {
			if u := b.unitOf(name); u != nil && u.CSS != "" && !strings.HasSuffix(name, compiledSuffix) {
				return style{text: u.CSS, from: u.path}, true
			}
			if library := b.libraryOf(name); library != nil && library.CSS != "" {
				return style{text: library.CSS, from: name}, true
			}
			return style{}, false
		}, modules...)
	}
	for _, name := range names {
		if strings.HasSuffix(name, "shugo:entry") {
			out.styles = out.stylesOf(name)
		}
	}
	return nil
}
