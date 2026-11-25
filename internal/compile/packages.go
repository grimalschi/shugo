package compile

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/Masterminds/semver/v3"
	"github.com/evanw/esbuild/pkg/api"

	"github.com/grimalschi/shugo/internal/project"
	"github.com/grimalschi/shugo/internal/svelte"
)

// The packages of npm that the code of the site imports are installed by
// the package manager of the project into node_modules and bundled with
// that code: Svelte in them is the one the package shugo brings, as in the
// code of the site, and every file of theirs that goes into the bundle is a source
// of the build. The components of Svelte they give are compiled by that
// Svelte, those the code uses alone: see lazily.

// bareImport finds an import of a package: a name, not a path, and not a
// module of the runtime such as node:fs.
const bareImport = `^(@[^/:]+/)?[^./@:][^:]*$`

// checkPackages has the bundler tell of the imports of packages that the
// build cannot take.
func (b *builder) checkPackages(build api.PluginBuild) {
	build.OnResolve(api.OnResolveOptions{Filter: bareImport, Namespace: "file"}, func(args api.OnResolveArgs) (api.OnResolveResult, error) {
		return api.OnResolveResult{}, b.checkPackage(build, args)
	})
}

// checkPackage tells of an import of a package that is not installed, of
// one that needs another version of Svelte than Shugo is made for, and of
// a module of SvelteKit. nil lets the bundler resolve the import as it does.
func (b *builder) checkPackage(build api.PluginBuild, args api.OnResolveArgs) error {
	if _, again := args.PluginData.(svelte.Resolving); again {
		return nil
	}
	if err := sveltekit(args); err != nil {
		return err
	}
	name := packageName(args.Path)
	found := build.Resolve(args.Path, api.ResolveOptions{
		Importer: args.Importer, ResolveDir: args.ResolveDir, Kind: args.Kind,
		Namespace: args.Namespace, PluginData: svelte.Resolving{},
	})
	if len(found.Errors) > 0 {
		folder := svelte.Installed(args.ResolveDir, name)
		if folder == "" {
			return fmt.Errorf("%s is not installed: %s", name, b.install(name))
		}
		// The bundler tells what it does not find in the package, unless
		// the build could not take the package anyway.
		return b.packages.of(folder).problem(name)
	}
	if found.External || found.Namespace != "file" {
		return nil // a module of the runtime, such as fs
	}
	_, folder := project.PackageOf(found.Path)
	if folder == "" {
		return nil // a package linked from outside node_modules
	}
	return b.packages.of(folder).problem(name)
}

// sveltekit tells of an import of what SvelteKit gives, $app/…, $env/…,
// $service-worker or $lib/…, which a package made for SvelteKit takes and a
// project used to SvelteKit writes: Shugo is not SvelteKit. nil for another
// import.
func sveltekit(args api.OnResolveArgs) error {
	first, _, _ := strings.Cut(args.Path, "/")
	switch first {
	case "$app", "$env", "$service-worker", "$lib":
	default:
		return nil
	}
	if name, _ := project.PackageOf(args.Importer); name != "" {
		return fmt.Errorf("%s is a module of SvelteKit, and Shugo is not SvelteKit: the package %s is made for SvelteKit, take one made for Svelte alone", args.Path, name)
	}
	if first == "$lib" {
		return fmt.Errorf("%s is how SvelteKit names src/lib/, and Shugo names it @/lib: import from %q", args.Path, "@/lib"+strings.TrimPrefix(args.Path, "$lib"))
	}
	told := fmt.Sprintf("%s is a module of SvelteKit, and Shugo is not SvelteKit", args.Path)
	switch args.Path {
	case "$app/state", "$app/stores":
		told += `: page comes from the module shugo, import { page } from "shugo"`
	case "$app/navigation":
		told += `: the browser goes to an address by itself, location.assign("/admin/products"), and takes another query without it, history.replaceState(null, "", "?page=2"); an SPA follows both`
	}
	return errors.New(told)
}

// packageName returns the package an import names: "date-fns" of
// "date-fns/format", "@scope/ui" of "@scope/ui/button".
func packageName(specifier string) string {
	parts := strings.SplitN(specifier, "/", 3)
	if strings.HasPrefix(parts[0], "@") && len(parts) > 1 {
		return parts[0] + "/" + parts[1]
	}
	return parts[0]
}

