// Package project finds the files of a Shugo project and reads its settings.
package project

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// The folders and files every project has by the same names.
const (
	Settings = "shugo.json"        // the settings of the project
	Source   = "src"               // the code of the site: pages, components, modules, styles
	Pages    = "src/pages"         // the pages and their layouts
	Document = "src/document.html" // the document every page stands in
	Public   = "public"            // files that go to the site as they are
	Tables   = "data"              // the tables of the data database, *.table.ts, with their code and files, beside the site
	Output   = "_build"            // what the framework writes for the site that is built, served and exported
	Dev      = "_dev"              // what development mode writes: a site of its own, beside the one that is built
	// DataFile is the data database of a project with tables, in the folder
	// Shugo writes into, unless shugo.json names another: Shugo's own, as
	// the store is.
	DataFile = "data.db"
)

// What the files of a project end with.
const (
	TemplateExtension = ".svelte"        // a page, a layout or a component
	IslandSuffix      = ".island.svelte" // a component that also runs in the browser
	SpaSuffix         = ".spa"           // of a folder among the pages, or of a page before .svelte: an SPA
	TableSuffix       = ".table"         // before .ts or .js: a table of data/
	legacyExtension   = ".shugo"         // what templates ended with before 22 November 2026
)

// IsIsland reports whether a source file declares a Svelte island.
func IsIsland(path string) bool {
	return strings.HasSuffix(path, IslandSuffix)
}

// SpaOf returns the SPA a file among the pages is a part of, by their paths
// from the root of the project: the folder named x.spa it lies in, or the
// file itself when it is a page named x.spa.svelte. Nothing for any other
// file.
func SpaOf(path string) string {
	rel, inPages := strings.CutPrefix(path, Pages+"/")
	if !inPages {
		return ""
	}
	at := Pages
	for {
		name, rest, deeper := strings.Cut(rel, "/")
		at += "/" + name
		switch {
		case deeper && strings.HasSuffix(name, SpaSuffix):
			return at
		case !deeper && strings.HasSuffix(name, SpaSuffix+TemplateExtension):
			return at
		case !deeper:
			return ""
		}
		rel = rest
	}
}

// IsModule tells whether a file is a module of code: among the pages, a
// module gives a file of the site that is not HTML. Declarations of types
// and modules with runes, .svelte.ts and .svelte.js, are code to import.
func IsModule(path string) bool {
	for _, code := range []string{".d.ts", ".svelte.ts", ".svelte.js"} {
		if strings.HasSuffix(path, code) {
			return false
		}
	}
	return strings.HasSuffix(path, ".ts") || strings.HasSuffix(path, ".js")
}

// PackageOf tells which package of npm a file belongs to, by its path
// under the last node_modules in it: the name of the package, "date-fns" or
// "@scope/name", and the folder of the package. Nothing for a file of the
// project itself.
func PackageOf(path string) (name, folder string) {
	path = filepath.ToSlash(path)
	at := strings.LastIndex(path, "node_modules/")
	if at < 0 || (at > 0 && path[at-1] != '/') {
		return "", ""
	}
	rest := path[at+len("node_modules/"):]
	parts := strings.SplitN(rest, "/", 3)
	name = parts[0]
	if strings.HasPrefix(name, "@") {
		if len(parts) < 2 {
			return "", ""
		}
		name += "/" + parts[1]
	}
	if name == "" || name == "." || name == ".." {
		return "", ""
	}
	return name, path[:at+len("node_modules/")+len(name)]
}

// Config is what shugo.json holds. Every field may be left out.
type Config struct {
	// Site is the address the site is published at: "https://example.com".
	Site string `json:"site"`
	// Runtime runs the JavaScript of the project: "bun" or "node".
	Runtime string `json:"runtime"`
	// Redirects sends one path to another: {"/old": "/new"}.
	Redirects map[string]string `json:"redirects"`
	// Database is the SQLite database the pages read through query from
	// shugo when the project names an external database such as "site.db". A
	// project with tables in data/ needs none: Shugo keeps it in _build/,
	// and development mode a copy of its own in _dev/. An update computes
	// only what a change in it reaches.
	Database string `json:"database"`
	// Data is what Database was called before 23 November 2026.
	Data string `json:"data"`
}

