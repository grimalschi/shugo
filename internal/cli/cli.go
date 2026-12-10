// Package cli is the shugo command: it reads the arguments and runs the
// stages of the framework in the order a command asks for.
package cli

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/landlock-lsm/go-landlock/landlock"
	landlocksys "github.com/landlock-lsm/go-landlock/landlock/syscall"

	"github.com/grimalschi/shugo/internal/adapter"
	"github.com/grimalschi/shugo/internal/compile"
	"github.com/grimalschi/shugo/internal/evaluate"
	"github.com/grimalschi/shugo/internal/project"
	"github.com/grimalschi/shugo/internal/render"
	"github.com/grimalschi/shugo/internal/server"
	"github.com/grimalschi/shugo/internal/store"
)

const usage = `shugo builds a static site and shows it.

  shugo build  [folder]   sync all tables of data/, compile the project, and
                          compute every page
  shugo update [folder]   sync the tables of data/ and compute the readers of
                          changed data using an existing, compatible build
  shugo serve  [folder]   show the site, building every page on request
  shugo serve  -config FILE
                          show multiple built sites on one HTTP listener
  shugo export [folder]   write the site as files for any web server; after the
                          first time, only what has changed since
  shugo dev    [folder]   update, show, and update again whenever a file changes:
                          a site of its own in _dev/, with its own copy of the
                          data of data/, which it takes when it starts and
                          when update -dev asks it to; _build/ stays as it is
  shugo status [folder]   bring the site of dev up to date and tell what stops
                          it, if anything, and what is worth knowing, each at
                          its place in a file; while dev runs, dev answers
  shugo site   [folder]   tell the routes of the built site, or the paths of
                          the pages of one, to the host of the site; it reads
                          the site as it is and computes nothing
  shugo check  [folder]   check the types of the project and the props of its
                          components, with svelte-check and TypeScript

The folder is the project; without it, the current one. Options:

  -json          print the report of build, update and export, the status,
                 and the routes and paths of site, as JSON
  -check         with update: compute every page, whatever has changed, and
                 tell which pages came out different although no row of the
                 data database that they read has changed
  -since WHEN    with update: tables that have since() give
                 only what changed: since the last update with "last", or
                 since a moment, 2026-11-23T12:00:00Z or seconds of Unix time
  -table NAMES   with update: choose tables by name, separated
                 by commas or by repeating the option
  -dev           with update: have the dev that runs for the project take the
                 data again and compute what it reaches in its site; the
                 same as POST /_shugo/update at the address of dev;
                 with site: the site of dev, in _dev/
  -route ROUTE   with site: the paths of the pages of the route, named as
                 site names the routes: -route '/products/[slug]'
  -after PATH    with site -route: the paths after this one
  -limit N       with site -route: at most N paths, from 1 to 1000 (default 1000)
  -pages TEXT    with status: list the pages whose address contains TEXT as
                 well, with the file of every route, how many pages it has
                 and the first 100 of them, plus matching SPA screen patterns
  -runtime NAME  what runs the JavaScript of the project: bun or node
                 (default: the "runtime" of shugo.json, else bun if installed)
  -addr ADDRESS  where serve and dev listen (default localhost:4321)
  -config FILE   read the sites for serve or the one site for dev from a JSON file
  -site ORIGIN   public HTTP or HTTPS origin for single-project serve, dev and export
  -sandbox       with single-project serve: restrict filesystem access with Linux Landlock
  -out FOLDER    where export writes (default _build/dist in the project)
`

// Store is the file inside the output folder where the computed site is kept.
const Store = store.Filename

// options are the options every command takes.
var options = map[string][]string{
	"build":  {"json", "runtime"},
	"update": {"json", "check", "runtime", "since", "table", "dev"},
	"serve":  {"addr", "config", "sandbox", "site"},
	"export": {"json", "out", "site"},
	"dev":    {"addr", "config", "runtime", "site"},
	"status": {"json", "pages", "runtime"},
	"site":   {"json", "dev", "route", "after", "limit"},
	"check":  {"runtime"},
}