// install tells how the package manager of the project adds a package: the
// one whose lock file the project has, or else the one that comes with the
// runtime that computes the pages.
func (b *builder) install(name string) string {
	for _, manager := range []struct{ lock, add string }{
		{"bun.lock", "bun add"},
		{"bun.lockb", "bun add"},
		{"package-lock.json", "npm install"},
		{"pnpm-lock.yaml", "pnpm add"},
		{"yarn.lock", "yarn add"},
	} {
		if _, err := os.Stat(b.project.Path(manager.lock)); err == nil {
			return manager.add + " " + name
		}
	}
	if filepath.Base(b.project.Runtime()) == "node" {
		return "npm install " + name
	}
	return "bun add " + name
}

// npmPackages is what the build has read of the packages the code imports,
// by their folders. The bundler resolves imports from many goroutines.
type npmPackages struct {
	mu    sync.Mutex
	known map[string]*npmPackage
}

// npmPackage is what the build needs to know of a package of npm, from its
// package.json.
type npmPackage struct {
	svelte string // the versions of Svelte it needs, when Shugo's is not among them
}

func (p *npmPackages) of(folder string) *npmPackage {
	p.mu.Lock()
	defer p.mu.Unlock()
	if pkg, read := p.known[folder]; read {
		return pkg
	}
	if p.known == nil {
		p.known = map[string]*npmPackage{}
	}
	pkg := readPackage(folder)
	p.known[folder] = pkg
	return pkg
}

// problem tells why the build cannot take a package, or nil.
func (pkg *npmPackage) problem(name string) error {
	if pkg.svelte != "" {
		return fmt.Errorf("%s needs Svelte %s, and Shugo is made for Svelte %s: take a version of %s made for Svelte %s", name, pkg.svelte, svelte.Version, name, strings.SplitN(svelte.Version, ".", 2)[0])
	}
	return nil
}

// readPackage reads what the build needs to know of a package: the
// versions of Svelte it needs, those it names among its peer dependencies or
// its dependencies; a range that is not one of npm, such as workspace:*,
// says nothing.
func readPackage(folder string) *npmPackage {
	pkg := &npmPackage{}
	data, err := os.ReadFile(filepath.Join(folder, "package.json"))
	if err != nil {
		return pkg
	}
	var manifest struct {
		Dependencies     map[string]string `json:"dependencies"`
		PeerDependencies map[string]string `json:"peerDependencies"`
	}
	if json.Unmarshal(data, &manifest) != nil {
		return pkg
	}
	ours := semver.MustParse(svelte.Version)
	for _, needs := range []string{manifest.PeerDependencies["svelte"], manifest.Dependencies["svelte"]} {
		if versions, err := semver.NewConstraint(needs); err == nil && !versions.Check(ours) {
			pkg.svelte = needs
		}
	}
	return pkg
}

// noLoader finds the message of the bundler about a file that is not code:
// what a package brings that cannot go into the bundle, such as native
// code, x.node, or WebAssembly.
var noLoader = regexp.MustCompile(`^No loader is configured for "[^"]+" files: (\S+)`)

// notCode explains a file of a package that the bundler cannot take in.
// Nothing when the message is of another kind.
func notCode(text string) string {
	m := noLoader.FindStringSubmatch(text)
	if m == nil {
		return ""
	}
	name, _ := project.PackageOf(m[1])
	if name == "" {
		return ""
	}
	return fmt.Sprintf("%s: the package %s brings a file that is not JavaScript, and the packages of the site are bundled with its code, where such a file cannot go: take a package written in JavaScript alone", text, name)
}

// svelteFile finds a file that Svelte compiles: a component, or a module
// with runes.
var svelteFile = regexp.MustCompile(`\.svelte(\.js|\.ts)?$`)

