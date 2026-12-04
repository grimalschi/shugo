package compile

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/evanw/esbuild/pkg/api"

	"github.com/grimalschi/shugo/internal/jsrt"
	"github.com/grimalschi/shugo/internal/project"
	"github.com/grimalschi/shugo/internal/route"
	"github.com/grimalschi/shugo/internal/skeleton"
	"github.com/grimalschi/shugo/internal/sourcemap"
	"github.com/grimalschi/shugo/internal/svelte"
)

// An SPA is a section of the site, or a page of it, that lives in the
// browser alone: src/pages/admin.spa/, src/pages/login.spa.svelte. To the
// server it is one page, its document, which holds a place for the SPA and
// the table of its screens; no code of it runs there. Its screens are bundled
// for the browser, each file on its own, so that the code of a screen comes
// when it is shown; the layer of the framework in internal/jsrt/spa shows
// them by the address.

// spa is an SPA as the build knows it.
type spa struct {
	project.Spa
	base route.Route
	// below tells that the addresses below that of the SPA are its own: it
	// is a folder.
	below        bool
	screens      []screen // one that names more of an address comes earlier
	assetsPrefix string
	shell        *skeleton.Shell
	// document is the hash of the SPA's own document as it was read.
	document string
	// code are the files that are shown, each one's place the number the
	// table knows it by; missing is what is shown at an address without a
	// screen, by these numbers.
	code    []string
	missing []int
}

// screen is a screen of an SPA.
type screen struct {
	route.Route
	file string
	code []int // what is shown, by places in the code of the SPA: its layouts, the outermost first, and itself
}

// theMissing stands in the table for the framework's own words at an
// address without a screen.
const theMissing = -1

// readSpas reads the names of the files of the SPAs, and tells of the files
// that cannot be there.
func (b *builder) readSpas(found []project.Spa) error {
	var errs Errors
	for _, one := range found {
		name := strings.TrimPrefix(one.Path, project.Pages+"/")
		tell := func(path string, format string, arguments ...any) {
			errs = append(errs, &Error{Path: path, Message: fmt.Sprintf(format, arguments...)})
		}
		base, ok, err := route.ParseSpa(name)
		if err != nil {
			tell(one.Path, "%s", err)
			continue
		}
		if !ok {
			continue
		}
		for _, module := range one.Modules {
			if source, err := os.ReadFile(b.project.Path(filepath.FromSlash(module))); err == nil && exportsGet.Match(source) {
				tell(module, "this module exports GET, and the folder of an SPA gives no files of the site: its modules are code for the browser; a file the build makes lies outside of it, as src/pages/api/%s", path.Base(module))
			}
		}
		s := &spa{Spa: one, base: base, below: !strings.HasSuffix(one.Path, project.TemplateExtension), assetsPrefix: spaAssetPrefix(base.Pattern())}
		if s.below {
			if err := s.readDocument(b.project); err != nil {
				return err
			}
		}
		number := map[string]int{}
		add := func(file string) int {
			at, known := number[file]
			if !known {
				at = len(s.code)
				number[file], s.code = at, append(s.code, file)
			}
			return at
		}
		// layouts are those around a file of the folder, the outermost first.
		layouts := func(file string) (out []int) {
			if !s.below {
				return nil
			}
			for _, dir := range foldersTo(file, one.Path) {
				if layout := dir + "/" + route.Layout; slices.Contains(one.Files, layout) {
					out = append(out, add(layout))
				}
			}
			return out
		}
		shapes := map[string]string{}
		missing := ""
		for _, file := range one.Files {
			r, ok := base, true
			if s.below {
				if r, ok, err = route.ParseScreen(name, strings.TrimPrefix(file, one.Path+"/")); err != nil {
					tell(file, "%s", err)
					continue
				}
			}
			if !ok {
				continue
			}
			if other, taken := shapes[r.Shape()]; taken {
				tell(file, "this file and %s give the same addresses", other)
				continue
			}
			shapes[r.Shape()] = file
			if s.below && r.Pattern() == base.Pattern()+"/404" {
				missing = file
				continue
			}
			s.screens = append(s.screens, screen{Route: r, file: file, code: append(layouts(file), add(file))})
		}
		if len(s.screens) == 0 && len(errs) == 0 {
			tell(one.Path, "an SPA shows screens, and this folder has none: index%s is the one at %s", project.TemplateExtension, base.Pattern())
			continue
		}
		route.Sort(s.screens, func(one screen) route.Route { return one.Route })
		if missing != "" {
			s.missing = append(layouts(missing), add(missing))
		} else {
			s.missing = append(layouts(one.Path+"/404"+project.TemplateExtension), theMissing)
		}
		b.spas = append(b.spas, s)
		if s.below {
			b.below = append(b.below, base.Pattern())
		}
	}
	if len(errs) > 0 {
		return errs
	}
	var err error
	b.beside, err = besideSpas(b.project, b.below)
	return err
}