// errShown ends a command whose output has told what went wrong.
var errShown = errors.New("told in the output")

// errBuildRequired marks an update that needs a new build.
var errBuildRequired = errors.New("Run `shugo build` for this project")

// Main runs the command and returns its exit status.
func Main(arguments []string, stdout, stderr io.Writer) int {
	return Run(context.Background(), arguments, stdout, stderr)
}

// Run is Main for a caller that stops dev or serve -config through ctx.
func Run(ctx context.Context, arguments []string, stdout, stderr io.Writer) int {
	if len(arguments) == 0 || arguments[0] == "help" || arguments[0] == "-h" || arguments[0] == "--help" {
		fmt.Fprint(stdout, usage)
		return 0
	}
	c := &command{ctx: ctx, stdout: stdout, stderr: stderr}
	for _, output := range []io.Writer{stdout, stderr} {
		if file, ok := output.(*os.File); ok {
			if info, err := file.Stat(); err == nil {
				c.outputs = append(c.outputs, info)
			}
		}
	}
	flags := flag.NewFlagSet(arguments[0], flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.BoolVar(&c.json, "json", false, "")
	flags.BoolVar(&c.check, "check", false, "")
	flags.StringVar(&c.addr, "addr", "localhost:4321", "")
	flags.BoolVar(&c.sandbox, "sandbox", false, "")
	flags.StringVar(&c.route, "route", "", "")
	flags.StringVar(&c.after, "after", "", "")
	flags.IntVar(&c.limit, "limit", server.MaxPaths, "")
	flags.StringVar(&c.config, "config", "", "")
	flags.StringVar(&c.origin, "site", "", "")
	flags.StringVar(&c.out, "out", "", "")
	flags.StringVar(&c.runtime, "runtime", "", "")
	pages := flags.String("pages", "", "")
	flags.StringVar(&c.since, "since", "", "")
	flags.Var(&c.tables, "table", "")
	flags.BoolVar(&c.toDev, "dev", false, "")
	flags.Usage = func() { fmt.Fprint(stderr, usage) }
	// The folder may stand before or after the options.
	var rest []string
	for remaining := arguments[1:]; ; {
		if err := flags.Parse(remaining); err != nil {
			return 2
		}
		if flags.NArg() == 0 {
			break
		}
		rest = append(rest, flags.Arg(0))
		remaining = flags.Args()[1:]
	}
	dir := "."
	switch len(rest) {
	case 0:
	case 1:
		dir = rest[0]
	default:
		fmt.Fprintf(stderr, "shugo %s takes one folder, got %d\n", arguments[0], len(rest))
		return 2
	}

	run := map[string]func() error{"build": c.build, "update": c.update, "serve": c.serve, "export": c.export, "dev": c.dev, "status": c.status, "site": c.site, "check": c.checkTypes}[arguments[0]]
	if run == nil {
		fmt.Fprintf(stderr, "shugo: there is no command %q\n\n%s", arguments[0], usage)
		return 2
	}
	// An option the command does not use is a mistake, not a wish to ignore.
	allowed := options[arguments[0]]
	var stray []string
	var hasConfig, hasSite bool
	flags.Visit(func(f *flag.Flag) {
		if !slices.Contains(allowed, f.Name) {
			stray = append(stray, "-"+f.Name)
		}
		switch f.Name {
		case "pages":
			c.pages = pages // given, even if empty
		case "route":
			c.routed = true
		case "after", "limit":
			c.paged = true
		case "config":
			hasConfig = true
		case "site":
			hasSite = true
		}
	})
	if len(stray) > 0 {
		fmt.Fprintf(stderr, "shugo %s does not take %s\n", arguments[0], strings.Join(stray, ", "))
		return 2
	}
	if hasSite {
		if hasConfig {
			fmt.Fprintf(stderr, "shugo %s cannot use -site with -config\n", arguments[0])
			return 2
		}
		origin, err := server.ParseOrigin(c.origin)
		if err != nil {
			fmt.Fprintf(stderr, "shugo %s -site: %s\n", arguments[0], err)
			return 2
		}
		c.origin = origin
	}
	open := project.Open
	if arguments[0] == "serve" || arguments[0] == "site" {
		open = project.Shown
	}
	var err error
	if hasConfig {
		if len(rest) != 0 || c.config == "" {
			fmt.Fprintf(stderr, "shugo %s -config takes a non-empty file path and no project folder\n", arguments[0])
			return 2
		}
		if c.sandbox {
			fmt.Fprintln(stderr, "shugo serve -sandbox requires a single project folder and cannot be used with -config")
			return 2
		}
		if arguments[0] == "dev" {
			folder, publication, err := server.ReadDevelopmentConfig(c.config)
			if err != nil {
				c.report(fmt.Errorf("%s: %w", c.config, err))
				return 1
			}
			dir, c.origin, c.inject = folder, publication.Origin, publication.Inject
		}
	}
	if hasConfig && arguments[0] == "serve" {
		err = c.serveConfigured()
	} else if c.project, err = open(dir); err == nil {
		if c.runtime != "" {
			c.project.Config.Runtime = c.runtime
		}
		if command := arguments[0]; command == "dev" || command == "status" || (command == "update" || command == "site") && c.toDev {
			// Development mode keeps a site of its own, and status,
			// update -dev and site -dev are about that one.
			c.project.Space = project.Dev
		}
		err = run()
	}
	if err != nil {
		if !errors.Is(err, errShown) {
			c.report(err)
		}
		if errors.Is(err, errBuildRequired) {
			return 3
		}
		var question server.QuestionError
		if errors.As(err, &question) {
			return 2
		}
		return 1
	}
	return 0
}

type command struct {
	ctx            context.Context
	stdout, stderr io.Writer
	outputs        []os.FileInfo // the files among stdout and stderr: see writes
	project        *project.Project
	json, check    bool
	pages          *string // with status: what the addresses of the pages to list contain
	addr, out      string
	sandbox        bool
	config         string
	inject         []render.Injection // with dev -config
	origin         string
	runtime        string
	// quiet keeps the warnings of an update from being printed: status
	// tells them in its answer.
	quiet bool
	// Options and report for syncing data/.
	since  string
	tables tableList
	synced *adapter.Report
	// toDev has update ask development mode to take the data: see updateDev,
	// and site read the site of development mode.
	toDev bool
	// With site: the route whose paths to tell, and which of them; routed
	// and paged tell that -route, and -after or -limit, were given.
	route, after  string
	limit         int
	routed, paged bool
}

// plural writes a count with its noun.
func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// tableList is what -table says: names by commas, and the option may be
// given more than once.
type tableList []string

func (l *tableList) String() string { return strings.Join(*l, ",") }

func (l *tableList) Set(value string) error {
	for _, name := range strings.Split(value, ",") {
		if name = strings.TrimSpace(name); name != "" {
			*l = append(*l, name)
		}
	}
	return nil
}

// open opens the store of the project.
func (c *command) open() (*store.Store, error) {
	if err := os.MkdirAll(c.project.Out(), 0o755); err != nil {
		return nil, err
	}
	return store.Open(c.project.Out(Store))
}

// build syncs all adapter tables, compiles the project, and computes every page.
func (c *command) build() error {
	unlock, err := c.lock()
	if err != nil {
		return err
	}
	defer unlock()
	if err := c.sync(); err != nil {
		return err
	}
	st, err := c.open()
	if err != nil {
		return err
	}
	defer st.Close()
	_, report, err := c.rebuild(st)
	if err != nil {
		return err
	}
	return c.print(report, func() string { return summary("built", report) })
}

// rebuild compiles the project and computes every page. It returns the
// compiled project once compiling succeeds, even if computing fails.
func (c *command) rebuild(st *store.Store) (*compile.Result, *evaluate.Report, error) {
	started := time.Now()
	compiled, err := compile.Build(c.project)
	if err != nil {
		return nil, nil, err
	}
	c.warn(compiled.Warnings)
	compiledIn := time.Since(started)
	// A build computes everything: what the pages read from elsewhere than
	// the data database is read again.
	report, err := evaluate.Run(c.project, compiled, st, evaluate.Options{Log: c.stderr, Whole: true})
	if err != nil {
		return compiled, nil, err
	}
	c.warn(report.Warnings)
	report.Time["compile"] = float64(compiledIn.Microseconds()) / 1000
	report.Time["total"] += report.Time["compile"]
	return compiled, report, nil
}

// verb tells what an update did: it built the site when it compiled the
// project.
func verb(report *evaluate.Report) string {
	if _, compiled := report.Time["compile"]; compiled {
		return "built"
	}
	return "updated"
}

// warn tells what is worth knowing and does not stop the command.
func (c *command) warn(warnings compile.Errors) {
	if c.quiet {
		return
	}
	for _, warning := range warnings {
		fmt.Fprintln(c.stderr, "warning:", warning)
	}
}

// update requires a current build before asking the adapters for data.
func (c *command) update() error {
	if c.toDev {
		return c.updateDev()
	}
	unlock, err := c.lock()
	if err != nil {
		return err
	}
	defer unlock()
	switch err := compile.Check(c.project); err {
	case nil:
	case compile.ErrUncompiled, compile.ErrIncompatible, compile.ErrOutdated:
		return buildRequired(err)
	default:
		return err
	}
	compiled, err := compile.Load(c.project)
	if err != nil {
		return buildRequired(err)
	}
	st, err := c.openUpdate(compiled.ID)
	if err != nil {
		return err
	}
	defer st.Close()
	if err := c.sync(); err != nil {
		return err
	}
	report, err := c.compute(st, compiled, true)
	if errors.Is(err, evaluate.ErrBuildMismatch) {
		return buildRequired(err)
	}
	if err != nil {
		return err
	}
	if err := c.print(report, func() string { return summary("updated", report) }); err != nil {
		return err
	}
	if len(report.Unseen) > 0 {
		// The store is right now: everything was computed. But the next
		// plain update would again leave such a page as it is.
		return fmt.Errorf("%d pages or shared blocks came out different although no row they read has changed; the first: %s.\n"+
			"They read data past the data database — a file, the network, something another page left in a module — or a package does so for them. "+
			"Put that data into the database and ask for it with query from \"shugo\"; until then only `shugo build` reads it again", len(report.Unseen), report.Unseen[0])
	}
	return nil
}

// openUpdate checks that the stored records belong to the loaded build.
func (c *command) openUpdate(buildID string) (*store.Store, error) {
	st, err := store.OpenExisting(c.project.Out(Store))
	if err != nil {
		return nil, buildRequired(err)
	}
	err = st.View(func(view *store.View) error {
		kept, err := view.BuildID()
		if err == nil && kept != buildID {
			return evaluate.ErrBuildMismatch
		}
		return err
	})
	if err != nil {
		st.Close()
		return nil, buildRequired(err)
	}
	return st, nil
}

func buildRequired(err error) error {
	return fmt.Errorf("%w. %w", err, errBuildRequired)
}

// lock holds the project for one build or update: a command that starts while
// another runs waits for it to end. SQLite keeps the lock, on a file of its
// own in _build/, so it is the same on every system, and it goes away with
// the process that holds it, however that ends.
func (c *command) lock() (func(), error) {
	if err := os.MkdirAll(c.project.Out(), 0o755); err != nil {
		return nil, err
	}
	path := c.project.Out("update.lock")
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(0)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	ctx := context.Background()
	conn, err := db.Conn(ctx)
	if err != nil {
		db.Close()
		return nil, err
	}
	if _, err := conn.ExecContext(ctx, "BEGIN EXCLUSIVE"); err != nil {
		fmt.Fprintln(c.stderr, "another update of the project is running: waiting for it to end")
		// An update of a large site can take minutes; an hour is past any.
		if _, err := conn.ExecContext(ctx, "PRAGMA busy_timeout = 3600000"); err != nil {
			conn.Close()
			db.Close()
			return nil, err
		}
		if _, err := conn.ExecContext(ctx, "BEGIN EXCLUSIVE"); err != nil {
			conn.Close()
			db.Close()
			return nil, fmt.Errorf("waiting for another update of the project: %w", err)
		}
	}
	return func() {
		conn.ExecContext(ctx, "ROLLBACK")
		conn.Close()
		db.Close()
	}, nil
}

// sync calls the tables of data/ and writes their rows into the data
// database. A project without tables has nothing to sync.
func (c *command) sync() error {
	if c.since != "" {
		if _, err := adapter.ParseSince(c.since); err != nil {
			return err
		}
	}
	report, err := adapter.Sync(c.project, adapter.Options{Since: c.since, Tables: c.tables, Log: c.stderr})
	if err != nil || report == nil {
		return err
	}
	c.synced = report
	c.tell(report)
	return nil
}

// tell tells what the tables of data/ gave, if anything was taken.
func (c *command) tell(report *adapter.Report) {
	if report == nil {
		return
	}
	fmt.Fprintf(c.stderr, "data from %s/ in %.0f ms\n", adapter.Folder, report.Time)
	for _, name := range report.Copied {
		fmt.Fprintf(c.stderr, "  %s: copied from %s/%s, which the same code gave\n", name, project.Output, project.DataFile)
	}
	for _, t := range report.Tables {
		got := plural(t.Rows, "row")
		if t.Deleted > 0 {
			got += fmt.Sprintf(", %d deleted", t.Deleted)
		}
		did := "nothing changed"
		if t.Added+t.Changed+t.Removed > 0 {
			did = fmt.Sprintf("%d added, %d changed, %d removed", t.Added, t.Changed, t.Removed)
		}
		fmt.Fprintf(c.stderr, "  %s %s: %s; %s\n", t.Name, t.Called, got, did)
	}
	for _, name := range report.Dropped {
		fmt.Fprintf(c.stderr, "  %s: its file is gone, and so is the table\n", name)
	}
}

// renew brings the site up to date for dev and status, rebuilding if needed.
// It returns the compiled project even if computing fails.
func (c *command) renew(st *store.Store) (*compile.Result, *evaluate.Report, error) {
	if changed, err := compile.Changed(c.project); err != nil {
		return nil, nil, err
	} else if changed {
		fmt.Fprintln(c.stderr, "the project has changed since it was compiled: compiling it again")
		return c.rebuild(st)
	}
	compiled, err := compile.Load(c.project)
	if err != nil {
		return nil, nil, err
	}
	report, err := c.compute(st, compiled, false)
	return compiled, report, err
}

func (c *command) compute(st *store.Store, compiled *compile.Result, requireBuild bool) (*evaluate.Report, error) {
	report, err := evaluate.Run(c.project, compiled, st, evaluate.Options{Log: c.stderr, Check: c.check, RequireBuild: requireBuild})
	if err == nil {
		c.warn(report.Warnings)
	}
	return report, err
}

// print writes a report: as JSON for programs, in words for people.
func (c *command) print(report any, words func() string) error {
	if c.json {
		encoder := json.NewEncoder(c.stdout)
		encoder.SetIndent("", "  ")
		encoder.SetEscapeHTML(false) // read by programs, never put into a page
		if computed, ok := report.(*evaluate.Report); ok && c.synced != nil {
			// What the tables of data/ gave comes along with the update.
			return encoder.Encode(struct {
				*evaluate.Report
				Sync *adapter.Report `json:"sync"`
			}{computed, c.synced})
		}
		return encoder.Encode(report)
	}
	_, err := fmt.Fprintln(c.stdout, words())
	return err
}

// summary says in a few lines what an update did.
func summary(verb string, r *evaluate.Report) string {
	var out strings.Builder
	fmt.Fprintf(&out, "%s in %.0f ms: %d pages, %d shared blocks", verb, r.Time["total"], r.Pages.Total, r.Shared.Total)
	fmt.Fprintf(&out, "\n  computed %d pages and %d shared blocks, %d blocks in all", r.Computed.Pages, r.Computed.Shared, r.Blocks)
	if r.Data != nil && !r.Data.Whole {
		fmt.Fprintf(&out, "\n  %d rows of the data have changed", r.Data.Rows)
	}
	if r.Data != nil && len(r.Data.Indexes) > 0 {
		fmt.Fprintf(&out, "\n  made %d indexes in the data database in %.0f ms: %s", len(r.Data.Indexes), r.Time["indexes"], strings.Join(r.Data.Indexes, ", "))
	}
	if r.Rebuilt {
		out.WriteString("\n  the project was compiled anew, so everything was computed from scratch")
	}
	line := func(what string, c evaluate.Changes) {
		if c.Added+c.Changed+c.Removed == 0 {
			return
		}
		fmt.Fprintf(&out, "\n  %s: %d added, %d changed, %d removed", what, c.Added, c.Changed, c.Removed)
		for label, names := range map[string][]string{"changed": c.ChangedNames, "removed": c.RemovedNames} {
			if len(names) > 0 && len(names) <= 10 {
				fmt.Fprintf(&out, "\n    %s: %s", label, strings.Join(names, ", "))
			}
		}
	}
	line("pages", r.Pages)
	line("shared blocks", r.Shared)
	if r.Render > r.Pages.Added+r.Pages.Changed {
		fmt.Fprintf(&out, "\n  the HTML differs on %d pages: they show a shared block that has changed", r.Render)
	}
	if r.Checked && r.Data != nil && !r.Data.Whole && len(r.Unseen) == 0 {
		out.WriteString("\n  checked: everything was computed, and every page that came out different had read a row that has changed")
	}
	if r.Pages.Added+r.Pages.Changed+r.Pages.Removed+r.Shared.Added+r.Shared.Changed+r.Shared.Removed == 0 {
		out.WriteString("\n  nothing has changed")
	}
	return out.String()
}

// serve shows the site that the store holds. It takes nothing of the project but
// what is in its folders _build/ and public/.
func (c *command) serve() error {
	if c.sandbox {
		if err := c.enterSandbox(); err != nil {
			return fmt.Errorf("serve -sandbox: %w", err)
		}
	}
	s, closeSite, err := server.OpenPublished(c.project.Root)
	if errors.Is(err, fs.ErrNotExist) {
		return errors.New("there is no site to show yet: run `shugo build` first")
	} else if err != nil {
		return err
	}
	defer closeSite()
	s.Failed = func(err error) { fmt.Fprintln(c.stderr, "error:", err) }
	listener, err := c.listen()
	if err != nil {
		return err
	}
	s.Origin = c.servedOrigin(listener.Addr())
	return http.Serve(listener, s)
}

// enterSandbox prepares host settings and restricts the serving process before
// any of the site's output is opened.
func (c *command) enterSandbox() error {
	address, err := net.ResolveTCPAddr("tcp", c.addr)
	if err != nil {
		return err
	}
	c.addr = address.String()
	// The first lookup loads the MIME tables from the system.
	mime.TypeByExtension(".html")
	read := landlock.PathAccess(landlocksys.AccessFSReadFile|landlocksys.AccessFSReadDir, c.project.Root)
	return landlock.V3.RestrictPaths(read)
}

// serveConfigured shows the built sites listed in a JSON file.
func (c *command) serveConfigured() error {
	var printing sync.Mutex
	c.stdout, c.stderr = &locked{&printing, c.stdout}, &locked{&printing, c.stderr}
	sites, err := server.OpenSites(c.config, func(err error) { fmt.Fprintln(c.stderr, "error:", err) })
	if err != nil {
		return err
	}
	defer sites.Close()
	listener, err := c.listen()
	if err != nil {
		return err
	}
	answer := &http.Server{Handler: sites}
	ctx, stop := signal.NotifyContext(c.ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	stopClose := context.AfterFunc(ctx, func() { answer.Close() })
	defer stopClose()
	if err := answer.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// equip gives a server the files and the searches of the project, and
// returns what lets them go.
func (c *command) equip(s *server.Server) func() {
	s.Search = server.NewSearch(c.project.Out())
	s.Space = c.project.Space
	s.Root = c.project.Root
	s.Failed = func(err error) { fmt.Fprintln(c.stderr, "error:", err) }
	return func() { s.Search.Close() }
}

// listen listens where the site is shown, and tells where that is.
func (c *command) listen() (net.Listener, error) {
	listener, err := net.Listen("tcp", c.addr)
	if err != nil {
		return nil, err
	}
	fmt.Fprintf(c.stdout, "the site is at http://%s\n", listener.Addr())
	return listener, nil
}

func (c *command) servedOrigin(address net.Addr) string {
	if c.origin != "" {
		return c.origin
	}
	host, port, _ := net.SplitHostPort(address.String())
	requested, _, _ := net.SplitHostPort(c.addr)
	if strings.EqualFold(requested, "localhost") || net.ParseIP(host).IsUnspecified() {
		host = "localhost"
	}
	return (&url.URL{Scheme: "http", Host: net.JoinHostPort(host, port)}).String()
}

// export writes the site as files.
func (c *command) export() error {
	st, err := c.open()
	if err != nil {
		return err
	}
	defer st.Close()
	out := c.out
	if out == "" {
		out = c.project.Out("dist")
	}
	started := time.Now()
	done, err := server.Export(server.NewPages(st), c.project.Path(project.Public), c.project.Out(compile.Assets), out, c.origin)
	if err != nil {
		return err
	}
	return c.print(done, func() string {
		words := fmt.Sprintf("exported to %s in %.0f ms: %d pages, %d of them built; %d files, %d written, %d removed",
			out, float64(time.Since(started).Microseconds())/1000, done.Pages, done.Built, done.Files, done.Written, done.Removed)
		if len(done.Unaddressed) > 0 {
			words += fmt.Sprintf("\n  without the address of the site the export wrote no %s: tell it with -site, as in shugo export -site https://example.com", strings.Join(done.Unaddressed, " and no "))
		}
		return words
	})
}

// report prints an error the way its kind deserves, as status tells it: a
// mistake in the project with the lines around it, anything else as it is.
func (c *command) report(err error) {
	for _, p := range problems(err) {
		fmt.Fprint(c.stderr, "error: "+c.described(p))
	}
}

// excerpt returns the line of a file of the project that a message points
// at, with the line before it and a mark under the column.
func excerpt(p *project.Project, file string, line, column int) string {
	if p == nil {
		return ""
	}
	data, err := os.ReadFile(p.Path(file))
	if err != nil {
		return ""
	}
	lines := strings.Split(string(data), "\n")
	if line < 1 || line > len(lines) {
		return ""
	}
	var out strings.Builder
	for n := max(1, line-1); n <= line; n++ {
		fmt.Fprintf(&out, "%6d | %s\n", n, strings.TrimRight(lines[n-1], "\r"))
	}
	fmt.Fprintf(&out, "       | %s^\n", strings.Repeat(" ", max(0, column-1)))
	return out.String()
}