// lazily runs a build until it needs no more of what packages give to be
// compiled by Svelte. A package of components often has a module that
// names them all, as @lucide/svelte names its 2,000 icons: the bundler
// loads every file such a module names, and drops what the code does not
// use only once all are loaded, and a component would be compiled as it is
// loaded. So a file of a package that Svelte compiles is first loaded as a
// module that only takes all from an external one, see later; a build that
// keeps an import of that external module uses the file, and the next
// build compiles it. The last build keeps none, and what it made is what
// compiling them all would make. The builds after the first take again
// what the bundler read and parsed of the files that did not change.
// compiled are the files of packages that are compiled, by their absolute
// paths, as the plugins of the build see them: lazily adds to them between
// builds, and returns the last build.
func lazily(options api.BuildOptions, compiled map[string]bool) api.BuildResult {
	ctx, failed := api.Context(options)
	if failed != nil {
		return api.BuildResult{Errors: failed.Errors}
	}
	defer ctx.Dispose()
	for {
		result := ctx.Rebuild()
		if len(result.Errors) > 0 {
			return result
		}
		more := false
		for _, path := range keptOut(result.Metafile) {
			if !compiled[path] {
				alongside(path, compiled)
				more = true
			}
		}
		if !more {
			return result
		}
	}
}

// alongside adds a file of a package to those a build compiles, and with it
// the files of its package that Svelte compiles which it imports by a
// relative path, and so on: a component mostly shows those of its own
// package, and they are compiled in the same build, not one build later.
func alongside(path string, compiled map[string]bool) {
	compiled[path] = true
	source, err := os.ReadFile(path)
	if err != nil {
		return
	}
	for _, m := range relativeImport.FindAllSubmatch(source, -1) {
		next := filepath.Join(filepath.Dir(path), filepath.FromSlash(string(m[1])))
		if name, _ := project.PackageOf(next); name == "" || compiled[next] {
			continue
		}
		if info, err := os.Stat(next); err == nil && info.Mode().IsRegular() {
			alongside(next, compiled)
		}
	}
}

// relativeImport finds an import of a file that Svelte compiles by a
// relative path: import Icon from "../Icon.svelte".
var relativeImport = regexp.MustCompile(`(?:\bimport|\bfrom)\s*["'](\.\.?/[^"'\n]+\.svelte(?:\.js|\.ts)?)["']`)

// laterPrefix names the external module that stands for a file of a
// package until a build compiles it.
const laterPrefix = "shugo-later:"

// later returns what the bundler loads for a file of a package that Svelte
// compiles and no build has been seen to use yet: a module that takes all
// from an external one, which keptOut finds in what a build keeps. The
// bundler drops it where it would drop the file compiled, for its package
// tells the bundler of side effects by its path. ok is false for a file of
// the project, or of a package that is compiled.
func later(path string, compiled map[string]bool) (result api.OnLoadResult, ok bool) {
	if name, _ := project.PackageOf(path); name == "" || compiled[path] {
		return api.OnLoadResult{}, false
	}
	external := quote(laterPrefix + path)
	contents := "export * from " + external + ";\nexport { default } from " + external + ";\n"
	return api.OnLoadResult{Contents: &contents, Loader: api.LoaderJS}, true
}

// leftOut tells whether a file of a build, by its path from the root of the
// project, is a file of a package that the build left out: later stood for
// it.
func (b *builder) leftOut(name string, compiled map[string]bool) bool {
	if !svelteFile.MatchString(name) {
		return false
	}
	path := b.project.Path(filepath.FromSlash(name))
	_, ok := later(path, compiled)
	return ok
}

// leaveOut has the bundler take the module later names as an external one.
func leaveOut(build api.PluginBuild) {
	build.OnResolve(api.OnResolveOptions{Filter: "^" + laterPrefix}, func(args api.OnResolveArgs) (api.OnResolveResult, error) {
		return api.OnResolveResult{Path: strings.TrimPrefix(args.Path, laterPrefix), External: true}, nil
	})
}

// keptOut returns the files of packages that a build left out and still
// imports: the code uses them.
func keptOut(metafile string) []string {
	var meta struct {
		Outputs map[string]struct {
			Imports []struct {
				Path     string `json:"path"`
				External bool   `json:"external"`
			} `json:"imports"`
		} `json:"outputs"`
	}
	if json.Unmarshal([]byte(metafile), &meta) != nil {
		return nil
	}
	var out []string
	for _, file := range meta.Outputs {
		for _, imported := range file.Imports {
			if name, _ := project.PackageOf(imported.Path); imported.External && name != "" && filepath.IsAbs(imported.Path) && svelteFile.MatchString(imported.Path) {
				out = append(out, imported.Path)
			}
		}
	}
	return out
}