func (s *spa) documentPath() string { return s.Path + "/document.html" }

func (s *spa) readDocument(p *project.Project) error {
	file := s.documentPath()
	data, err := os.ReadFile(p.Path(filepath.FromSlash(file)))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	shell, err := skeleton.ParseShell(string(data))
	if err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	s.shell, s.document = &shell, digest(data)
	return nil
}

// spaAssetPrefix keeps the SPA's entire output under one URL segment. Escape each
// byte outside the safe set so folders and literal escape text cannot collide.
func spaAssetPrefix(address string) string {
	base := strings.TrimPrefix(address, "/")
	if base == "" {
		return SPAAssetsURL + "~00/"
	}
	const hex = "0123456789abcdef"
	const maxKey = 180 // leave room below a filesystem's limit for a path component
	var key strings.Builder
	for i := range len(base) {
		c := base[i]
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '-' {
			key.WriteByte(c)
		} else {
			key.WriteByte('~')
			key.WriteByte(hex[c>>4])
			key.WriteByte(hex[c&15])
		}
	}
	if key.Len() > maxKey {
		return fmt.Sprintf("%s~h%x/", SPAAssetsURL, sha256.Sum256([]byte(address)))
	}
	return SPAAssetsURL + key.String() + "/"
}

func (s *spa) assetDir() string {
	return strings.TrimSuffix(strings.TrimPrefix(s.assetsPrefix, AssetsURL), "/")
}

