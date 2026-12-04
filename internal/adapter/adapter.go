// Package adapter brings the data of a project's sources into its data
// database. Every file of data/, the folder beside src/, whose name ends
// with .table.ts is a table named after it: its all() gives all the rows of
// the table, and its since(moment), when it has one, the rows changed after
// the moment. Everything else in data/ is the tables' own: the code they
// share, the files they read. The tables run in Bun or Node, as the code of
// the pages does, but in a process of their own, where they may wait for
// the network. They never open the database: Go writes what they
// return, in one transaction, and the journal of the database tells the
// update that follows what has changed.
package adapter

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/evanw/esbuild/pkg/api"

	"github.com/grimalschi/shugo/internal/project"
)

// Folder holds the tables of a project, a file for each.
const Folder = project.Tables

//go:embed run.js
var runner string

// margin is how far before the latest change a table has given the next
// -since last reaches back. A row that comes again unchanged changes
// nothing, so the overlap costs only the reading; it keeps a change whose
// updated_at lags behind the clock of the source, or behind a transaction
// that committed late, from being missed.
const margin = time.Minute

// Table is a file of data/ whose name ends with .table.ts or .table.js.
type Table struct {
	Name string // the name of the table: the name of the file without .table.ts
	File string // the path of the file in data/, with /
}

