package compile

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/evanw/esbuild/pkg/api"

	"github.com/grimalschi/shugo/internal/project"
	"github.com/grimalschi/shugo/internal/skeleton"
)

// metaInputs are the modules of a bundle by their names, each with what it
// imports, as the bundler tells of them.
type metaInputs map[string]struct {
	Imports []struct {
		Path string `json:"path"`
	} `json:"imports"`
}

// walk visits modules and all they import, by any chain, each once and after
// what it imports.
func (inputs metaInputs) walk(visit func(name string), modules ...string) {
	seen := map[string]bool{}
	var walk func(name string)
	walk = func(name string) {
		if seen[name] {
			return
		}
		seen[name] = true
		for _, imported := range inputs[name].Imports {
			walk(imported.Path)
		}
		visit(name)
	}
	for _, name := range modules {
		walk(name)
	}
}

// stylesIn returns the style sheets of modules and all they import, in the
// order they apply: a module's own after those of the modules it imports. own
// gives those of a module that is no .css file.
func (b *builder) stylesIn(inputs metaInputs, own func(name string) (style, bool), modules ...string) []style {
	var found []style
	inputs.walk(func(name string) {
		if strings.HasSuffix(name, ".css") {
			found = append(found, style{path: b.project.Path(filepath.FromSlash(name))})
		} else if one, has := own(name); has {
			found = append(found, one)
		}
	}, modules...)
	return found
}

// findShown finds the components that pages show, when a component takes an
// island and there are SPAs. In a component that SPAs alone show an island is
// a component like any other: no page has it, and its tag takes what any tag
// does. It is asked before anything is bundled, and reads the imports of the
// files of the project alone.
func (b *builder) findShown(routes []skeleton.Route) error {
	taken := false
	for _, u := range b.units {
		taken = taken || (u.role == component && (len(u.Facts.Islands) > 0 || len(u.IslandErrors) > 0))
	}
	if len(b.spas) == 0 || !taken {
		return nil
	}
	entryFiles := routed(routes)
	var entry strings.Builder
	for id, path := range slices.Concat(b.paths, b.modules) {
		if entryFiles[id] {
			fmt.Fprintf(&entry, "import %s;\n", quote("./"+path))
		}
	}
	nothing := ""
	plugin := api.Plugin{Name: "shugo-shown", Setup: func(build api.PluginBuild) {
		for _, filter := range []string{`^shugo(:|$)`, bareImport} {
			build.OnResolve(api.OnResolveOptions{Filter: filter}, func(args api.OnResolveArgs) (api.OnResolveResult, error) {
				return api.OnResolveResult{Path: args.Path, External: true}, nil
			})
		}
		build.OnLoad(api.OnLoadOptions{Filter: `.*`, Namespace: "file"}, func(args api.OnLoadArgs) (api.OnLoadResult, error) {
			rel := b.relative(args.Path)
			if id, known := b.ids[rel]; known {
				return api.OnLoadResult{Contents: &b.units[id].Code, Loader: api.LoaderJS, ResolveDir: filepath.Dir(args.Path)}, nil
			}
			if project.IsModule(rel) || svelteFile.MatchString(rel) && !strings.HasSuffix(rel, project.TemplateExtension) {
				return api.OnLoadResult{}, nil
			}
			return api.OnLoadResult{Contents: &nothing, Loader: api.LoaderJS}, nil
		})
	}}
	result := api.Build(api.BuildOptions{
		Stdin:         &api.StdinOptions{Contents: entry.String(), ResolveDir: b.project.Root, Loader: api.LoaderJS},
		Bundle:        true,
		Format:        api.FormatESModule,
		Platform:      api.PlatformNode,
		Alias:         map[string]string{"@": b.project.Path(project.Source)},
		Plugins:       []api.Plugin{plugin},
		AbsWorkingDir: b.project.Root,
		Outfile:       "shown.js",
		Metafile:      true,
		Write:         false,
		LogLevel:      api.LogLevelSilent,
	})
	if len(result.Errors) > 0 {
		return nil // the bundle of the pages tells of them
	}
	var meta struct{ Inputs metaInputs }
	if err := json.Unmarshal([]byte(result.Metafile), &meta); err != nil {
		return err
	}
	b.shown = map[string]bool{}
	for name := range meta.Inputs {
		b.shown[name] = true
	}
	var errs Errors
	for _, u := range b.units {
		if b.shown[u.path] {
			errs = append(errs, mistakes(u.path, u.IslandErrors)...)
		}
	}
	if len(errs) > 0 {
		return errs
	}
	return nil
}

// pagesShow tells whether a component is shown by a page, as far as it
// matters: see findShown.
func (b *builder) pagesShow(path string) bool {
	return b.shown == nil || b.shown[path]
}

// routed tells which files are those of routes or of layouts around them, by
// their numbers.
func routed(routes []skeleton.Route) map[int]bool {
	out := map[int]bool{}
	for _, r := range routes {
		out[r.File] = true
		for _, layout := range r.Layouts {
			out[layout] = true
		}
	}
	return out
}

// checkUnseen tells of the mistakes in what components import that no page,
// island or SPA shows yet: they are in no bundle, and a mistake is told of
// where it is made, not where the component is first shown. It returns the
// files it looked at.
func (b *builder) checkUnseen(pages *bundled, islands *islandOutput, spas *spaOutput) ([]string, error) {
	seen := map[string]bool{}
	for _, file := range pages.files {
		seen[file] = true
	}
	if islands != nil {
		for _, file := range islands.files {
			seen[file] = true
		}
	}
	if spas != nil {
		for _, file := range spas.files {
			seen[file] = true
		}
	}
	var entry strings.Builder
	var errs Errors
	for id, path := range b.paths {
		if b.units[id].role == component && !seen[path] {
			fmt.Fprintf(&entry, "import %s;\n", quote("./"+path))
			errs = append(errs, mistakes(path, b.units[id].IslandErrors)...)
		}
	}
	if len(errs) > 0 {
		return nil, errs
	}
	if entry.Len() == 0 {
		return nil, nil
	}
	compiled := map[string]bool{} // see lazily
	result := lazily(b.serverOptions(entry.String(), &islandOutput{any: true}, nil, compiled), compiled)
	if len(result.Errors) > 0 {
		return nil, b.diagnoseAll(result.Errors)
	}
	var meta struct{ Inputs metaInputs }
	if err := json.Unmarshal([]byte(result.Metafile), &meta); err != nil {
		return nil, err
	}
	return b.filesIn(meta.Inputs, compiled), nil
}

// filesIn returns the files of the project and of its packages among the
// modules of a bundle: the modules of the framework are no files, the
// component Svelte compiled from a template is the template, and a file of a
// package that later stood for was not taken in.
func (b *builder) filesIn(inputs metaInputs, compiled map[string]bool) []string {
	var out []string
	for name := range inputs {
		if !strings.Contains(name, ":") && !strings.HasSuffix(name, compiledSuffix) && !b.leftOut(name, compiled) {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}