// Project is a folder with a site in it.
type Project struct {
	Root   string // an absolute path
	Config Config
	// Space is the folder of the project that Shugo writes into: Output,
	// where the site is built for serve and export, unless it is Dev, where
	// development mode keeps a site of its own with its own copy of the
	// data. The two never touch each other's files.
	Space string
}

// Open reads the settings of the project in dir.
func Open(dir string) (*Project, error) {
	root, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if info, err := os.Stat(filepath.Join(root, filepath.FromSlash(Pages))); err != nil || !info.IsDir() {
		return nil, fmt.Errorf("%s is not a Shugo project: it has no %s folder", root, Pages)
	}
	p := &Project{Root: root}
	data, err := os.ReadFile(filepath.Join(root, Settings))
	if errors.Is(err, fs.ErrNotExist) {
		return p, nil
	} else if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&p.Config); err != nil {
		return nil, fmt.Errorf("%s: %w", Settings, err)
	}
	if p.Config.Data != "" {
		return nil, fmt.Errorf("%s: \"data\" is called \"database\" now: { \"database\": %q }. A project whose tables lie in %s/ needs neither: Shugo keeps their database in %s/%s", Settings, p.Config.Data, Tables, Output, DataFile)
	}
	return p, nil
}

// Shown is Open for showing the site of the project, which takes neither its
// settings nor its code.
func Shown(dir string) (*Project, error) {
	root, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	return &Project{Root: root}, nil
}

// Path returns the absolute path of a file of the project.
func (p *Project) Path(parts ...string) string {
	return filepath.Join(append([]string{p.Root}, parts...)...)
}

// Out returns the absolute path of a file of the folder Shugo writes into,
// Space: Output unless it says otherwise.
func (p *Project) Out(parts ...string) string {
	space := p.Space
	if space == "" {
		space = Output
	}
	return p.Path(append([]string{space}, parts...)...)
}

// Data returns the path of the data database of the project: the one
// shugo.json names, or Shugo's own for a project with tables in data/, in
// the folder Shugo writes into, or nothing if it has none.
func (p *Project) Data() string {
	if p.Config.Database != "" {
		return p.Path(filepath.FromSlash(p.Config.Database))
	}
	if p.HasTables() {
		return p.Out(DataFile)
	}
	return ""
}

// HasTables tells whether data/ holds a table, at any depth.
func (p *Project) HasTables() bool {
	found := false
	filepath.WalkDir(p.Path(Tables), func(path string, entry fs.DirEntry, err error) error {
		if err != nil || found {
			return filepath.SkipAll
		}
		if entry.IsDir() && path != p.Path(Tables) && (entry.Name() == "node_modules" || strings.HasPrefix(entry.Name(), ".")) {
			return filepath.SkipDir
		}
		found = !entry.IsDir() && TableName(entry.Name()) != ""
		return nil
	})
	return found
}

// TableName tells which table a file of data/ is, by its name: products for
// products.table.ts or products.table.js. Any other file is none: code the
// tables share, the files they read.
func TableName(file string) string {
	for _, extension := range []string{".ts", ".js"} {
		if name, ok := strings.CutSuffix(file, TableSuffix+extension); ok && !strings.HasPrefix(file, ".") {
			return name
		}
	}
	return ""
}

// Templates returns the sorted regular .svelte files in src/. Islands enter
// the compiler through imports, and the files of SPAs are code for the
// browser: see Spas. The paths are relative to the root and use "/". A
// template of the old extension .shugo is an error that says to rename it,
// and so is one named as an SPA that lies where none can be.
func (p *Project) Templates() ([]string, error) {
	return p.files(Source, func(rel string) (bool, error) {
		if base, legacy := strings.CutSuffix(rel, legacyExtension); legacy {
			return false, fmt.Errorf("%s: rename this template to %s and update its imports", rel, base+TemplateExtension)
		}
		if !strings.HasSuffix(rel, TemplateExtension) || IsIsland(rel) {
			return false, nil
		}
		if err := straySpa(rel); err != nil {
			return false, err
		}
		return SpaOf(rel) == "", nil
	})
}