// besideSpas returns the addresses of the files of public/ that lie below
// those of SPAs, sorted.
func besideSpas(p *project.Project, below []string) ([]string, error) {
	var out []string
	for _, base := range below {
		top := p.Path(project.Public, filepath.FromSlash(base))
		err := filepath.WalkDir(top, func(path string, entry fs.DirEntry, err error) error {
			if errors.Is(err, fs.ErrNotExist) {
				return fs.SkipAll
			}
			if err != nil || entry.IsDir() {
				return err
			}
			rel, err := filepath.Rel(top, path)
			out = append(out, base+"/"+filepath.ToSlash(rel))
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	slices.Sort(out)
	return out, nil
}

// skeleton is the route of an SPA as the server knows it.
func (s *spa) skeleton() skeleton.Route {
	segments, _ := segmentsOf(s.base)
	r := skeleton.Route{Pattern: s.base.Pattern(), Segments: segments, Spa: &skeleton.Spa{
		Below: s.below, Screens: []skeleton.Screen{}, AssetsPrefix: s.assetsPrefix, Shell: s.shell,
	}}
	for _, one := range s.screens {
		segments, _ := segmentsOf(one.Route)
		r.Spa.Screens = append(r.Spa.Screens, skeleton.Screen{Pattern: one.Pattern(), Segments: segments, File: one.file})
	}
	return r
}

// exportsGet finds the GET of a module that gives a file of the site.
var exportsGet = regexp.MustCompile(`(?m)^\s*export\s+(?:(?:async\s+)?function\s+GET\b|(?:const|let)\s+GET\b|\{[^}]*\bGET\b)`)

// spaRoutes adds the routes of the SPAs to those of the pages, and tells of
// a page at an address of an SPA: the server would show the page, and a link
// inside the SPA a screen. shapes are the files of the routes by the shapes
// of their addresses, and paths the files of routes.
func (b *builder) spaRoutes(routes []skeleton.Route, parsed map[int]route.Route, shapes map[string]string, paths func(file int) string) ([]skeleton.Route, Errors) {
	var errs Errors
	pages := routes
	for i, s := range b.spas {
		id := len(b.paths) + len(b.modules) + i
		if other, taken := shapes[s.base.Shape()]; taken {
			errs = append(errs, &Error{Path: s.Path, Message: fmt.Sprintf("this SPA and %s give the same addresses", other)})
			continue
		}
		shapes[s.base.Shape()] = s.Path
		r := s.skeleton()
		r.File = id
		if s.shell == nil {
			r.Layouts = b.layoutsAround(s.Path)
		} else {
			r.Layouts = []int{}
		}
		parsed[id] = s.base
		routes = append(routes, r)
	}
	for _, s := range b.spas {
		if !s.below {
			continue
		}
		within := func(r route.Route) bool {
			if len(r.Segments) <= len(s.base.Segments) {
				return false
			}
			return slices.Equal(r.Segments[:len(s.base.Segments)], s.base.Segments)
		}
		for _, r := range pages {
			if within(parsed[r.File]) {
				errs = append(errs, &Error{Path: paths(r.File), Message: fmt.Sprintf("the addresses below %s belong to the SPA %s, and this file gives %s: move it into the SPA, or give it another address", s.base.Pattern(), s.Path, r.Pattern)})
			}
		}
		for _, other := range b.spas {
			if within(other.base) {
				errs = append(errs, &Error{Path: other.Path, Message: fmt.Sprintf("the addresses below %s belong to the SPA %s, and this SPA has the address %s: move its files there", s.base.Pattern(), s.Path, other.base.Pattern())})
			}
		}
	}
	return routes, errs
}

// spaOutput is what the bundler made of the SPAs.
type spaOutput struct {
	bundles  []spaBundle
	assets   []api.OutputFile
	sheets   []string // the files of their style sheets, written already
	files    []string // the files of the project that went into the bundles
	warnings Errors
}

type spaBundle struct {
	place  string // the markup of the place of the SPA, with what starts it
	inputs metaInputs
	start  spaCode
}

// buildSpas bundles the code of the SPAs for the browser and makes the places
// for them in their documents.
func (b *builder) buildSpas() (*spaOutput, error) {
	if len(b.spas) == 0 {
		return nil, nil
	}
	out := &spaOutput{}
	for _, s := range b.spas {
		if err := b.bundleSpa(s, out); err != nil {
			return nil, err
		}
	}
	if err := b.checkScreens(); err != nil {
		return nil, err
	}
	slices.Sort(out.files)
	out.files = slices.Compact(out.files)
	slices.SortStableFunc(out.warnings, func(a, b *Error) int { return strings.Compare(a.Path, b.Path) })
	return out, nil
}

// bundleSpa keeps every module and file from this SPA in its own graph.
func (b *builder) bundleSpa(s *spa, out *spaOutput) error {
	dir := b.project.Path(project.Output, Assets, filepath.FromSlash(s.assetDir()))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	entries := []api.EntryPoint{{InputPath: spaStart, OutputPath: "spa"}}
	for at, file := range s.code {
		entries = append(entries, api.EntryPoint{InputPath: b.project.Path(filepath.FromSlash(file)), OutputPath: fmt.Sprintf("spa-%d", at+1)})
	}
	compiled := map[string]bool{} // see lazily
	result := lazily(api.BuildOptions{
		EntryPointsAdvanced: entries,
		Bundle:              true,
		Splitting:           true,
		Format:              api.FormatESModule,
		Platform:            api.PlatformBrowser,
		Target:              api.ESNext,
		Charset:             api.CharsetUTF8,
		Conditions:          conditions,
		Alias:               map[string]string{"@": b.project.Path(project.Source)},
		Plugins:             []api.Plugin{b.spaPlugin(compiled)},
		AbsWorkingDir:       b.project.Root,
		Outdir:              dir,
		EntryNames:          "[name]-[hash]",
		ChunkNames:          "spa-shared-[hash]",
		AssetNames:          "spa-file-[name]-[hash]",
		PublicPath:          strings.TrimSuffix(s.assetsPrefix, "/"),
		Loader:              assetLoaders,
		MinifyIdentifiers:   true,
		MinifySyntax:        true,
		MinifyWhitespace:    true,
		LegalComments:       api.LegalCommentsNone,
		Metafile:            true,
		Write:               false,
		LogLevel:            api.LogLevelSilent,
	}, compiled)
	if len(result.Errors) > 0 {
		return b.diagnoseSpas(result.Errors)
	}
	var meta spaMeta
	if err := json.Unmarshal([]byte(result.Metafile), &meta); err != nil {
		return err
	}
	for _, message := range result.Warnings {
		out.warnings = append(out.warnings, b.diagnoseSpas([]api.Message{message})...)
	}
	for name := range meta.Inputs {
		if strings.Contains(name, ":") || b.leftOut(name, compiled) {
			continue
		}
		out.files = append(out.files, name)
		if part := b.browserPartOf(name); part != nil {
			for _, m := range messagesOf(name, part.code.Warnings, part.types) {
				out.warnings = append(out.warnings, &Error{Path: name, Line: m.Location.Line, Column: m.Location.Column + 1, Message: m.Text})
			}
		}
	}
	modules := meta.modules(s.assetsPrefix)
	begins, made := modules[spaStart]
	if !made {
		return fmt.Errorf("the bundler made nothing of %s", spaStart)
	}
	table, err := b.spaTable(s, modules, begins)
	if err != nil {
		return err
	}
	place := `<div data-shugo-spa style="display:contents"></div><script type="application/json" data-shugo-screens>` + table +
		`</script><script type="module" src="` + begins.url + `"></script>`
	out.bundles = append(out.bundles, spaBundle{place: place, inputs: meta.Inputs, start: begins})
	out.assets = append(out.assets, result.OutputFiles...)
	return nil
}

// spaStart is the module the document of an SPA starts.
const spaStart = "shugo:spa"

// routeOf returns the route of an SPA, by its place among the SPAs.
func (b *builder) routeOf(routes []skeleton.Route, i int) *skeleton.Route {
	return &routes[slices.IndexFunc(routes, func(r skeleton.Route) bool { return r.File == len(b.paths)+len(b.modules)+i })]
}

// spaStyles returns the style sheets of the document of every SPA, in the
// order they apply: those of the layouts above it, which the code of the
// pages has, and those that its files and the components they show import
// and write. A sheet of both applies once.
func (b *builder) spaStyles(routes []skeleton.Route, out *spaOutput, pages *bundled) []styleSet {
	var sets []styleSet
	for i, s := range b.spas {
		var above []string
		for _, layout := range b.routeOf(routes, i).Layouts {
			above = append(above, b.paths[layout])
		}
		inside := b.stylesIn(out.bundles[i].inputs, func(name string) (style, bool) {
			part := b.browserPartOf(name)
			if part == nil || part.code.CSS == "" {
				return style{}, false
			}
			return style{text: part.code.CSS, from: name}, true
		}, s.code...)
		seen := map[style]bool{}
		styles := slices.DeleteFunc(append(pages.stylesOf(above...), inside...), func(one style) bool {
			one.text = "" // a component has the same styles wherever it is shown
			again := seen[one]
			seen[one] = true
			return again
		})
		sets = append(sets, styleSet{styles: styles, assets: s.assetDir()})
	}
	return sets
}

// spaHeads makes what the heads of the documents of SPAs link: the style
// sheet of each, in place of that of the pages, and the code they start with.
// Search engines find nothing in such a document to show.
func (b *builder) spaHeads(routes []skeleton.Route, out *spaOutput, sheets []stylesheet) error {
	for i, built := range sheets {
		var preload strings.Builder
		for _, needed := range out.bundles[i].start.needs {
			fmt.Fprintf(&preload, `<link rel="modulepreload" href="%s">`, needed)
		}
		out.files = append(out.files, built.inputs...)
		out.sheets = append(out.sheets, built.assets...)
		link := ""
		if len(bytes.TrimSpace(built.sheet)) > 0 {
			name := b.spas[i].assetDir() + "/spa." + digest(built.sheet)[:10] + ".css"
			if err := writeHashedFile(b.project.Path(project.Output, Assets, filepath.FromSlash(name)), built.sheet); err != nil {
				return err
			}
			out.sheets = append(out.sheets, name)
			link = `<link rel="stylesheet" href="` + AssetsURL + name + `">`
		}
		b.routeOf(routes, i).Spa.Head = `<meta name="robots" content="noindex">` + link + preload.String()
	}
	return nil
}

// spaMeta is what the bundler tells of the bundles of SPAs.
type spaMeta struct {
	Inputs  metaInputs `json:"inputs"`
	Outputs map[string]struct {
		EntryPoint string `json:"entryPoint"`
		Imports    []struct {
			Path string `json:"path"`
			Kind string `json:"kind"`
		} `json:"imports"`
	} `json:"outputs"`
}

// spaCode is a module the bundler made of a file: its address, and those of
// the modules it imports, by any chain. A browser told of them asks for all
// at once; left to itself it learns of each when the one before it has come.
type spaCode struct {
	url   string
	needs []string
}

// modules returns what the bundler made, by the files it made it of.
func (m *spaMeta) modules(prefix string) map[string]spaCode {
	out := map[string]spaCode{}
	for file, output := range m.Outputs {
		if output.EntryPoint == "" {
			continue
		}
		code := spaCode{url: prefix + path.Base(file)}
		seen := map[string]bool{file: true}
		var visit func(file string)
		visit = func(file string) {
			for _, imported := range m.Outputs[file].Imports {
				if _, made := m.Outputs[imported.Path]; !made || imported.Kind != "import-statement" || seen[imported.Path] {
					continue
				}
				seen[imported.Path] = true
				code.needs = append(code.needs, prefix+path.Base(imported.Path))
				visit(imported.Path)
			}
		}
		visit(file)
		slices.Sort(code.needs)
		out[strings.TrimPrefix(output.EntryPoint, "shugo:")] = code // the namespace of the modules of the framework
	}
	return out
}

// spaTable writes the table of the screens of an SPA, as state.svelte.js
// reads it, in JSON that stands in HTML. begins is the module the document
// starts: what it needs is there when a screen is shown.
func (b *builder) spaTable(s *spa, modules map[string]spaCode, begins spaCode) (string, error) {
	type one struct {
		Route    string             `json:"route"`
		Segments []skeleton.Segment `json:"segments"`
		Code     []int              `json:"code"`
	}
	table := struct {
		Base    string   `json:"base"`
		Code    [][3]any `json:"code"`
		Screens []one    `json:"screens"`
		Missing []int    `json:"missing"`
		Leave   []string `json:"leave"`
	}{Base: s.base.Pattern(), Missing: s.missing, Leave: []string{}}
	for _, file := range s.code {
		code, made := modules[file]
		if !made {
			return "", fmt.Errorf("the bundler made nothing of %s", file)
		}
		needs := []string{}
		for _, needed := range code.needs {
			if !slices.Contains(begins.needs, needed) {
				needs = append(needs, needed)
			}
		}
		table.Code = append(table.Code, [3]any{code.url, parametersOf(strings.TrimPrefix(file, s.Path)), needs})
	}
	for _, screen := range s.screens {
		segments, _ := segmentsOf(screen.Route)
		table.Screens = append(table.Screens, one{screen.Pattern(), segments, screen.code})
	}
	// What the server answers first at an address that fits a screen.
	site := skeleton.Site{Routes: []skeleton.Route{s.skeleton()}}
	for _, address := range slices.Concat(slices.Collect(maps.Keys(b.project.Config.Redirects)), b.beside) {
		if _, fits, _ := site.Spa((&url.URL{Path: address}).EscapedPath()); fits && address != s.base.Pattern() {
			table.Leave = append(table.Leave, address)
		}
	}
	slices.Sort(table.Leave)
	data, err := json.Marshal(table) // which escapes <, > and &
	return string(data), err
}

// parametersOf names the parameters in the path of a file.
func parametersOf(file string) []string {
	names := []string{}
	for _, m := range parameterName.FindAllStringSubmatch(file, -1) {
		names = append(names, m[1])
	}
	return names
}

var parameterName = regexp.MustCompile(`\[(?:\.\.\.)?(\w+)\]`)

// spaModule is the module of the page that is the document of an SPA: what
// the server renders of it is the place for the SPA.
func spaModule(id int, place string) string {
	return fmt.Sprintf(`import { component } from "shugo:runtime";
export default component(%d, ($$renderer) => $$renderer.push(%s));
`, id, quote(place))
}

// spaPlugin has Svelte compile the graph of the SPAs for the browser.
// compiled are the files of packages that Svelte compiles which the build
// takes in, see lazily.
func (b *builder) spaPlugin(compiled map[string]bool) api.Plugin {
	return api.Plugin{Name: "shugo-spa", Setup: func(build api.PluginBuild) {
		rejectOldTemplates(build)
		build.OnResolve(api.OnResolveOptions{Filter: `(^|/)\+layout\.svelte$`, Namespace: "file"}, func(args api.OnResolveArgs) (api.OnResolveResult, error) {
			if args.Kind == api.ResolveEntryPoint {
				return api.OnResolveResult{}, nil
			}
			return api.OnResolveResult{}, fmt.Errorf("%s is a layout, which wraps the screens of its folder by itself, and no file imports it: markup that screens share goes into a component", args.Path)
		})
		b.sveltePackage.Runtime(build, true)
		build.OnResolve(api.OnResolveOptions{Filter: `^shugo(:|$)`}, func(args api.OnResolveArgs) (api.OnResolveResult, error) {
			name := args.Path
			if name == "shugo" {
				name = "shugo:spa-page"
			} else if args.Namespace == "file" && args.Kind != api.ResolveEntryPoint {
				return api.OnResolveResult{}, fmt.Errorf(`there is no module %s: an SPA imports page from "shugo"`, args.Path)
			}
			return api.OnResolveResult{Path: name, Namespace: "shugo"}, nil
		})
		build.OnLoad(api.OnLoadOptions{Filter: `.*`, Namespace: "shugo"}, func(args api.OnLoadArgs) (api.OnLoadResult, error) {
			return b.loaded.once(args.Path, func() (api.OnLoadResult, error) {
				module, known := jsrt.SpaModules[args.Path]
				if !known {
					return api.OnLoadResult{}, fmt.Errorf("there is no module %s", args.Path)
				}
				contents := module.Source
				if svelteFile.MatchString(module.File) {
					code, err := b.compileBrowser("shugo/"+module.File, contents, !strings.HasSuffix(module.File, project.TemplateExtension), false)
					if err != nil {
						return api.OnLoadResult{}, fmt.Errorf("%s: %w", module.File, err)
					}
					contents = code.Code
				}
				return api.OnLoadResult{Contents: &contents, Loader: api.LoaderJS, ResolveDir: b.project.Root}, nil
			})
		})
		b.checkPackages(build)
		leaveOut(build)
		build.OnLoad(api.OnLoadOptions{Filter: `\.svelte(\.js|\.ts)?$`, Namespace: "file"}, func(args api.OnLoadArgs) (api.OnLoadResult, error) {
			if stand, ok := later(args.Path, compiled); ok {
				return stand, nil
			}
			return b.browserLoad(args.Path)
		})
		// Style sheets do not go into JavaScript: see spaSheet.
		build.OnLoad(api.OnLoadOptions{Filter: `\.css$`, Namespace: "file"}, func(args api.OnLoadArgs) (api.OnLoadResult, error) {
			empty := ""
			return api.OnLoadResult{Contents: &empty, Loader: api.LoaderJS}, nil
		})
	}}
}

// browserParts are the files of the graphs of SPAs that Svelte has compiled,
// by their paths from the root of the project, each once for all the builds
// of lazily.
type browserParts struct {
	parts sync.Map // string → *browserPart
}

type browserPart struct {
	done  sync.Once
	code  *svelte.BrowserCode
	types *sourcemap.Map // of a .svelte.ts file, whose types were taken away
	err   error
}

// browserPartOf returns a file Svelte has compiled for an SPA, by its path
// from the root of the project, or nil.
func (b *builder) browserPartOf(name string) *browserPart {
	found, ok := b.browser.parts.Load(name)
	if !ok {
		return nil
	}
	if part := found.(*browserPart); part.code != nil {
		return part
	}
	return nil
}

func (b *builder) browserLoad(file string) (api.OnLoadResult, error) {
	rel := b.relative(file)
	if id, known := b.ids[rel]; known && b.units[id].role != component {
		return api.OnLoadResult{}, fmt.Errorf("an SPA cannot show the page or layout %s: what both show goes into a component of src/components/", rel)
	}
	found, _ := b.browser.parts.LoadOrStore(rel, &browserPart{})
	part := found.(*browserPart)
	part.done.Do(func() { part.compile(b, file, rel) })
	var mistakes svelte.Mistakes
	if errors.As(part.err, &mistakes) {
		return api.OnLoadResult{Errors: messagesOf(rel, mistakes, part.types)}, nil
	}
	if part.err != nil {
		return api.OnLoadResult{}, part.err
	}
	return api.OnLoadResult{Contents: &part.code.Code, Loader: api.LoaderJS, ResolveDir: filepath.Dir(file)}, nil
}

// compile has Svelte compile a file for the browser.
func (part *browserPart) compile(b *builder, file, rel string) {
	var source string
	if source, part.types, part.err = withoutTypes(file); part.err != nil {
		return
	}
	pkg, _ := project.PackageOf(file)
	part.code, part.err = b.compileBrowser(rel, source, !strings.HasSuffix(file, project.TemplateExtension), pkg != "")
	if part.err != nil {
		part.code = nil
	}
}

func (b *builder) compileBrowser(rel, source string, module, library bool) (*svelte.BrowserCode, error) {
	compilers, err := b.compilers()
	if err != nil {
		return nil, err
	}
	return compilers.CompileBrowser(rel, source, module, library)
}

// checkScreens tells of the mistakes in the files of SPAs that only their
// names make mistakes.
func (b *builder) checkScreens() error {
	var errs Errors
	for _, s := range b.spas {
		for _, file := range s.code {
			part := b.browserPartOf(file)
			if part == nil {
				continue
			}
			if path.Base(file) == route.Layout && !part.code.Renders {
				errs = append(errs, &Error{Path: file, Line: 1, Column: 1, Message: "a layout shows the screen inside itself: put {@render children()} where the screen goes, with let { children } = $props()"})
			}
			if at := part.code.Paths; at != nil {
				errs = append(errs, &Error{Path: file, Line: at.Line, Column: at.Column, Message: "an SPA lists no addresses ahead: a screen opens at every address that fits the name of its file, and reads page.params; take getStaticPaths away"})
			}
		}
	}
	if len(errs) > 0 {
		return errs
	}
	return nil
}

// diagnoseSpas turns messages of the bundler about the files of SPAs into
// errors in them. A place in the code Svelte compiled becomes the place in
// the file that the code was compiled from; a mistake Svelte found has its
// place already, and its file no code.
func (b *builder) diagnoseSpas(messages []api.Message) Errors {
	var errs Errors
	for _, message := range messages {
		if message.Location == nil {
			errs = append(errs, &Error{Message: message.Text})
			continue
		}
		at := message.Location
		name := b.relative(at.File)
		text := b.explained(message.Text)
		if m := missingExport.FindStringSubmatch(message.Text); m != nil && m[1] == "shugo:shugo:spa-page" {
			text = noServer(m[2])
		}
		line, column := at.Line, at.Column+1
		if part := b.browserPartOf(name); part != nil {
			line, column = 1, 1
			if smap, err := sourcemap.Parse([]byte(part.code.Map)); err == nil {
				if part.types != nil {
					smap = smap.Through(part.types)
				}
				if _, sourceLine, sourceColumn, found := smap.Find(at.Line-1, at.Column); found {
					line, column = sourceLine+1, sourceColumn+1
				}
			}
		}
		errs = append(errs, &Error{Path: name, Line: line, Column: column, Message: text})
	}
	return errs
}

// noServer tells why a file an SPA uses cannot take a name from the module
// shugo.
func noServer(name string) string {
	return fmt.Sprintf(`%s of "shugo" is not in the browser, where an SPA lives, and only page is: take the data from an API with fetch`, name)
}