var tableName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*$`)

// Tables lists the tables of a project, sorted by name: the files of data/,
// at any depth, whose names end with .table.ts or .table.js. Everything
// else there is the tables' own: the code they share, the files they read.
// A project without the folder has none.
func Tables(p *project.Project) ([]Table, error) {
	root := p.Path(filepath.FromSlash(Folder))
	if _, err := os.Stat(root); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	var tables []Table
	seen := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if path != root && (entry.Name() == "node_modules" || strings.HasPrefix(entry.Name(), ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		name := project.TableName(entry.Name())
		if name == "" {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		file := filepath.ToSlash(rel)
		if !tableName.MatchString(name) || strings.HasPrefix(name, "_shugo") {
			return fmt.Errorf("%s/%s: a table is named by its file, and %q cannot name one: use letters, digits and _, starting with a letter", Folder, file, name)
		}
		if other, twice := seen[name]; twice {
			return fmt.Errorf("%s/%s and %s/%s are both the table %s: a table has one file", Folder, other, Folder, file, name)
		}
		seen[name] = file
		tables = append(tables, Table{Name: name, File: file})
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.SortFunc(tables, func(a, b Table) int { return strings.Compare(a.Name, b.Name) })
	return tables, nil
}

// Options say what an update syncs.
type Options struct {
	// Since asks for changes: "last" gives every table the moment Shugo
	// remembers for it, and a moment — in ISO 8601, or seconds of Unix time —
	// is given to every table as it is. Without it every table gives all its
	// rows.
	Since string
	// Tables are the tables to sync; all of them when there are none.
	Tables []string
	// AllowRemoval lets all() remove most of a table.
	AllowRemoval bool
	// DropGone drops the tables whose files are gone even when Tables
	// chooses some, as development mode does after an edit of data/.
	DropGone bool
	// Log takes what the code of the tables prints.
	Log io.Writer
}

// Report tells what a sync did.
type Report struct {
	Tables []TableReport `json:"tables"`
	// Dropped are the tables whose files are gone, and that went with them.
	Dropped []string `json:"dropped,omitempty"`
	// Copied are the tables that came as they were from the data of the
	// built site, which their code gave: development mode takes them so
	// rather than call them.
	Copied []string `json:"copied,omitempty"`
	Time   float64  `json:"time"` // milliseconds
}

// TableReport tells what came of one table.
type TableReport struct {
	Name    string `json:"name"`
	Called  string `json:"called"` // "all()", or "since(…)" with the moment
	Rows    int    `json:"rows"`
	Deleted int    `json:"deleted"` // rows that came with deleted_at
	Added   int64  `json:"added"`
	Changed int64  `json:"changed"`
	Removed int64  `json:"removed"`
}

// ParseSince checks what -since says: "last", a moment in ISO 8601 or a
// number of seconds of Unix time. It returns the moment as ISO 8601, or
// "last".
func ParseSince(text string) (string, error) {
	if text == "last" {
		return text, nil
	}
	if seconds, err := strconv.ParseInt(text, 10, 64); err == nil {
		return time.Unix(seconds, 0).UTC().Format(time.RFC3339Nano), nil
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02"} {
		if at, err := time.Parse(layout, text); err == nil {
			return at.UTC().Format(time.RFC3339Nano), nil
		}
	}
	return "", fmt.Errorf("-since %s: say last, a moment such as 2026-11-23T12:00:00Z, or seconds of Unix time", text)
}

// Sync calls the tables of data/ and writes what they return into the
// data database of the project. It returns nothing for a project without
// data/.
func Sync(p *project.Project, options Options) (*Report, error) {
	started := time.Now()
	tables, err := Tables(p)
	if err != nil {
		return nil, err
	}
	if len(tables) == 0 {
		if options.Since != "" || len(options.Tables) > 0 {
			return nil, fmt.Errorf("-since and -table choose tables of %s/, and the project has none", Folder)
		}
		return nil, nil
	}
	database := p.Data()
	chosen := tables
	if len(options.Tables) > 0 {
		chosen = nil
		for _, name := range options.Tables {
			at := slices.IndexFunc(tables, func(t Table) bool { return t.Name == name })
			if at < 0 {
				var names []string
				for _, t := range tables {
					names = append(names, t.Name)
				}
				return nil, fmt.Errorf("-table %s: there is no table %s, no %s%s.ts in %s/; the tables are %s", name, name, name, project.TableSuffix, Folder, strings.Join(names, ", "))
			}
			if !slices.Contains(chosen, tables[at]) {
				chosen = append(chosen, tables[at])
			}
		}
	}
	since := map[string]string{}
	switch options.Since {
	case "":
	case "last":
		marks, err := remembered(database)
		if err != nil {
			return nil, err
		}
		for name, mark := range marks {
			at, err := time.Parse(time.RFC3339Nano, mark)
			if err != nil {
				continue // nothing to go by: the table gives all its rows
			}
			since[name] = at.Add(-margin).UTC().Format(time.RFC3339Nano)
		}
	default:
		moment, err := ParseSince(options.Since)
		if err != nil {
			return nil, err
		}
		for _, t := range chosen {
			since[t.Name] = moment
		}
	}

	dir := work(p)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	modules, err := bundle(p, chosen, dir)
	if err != nil {
		return nil, err
	}
	codes, err := codesOf(modules)
	if err != nil {
		return nil, err
	}
	results, err := run(p, chosen, modules, since, dir, options.Log)
	if err != nil {
		return nil, err
	}
	staging := filepath.Join(dir, "staging.db")
	defer os.Remove(staging)
	var all []string
	for _, t := range tables {
		all = append(all, t.Name)
	}
	if err := os.MkdirAll(filepath.Dir(database), 0o755); err != nil {
		return nil, err
	}
	applied, dropped, err := apply(database, staging, all, len(options.Tables) == 0 || options.DropGone, options.AllowRemoval, codes)
	if err != nil {
		return nil, err
	}
	report := &Report{Dropped: dropped}
	for _, result := range results {
		counts := applied[result.Name]
		report.Tables = append(report.Tables, TableReport{
			Name: result.Name, Called: result.Called, Rows: result.Rows, Deleted: result.Deleted,
			Added: counts.added, Changed: counts.changed, Removed: counts.removed,
		})
	}
	report.Time = float64(time.Since(started).Microseconds()) / 1000
	return report, nil
}

// Codes returns the code of every table of data/ by its name: a hash of the
// module the table is bundled into, with the files of data/ it imports and
// reads. A table whose code is what gave its rows needs no call to give
// them again.
func Codes(p *project.Project) (map[string]string, error) {
	tables, err := Tables(p)
	if err != nil || len(tables) == 0 {
		return map[string]string{}, err
	}
	dir := work(p)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	modules, err := bundle(p, tables, dir)
	if err != nil {
		return nil, err
	}
	return codesOf(modules)
}

// codesOf hashes the bundled modules of the tables.
func codesOf(modules map[string]string) (map[string]string, error) {
	codes := map[string]string{}
	for name, module := range modules {
		content, err := os.ReadFile(module)
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(content)
		codes[name] = hex.EncodeToString(sum[:])
	}
	return codes, nil
}

// work is where a sync keeps what it bundles of data/: in the folder Shugo
// writes into.
func work(p *project.Project) string {
	return p.Out("data")
}

// bundle builds every chosen file of data/, with what it imports from
// the project, into a module of its own. Packages of npm stay imports: the
// runtime finds them in node_modules, as it would for the file itself.
func bundle(p *project.Project, tables []Table, dir string) (map[string]string, error) {
	var entries []api.EntryPoint
	modules := map[string]string{}
	for _, t := range tables {
		entries = append(entries, api.EntryPoint{InputPath: p.Path(filepath.FromSlash(Folder), filepath.FromSlash(t.File)), OutputPath: t.Name})
		modules[t.Name] = filepath.Join(dir, t.Name+".mjs")
	}
	result := api.Build(api.BuildOptions{
		EntryPointsAdvanced: entries,
		Outdir:              dir,
		OutExtension:        map[string]string{".js": ".mjs"},
		Bundle:              true,
		Write:               true,
		Format:              api.FormatESModule,
		Platform:            api.PlatformNode,
		Target:              api.ESNext,
		Charset:             api.CharsetUTF8,
		Packages:            api.PackagesExternal,
		External:            []string{"bun:*"},
		Alias:               map[string]string{"@": p.Path(project.Source)},
		AbsWorkingDir:       p.Root,
		LogLevel:            api.LogLevelSilent,
	})
	if len(result.Errors) > 0 {
		var lines []string
		for _, message := range result.Errors {
			where := ""
			if message.Location != nil {
				where = fmt.Sprintf("%s:%d:%d: ", message.Location.File, message.Location.Line, message.Location.Column)
			}
			lines = append(lines, where+message.Text)
		}
		return nil, fmt.Errorf("cannot build %s/: %s", Folder, strings.Join(lines, "; "))
	}
	return modules, nil
}

// called is what the JavaScript side tells of one table.
type called struct {
	Name    string `json:"name"`
	Called  string `json:"called"`
	Rows    int    `json:"rows"`
	Deleted int    `json:"deleted"`
}

// run calls the tables in the runtime of the project and leaves their rows
// in the staging database of dir.
func run(p *project.Project, tables []Table, modules map[string]string, since map[string]string, dir string, log io.Writer) ([]called, error) {
	type planned struct {
		Name   string `json:"name"`
		File   string `json:"file"`
		Module string `json:"module"`
		Since  string `json:"since,omitempty"`
	}
	plan := struct {
		Staging string    `json:"staging"`
		Result  string    `json:"result"`
		Tables  []planned `json:"tables"`
	}{Staging: filepath.Join(dir, "staging.db"), Result: filepath.Join(dir, "result.json")}
	for _, t := range tables {
		plan.Tables = append(plan.Tables, planned{Name: t.Name, File: t.File, Module: modules[t.Name], Since: since[t.Name]})
	}
	text, err := json.Marshal(plan)
	if err != nil {
		return nil, err
	}
	planFile := filepath.Join(dir, "plan.json")
	script := filepath.Join(dir, "run.mjs")
	for name, content := range map[string]string{planFile: string(text), script: runner} {
		if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
			return nil, err
		}
	}
	os.Remove(plan.Result)
	defer os.Remove(plan.Result)
	if log == nil {
		log = io.Discard
	}
	command := exec.Command(p.Runtime(), script)
	command.Dir = p.Root
	command.Stdout, command.Stderr = log, log
	command.Env = append(os.Environ(), "SHUGO_ADAPTER="+planFile)
	failure := command.Run()

	var result struct {
		Error  string   `json:"error"`
		Tables []called `json:"tables"`
	}
	content, err := os.ReadFile(plan.Result)
	if err != nil {
		if failure != nil {
			return nil, fmt.Errorf("the tables of %s/ could not be called: %s ended with %v", Folder, p.Runtime(), failure)
		}
		return nil, fmt.Errorf("the tables of %s/ gave no answer: %w", Folder, err)
	}
	if err := json.Unmarshal(content, &result); err != nil {
		return nil, fmt.Errorf("the answer of the tables of %s/: %w", Folder, err)
	}
	if result.Error != "" {
		return nil, errors.New(result.Error)
	}
	if failure != nil {
		return nil, fmt.Errorf("the tables of %s/ were called, but %s ended with %v", Folder, p.Runtime(), failure)
	}
	return result.Tables, nil
}