// straySpa tells of a template named as an SPA, or in a folder named so,
// that does not lie among the pages: an SPA is a section of the site, and a
// component has no address.
func straySpa(rel string) error {
	if strings.HasPrefix(rel, Pages+"/") {
		return nil
	}
	parts := strings.Split(rel, "/")
	last := len(parts) - 1
	if name, ok := strings.CutSuffix(parts[last], SpaSuffix+TemplateExtension); ok {
		return fmt.Errorf("%s: an SPA is a page or a folder of %s/, which has an address; a component that runs in the browser is an island: name it %s%s", rel, Pages, name, IslandSuffix)
	}
	for i, part := range parts[:last] {
		if strings.HasSuffix(part, SpaSuffix) {
			return fmt.Errorf("%s: an SPA is a page or a folder of %s/, which has an address: move %s/ there", rel, Pages, strings.Join(parts[:i+1], "/"))
		}
	}
	return nil
}

// Spa is a section of the site, or a page of it, that lives in the browser
// alone.
type Spa struct {
	Path string // its folder, src/pages/admin.spa, or its file, src/pages/login.spa.svelte
	// Files are its .svelte files, sorted: its screens, their layouts, and
	// what lies beside them. Modules are the .ts and .js files there, code
	// for the browser.
	Files, Modules []string
}

// Spas returns the SPAs of the project, sorted by their paths.
func (p *Project) Spas() ([]Spa, error) {
	files, err := p.files(Pages, func(rel string) (bool, error) {
		return (IsModule(rel) || strings.HasSuffix(rel, TemplateExtension) && !IsIsland(rel)) && SpaOf(rel) != "", nil
	})
	if err != nil {
		return nil, err
	}
	var out []Spa
	at := map[string]int{}
	for _, file := range files {
		path := SpaOf(file)
		if _, known := at[path]; !known {
			at[path] = len(out)
			out = append(out, Spa{Path: path})
		}
		spa := &out[at[path]]
		if IsModule(file) {
			spa.Modules = append(spa.Modules, file)
		} else {
			spa.Files = append(spa.Files, file)
		}
	}
	return out, nil
}

// PageModules returns the modules of code among the pages, the .ts and .js
// files in src/pages/, as Templates returns its files: each gives files of
// the site that are not HTML. One whose name or folder starts with _ is
// code for others to import, and is not among them; and so is one in the
// folder of an SPA, code for the browser.
func (p *Project) PageModules() ([]string, error) {
	return p.files(Pages, func(rel string) (bool, error) {
		return IsModule(rel) && !strings.Contains(strings.TrimPrefix(rel, Pages), "/_") && SpaOf(rel) == "", nil
	})
}

// files returns the files in a folder of the project that keep takes, by
// their paths relative to the root, sorted.
func (p *Project) files(folder string, keep func(rel string) (bool, error)) ([]string, error) {
	var out []string
	top := p.Path(filepath.FromSlash(folder))
	err := filepath.WalkDir(top, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := entry.Name()
		if entry.IsDir() {
			// Not sources: installed packages and hidden folders.
			if path != top && (name == "node_modules" || strings.HasPrefix(name, ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(p.Root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		kept, err := keep(rel)
		if kept {
			out = append(out, rel)
		}
		return err
	})
	sort.Strings(out)
	return out, err
}

// Runtime returns the program that runs the JavaScript of the project: the
// one its settings name, or Bun if it is installed, or Node.
func (p *Project) Runtime() string {
	if p.Config.Runtime != "" {
		return p.Config.Runtime
	}
	if _, err := exec.LookPath("bun"); err == nil {
		return "bun"
	}
	return "node"
}
