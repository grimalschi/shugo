package cli

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/grimalschi/shugo/internal/compile"
	"github.com/grimalschi/shugo/internal/data"
	"github.com/grimalschi/shugo/internal/evaluate"
	"github.com/grimalschi/shugo/internal/skeleton"
	"github.com/grimalschi/shugo/internal/store"
)

// Status is how the site stands, as `shugo status` tells it and development
// mode answers it at statusPath: what stops the site from being up to date
// with the project and its data, what is worth knowing about it, and the
// pages that were asked for. All of it is about the files and the data as
// they are when it is asked. What cannot be known is left out, and the
// errors tell why.
type Status struct {
	Errors   []Problem `json:"errors"`
	Warnings []Problem `json:"warnings"`
	// Pages are the routes that have pages whose addresses contain what
	// was asked, sorted by route. There are none while an error stops the
	// site from being up to date.
	Pages []Route `json:"pages,omitzero"`
	// SpaScreens are the screen patterns matching the same request, sorted by route.
	SpaScreens []SpaScreen `json:"spaScreens,omitempty"`
}

// Problem is an error or a warning, at its place in a file of the project
// when it has one.
type Problem struct {
	File    string `json:"file,omitempty"`
	Line    int    `json:"line,omitempty"`   // from 1
	Column  int    `json:"column,omitempty"` // from 1, in characters
	Message string `json:"message"`
	// While tells what was being computed when the project's code failed:
	// "getStaticPaths of src/pages/products/[slug].svelte".
	While string `json:"while,omitempty"`
	// Stack are the places in the files of the project that a failure of
	// its code went through, the innermost first: File, Line and Column are
	// the first of them.
	Stack []Place `json:"stack,omitempty"`
}

// Place is a place in a file of the project.
type Place struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Column int    `json:"column"`
}

// Route is a route of the site, with those of its pages that were asked for.
type Route struct {
	Route string `json:"route"` // "/products/[slug]"
	File  string `json:"file"`  // "src/pages/products/[slug].svelte"
	// Count is how many of its pages were asked for. Paths are the first of
	// their addresses in order, listed at most.
	Count int      `json:"count"`
	Paths []string `json:"paths"`
}

// SpaScreen is a browser route and the SPA it belongs to.
type SpaScreen struct {
	File         string `json:"file"`
	Route        string `json:"route"`
	Spa          string `json:"spa"`
	AssetsPrefix string `json:"assetsPrefix"`
}

// listed is how many addresses of a route a status gives at most: a shop of
// 100,000 products is searched by what its addresses contain.
const listed = 100

// statusPath is where development mode answers with the status of the site.
const statusPath = "/_shugo/status"

// devFile is the file of the output folder where development mode tells,
// while it runs, where it answers.
const devFile = "dev.json"

// devHeader names, in the answers of development mode, the one that answers,
// by the name it wrote into devFile: whatever listens at the address of a
// development mode that stopped is not taken for it.
const devHeader = "Shugo-Dev"

// devNote is what devFile holds: where development mode answers, its name,
// and the folder of the project it keeps. A project copied with its output
// folder does not ask the development mode of the original.
type devNote struct {
	Address string `json:"address"`
	ID      string `json:"id"`
	Root    string `json:"root"`
}

// status brings the site of development mode up to date and tells how it
// stands. While development mode runs for the project, it is development
// mode that answers: the site has one keeper at a time. Without it, status
// keeps that site itself, in the same folder, and the site that is built
// stays as it is.
func (c *command) status() error {
	status, asked := c.ask()
	if !asked {
		st, err := c.open()
		if err != nil {
			return err
		}
		defer st.Close()
		c.quiet = true // the warnings are a part of the answer
		s := c.newSite(st)
		defer s.close()
		// A folder of development mode without data of its own yet gets
		// them as development mode does when it starts.
		if path := c.project.Data(); path != "" && c.project.Config.Database == "" {
			if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
				s.takeData()
			}
		}
		status = s.status(c.pages)
	}
	if err := c.print(status, func() string { return c.words(status) }); err != nil {
		return err
	}
	if len(status.Errors) > 0 {
		return errShown
	}
	return nil
}

// ask asks the development mode that runs for the project how the site
// stands, if one does.
func (c *command) ask() (Status, bool) {
	note, found := c.devNote()
	if !found {
		return Status{}, false
	}
	address := url.URL{Scheme: "http", Host: note.Address, Path: statusPath}
	if c.pages != nil {
		address.RawQuery = url.Values{"pages": {*c.pages}}.Encode()
	}
	response, err := devClient.Get(address.String())
	if err != nil {
		return Status{}, false
	}
	defer response.Body.Close()
	var status Status
	if response.StatusCode != http.StatusOK || response.Header.Get(devHeader) != note.ID ||
		json.NewDecoder(response.Body).Decode(&status) != nil {
		return Status{}, false
	}
	return status, true
}

// devNote reads where the development mode that runs for the project
// answers, if one has told so in devFile.
func (c *command) devNote() (devNote, bool) {
	written, err := os.ReadFile(c.project.Out(devFile))
	if err != nil {
		return devNote{}, false
	}
	var note devNote
	if json.Unmarshal(written, &note) != nil || note.Address == "" || !sameFolder(note.Root, c.project.Root) {
		return devNote{}, false
	}
	return note, true
}

// devClient asks development mode. It runs on this machine: no proxy
// stands in between, and one that stopped refuses at once. An answer may
// take as long as an update does.
var devClient = &http.Client{Transport: &http.Transport{DialContext: (&net.Dialer{Timeout: 2 * time.Second}).DialContext}}

// sameFolder tells whether two paths name one folder, by whatever links.
func sameFolder(a, b string) bool {
	first, err := os.Stat(a)
	if err != nil {
		return false
	}
	second, err := os.Stat(b)
	return err == nil && os.SameFile(first, second)
}

// site keeps the site of a project up to date for the process that answers
// about it: development mode, or status when no development mode runs.
// Updates go one at a time, and every answer is given after the site is
// brought up to date with the files and the data as they are when it is
// asked, so that it never tells of a state that is gone.
type site struct {
	c     *command
	store *store.Store
	// data is the data database of the project, held open: see open.
	// opened is its file: a database put in its place is another one.
	data   *data.DB
	opened os.FileInfo
	// updated is called after every update, with what it did or what
	// stopped it.
	updated func(*evaluate.Report, error)

	// closed is set when no update and no taking of the data is to start. A
	// taking reads it without mu: see taking.
	closed atomic.Bool

	mu       sync.Mutex
	ran      bool            // an update has run
	seen     snapshot        // the files of the project when the latest update began
	position int64           // where the journal of the data database stood for the latest update
	compiled *compile.Result // the compiled project, if the latest update got as far
	failed   error           // what stopped the latest update
	// dataFailed is what stopped the latest taking of the data, until one
	// succeeds: the site shows the data taken before.
	dataFailed error

	// taking lets the data be taken one taking at a time. It is taken
	// after mu, or alone: an update need not wait for a slow source. Who
	// holds it alone lets it go before taking mu: an update that holds mu
	// may be waiting for it, and the two would wait for each other forever.
	taking sync.Mutex
	// waiting is the taking of the data that was asked for and has not
	// begun: see take.
	passes  sync.Mutex
	waiting *pass
}

// newSite returns the site of the project kept in st. Its data database is
// opened by the first update: development mode may take its data first.
func (c *command) newSite(st *store.Store) *site {
	return &site{c: c, store: st}
}

// open opens the data database of the project, if it has one and it is
// there, and tells whether it is open. It is held open: SQLite removes the
// files it keeps beside a database when its last connection closes, and
// makes them again for the next one, and every update would then look like
// a change of the data to development mode.
func (s *site) open() bool {
	path := s.c.project.Data()
	if s.data != nil || path == "" {
		return s.data != nil
	}
	// The file is looked at before it is opened: should another be put in
	// its place meanwhile, the next look finds it changed.
	if opened, err := os.Stat(path); err == nil {
		if db, err := data.Open(path); err == nil {
			s.data, s.opened = db, opened
		}
	}
	return s.data != nil
}

// close lets an update under way end, and lets no other start.
func (s *site) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed.Store(true)
	if s.data != nil {
		s.data.Close()
	}
}

var errClosed = errors.New("development mode has stopped")

// update brings the site up to date, if anything has changed since the
// latest update began, and returns what stops it.
func (s *site) update() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.bring()
	return err
}

// bring is update for a caller that holds mu. It returns what the update
// did, nothing when nothing had changed.
func (s *site) bring() (*evaluate.Report, error) {
	if s.closed.Load() {
		return nil, errClosed
	}
	replaced := s.replaced()
	seen, same, err := s.c.look(s.seen)
	if err != nil {
		return nil, err
	}
	if s.ran && same && !replaced && !s.moved() && !s.outdated() {
		return nil, s.failed
	}
	if !same && s.c.dataEdited(s.seen, seen) {
		// An edit of data/ is an edit of the code of the tables.
		s.taking.Lock()
		report, err := s.c.retake()
		s.taking.Unlock()
		s.took(report, err)
	}
	s.ran, s.seen = true, seen
	// An update that fails tells nothing of the journal. Where it stood
	// before is enough: the update is not run again until the data moves
	// past it, as it is not until a file changes.
	before, known := s.at()
	compiled, report, err := s.c.renew(s.store)
	s.compiled, s.failed = compiled, err
	switch {
	case err == nil && report.Data != nil:
		s.position = report.Data.Position
	case err != nil && known:
		s.position = before
	}
	if err != nil && !ofProject(err) {
		// A failure past the project, such as a runtime that ended or a
		// store that another command holds, may pass: the next question
		// tries again.
		s.ran = false
	}
	if s.updated != nil {
		s.updated(report, err)
	}
	return report, err
}

// ofProject tells whether an error is one of the project: its files and
// its data give it again until they change.
func ofProject(err error) bool {
	var mistakes compile.Errors
	var script *evaluate.ScriptError
	return errors.As(err, &mistakes) || errors.As(err, &script)
}

// outdated tells whether the compiled project is older than its sources.
// It reads them all, the files of packages and those linked from outside
// the project among them, which the look at the project's own files does
// not see. While the project does not compile, it tells nothing: the
// sources it names are those of the last build that did.
func (s *site) outdated() bool {
	if s.compiled == nil {
		return false
	}
	changed, err := compile.Changed(s.c.project)
	return changed || err != nil
}

// replaced tells whether another data database has been put in the place
// of the one held open, as one restored from a copy, whatever the journal
// of the old one says, and lets the old one go. SQLite leaves the files
// beside the new one alone when the old one is closed: it sees that the
// old one is no longer there.
func (s *site) replaced() bool {
	if s.data == nil {
		return false
	}
	if now, err := os.Stat(s.c.project.Data()); err == nil && os.SameFile(now, s.opened) {
		return false
	}
	s.data.Close()
	s.data = nil
	return true
}

// moved tells whether the data database may hold changes that the latest
// update has not seen.
func (s *site) moved() bool {
	if s.c.project.Data() == "" {
		return false
	}
	if !s.open() {
		return true // the update tells what is wrong with it
	}
	moved, err := s.data.Moved(s.position)
	return moved || err != nil
}

// at returns where the journal of the data database stands, if it can be
// read.
func (s *site) at() (int64, bool) {
	if s.c.project.Data() == "" || !s.open() {
		return 0, false
	}
	at, err := s.data.Position()
	return at, err == nil
}

// snapshot is what was seen of the files of the project that development
// mode watches, by their paths. The data database is left out: its journal
// tells whether the data has changed.
type snapshot map[string]stamp

// stamp is what was seen of a file: its size and its time of change, and the
// hash of its content if it had just changed: see racyWithin.
type stamp struct {
	size, changed int64
	sum           *[sha256.Size]byte
}

// racyWithin is how recent a change of a file has to be for its content to
// be looked at too, as git does. A file that changes again within the same
// tick of the clock of the file system keeps its time of change, and its
// size too if one character replaces another. A tick is a few milliseconds
// on Linux and Windows, and two seconds on FAT. A file larger than
// racyLargest is not read: such a file is a picture or a video, which is
// replaced whole, and the sources that the project compiles are read whole
// anyway: see outdated.
const (
	racyWithin  = 2 * time.Second
	racyLargest = 1 << 20
)

// look looks at the files of the project, and tells whether they are what
// last saw.
func (c *command) look(last snapshot) (snapshot, bool, error) {
	seen := snapshot{}
	same, now := true, time.Now()
	root := c.project.Root
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return nil // something that went away meanwhile
		case path != root && ignored(path):
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		case entry.IsDir() || c.isData(path):
			return nil
		}
		info, err := entry.Info()
		if err != nil || c.writes(info) {
			return nil
		}
		var sum *[sha256.Size]byte
		hash := func() *[sha256.Size]byte {
			if sum == nil {
				if content, err := os.ReadFile(path); err == nil {
					hashed := sha256.Sum256(content)
					sum = &hashed
				}
			}
			return sum
		}
		file := stamp{size: info.Size(), changed: info.ModTime().UnixNano()}
		if info.ModTime().After(now.Add(-racyWithin)) && info.Size() <= racyLargest {
			file.sum = hash()
		}
		switch was, known := last[path]; {
		case !known || was.size != file.size || was.changed != file.changed:
			same = false
		case was.sum != nil:
			if sum := hash(); sum == nil || *sum != *was.sum {
				same = false
			}
		}
		seen[path] = file
		return nil
	})
	return seen, same && len(seen) == len(last), err
}

// status brings the site up to date and tells how it stands, with the
// pages whose addresses contain pages, when it is given. Data that could
// not be taken stops the site from being up to date as well.
func (s *site) status(pages *string) Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, failed := s.bring()
	status := Status{Errors: append(problems(s.dataFailed), problems(failed)...), Warnings: []Problem{}}
	// The warnings of the compiler hold for the files as they are once
	// they compile, even if computing the site fails.
	if s.compiled != nil {
		status.Warnings = append(status.Warnings, problemsOf(s.compiled.Warnings)...)
	}
	if failed != nil {
		return status
	}
	err := s.store.View(func(v *store.View) error {
		warned, err := v.Warnings()
		if err != nil {
			return err
		}
		var warnings compile.Errors
		if len(warned) > 0 {
			if err := json.Unmarshal(warned, &warnings); err != nil {
				return err
			}
		}
		status.Warnings = append(status.Warnings, problemsOf(warnings)...)
		if pages != nil {
			status.Pages, status.SpaScreens, err = listPages(v, *pages)
		}
		return err
	})
	if err != nil {
		status.Errors = append(status.Errors, problems(err)...)
		status.Pages, status.SpaScreens = nil, nil
	}
	return status
}

// listPages returns the routes with pages or SPA screen patterns that contain
// text, sorted by route. It lists the first matching addresses of every route.
func listPages(v *store.View, text string) ([]Route, []SpaScreen, error) {
	routes := []Route{}
	_, kept, err := v.Build()
	if err != nil || kept == nil {
		return routes, nil, err
	}
	site, err := skeleton.Decode(kept)
	if err != nil {
		return nil, nil, err
	}
	found := map[int]*Route{}
	err = v.Paths(text, func(path string, route int) error {
		if route < 0 || route >= len(site.Routes) {
			return nil
		}
		r := found[route]
		if r == nil {
			r = &Route{Route: site.Routes[route].Pattern, File: site.Files[site.Routes[route].File].Path, Paths: []string{}}
			found[route] = r
		}
		r.Count++
		if len(r.Paths) < listed {
			r.Paths = append(r.Paths, path)
		}
		return nil
	})
	for _, r := range found {
		routes = append(routes, *r)
	}
	slices.SortFunc(routes, func(a, b Route) int { return strings.Compare(a.Route, b.Route) })
	var screens []SpaScreen
	for _, r := range site.Routes {
		if r.Spa == nil {
			continue
		}
		for _, screen := range r.Spa.Screens {
			if screen.File != "" && strings.Contains(screen.Pattern, text) {
				screens = append(screens, SpaScreen{
					File: screen.File, Route: screen.Pattern, Spa: r.Pattern, AssetsPrefix: r.Spa.AssetsPrefix,
				})
			}
		}
	}
	slices.SortFunc(screens, func(a, b SpaScreen) int { return strings.Compare(a.Route, b.Route) })
	return routes, screens, err
}

// problems returns the errors in err, each at its place when it has one.
func problems(err error) []Problem {
	out := []Problem{}
	var mistakes compile.Errors
	var script *evaluate.ScriptError
	switch {
	case err == nil:
	case errors.As(err, &mistakes):
		out = append(out, problemsOf(mistakes)...)
	case errors.As(err, &script):
		p := Problem{Message: script.Message, While: script.Place}
		for _, at := range script.Frames {
			p.Stack = append(p.Stack, Place{File: at.File, Line: at.Line, Column: at.Column})
		}
		if len(p.Stack) > 0 {
			p.File, p.Line, p.Column = p.Stack[0].File, p.Stack[0].Line, p.Stack[0].Column
		}
		out = append(out, p)
	default:
		out = append(out, Problem{Message: err.Error()})
	}
	return out
}

func problemsOf(errs compile.Errors) []Problem {
	out := make([]Problem, len(errs))
	for i, e := range errs {
		out[i] = Problem{File: e.Path, Line: e.Line, Column: e.Column, Message: e.Message}
	}
	return out
}

// serveStatus answers with the status of the site as JSON: at statusPath,
// and with ?pages=TEXT for the pages whose addresses contain TEXT.
func (s *site) serveStatus(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "the status is read with GET", http.StatusMethodNotAllowed)
		return
	}
	var pages *string
	if query := r.URL.Query(); query.Has("pages") {
		text := query.Get("pages")
		pages = &text
	}
	var body bytes.Buffer
	encoder := json.NewEncoder(&body)
	encoder.SetEscapeHTML(false) // read by programs, never put into a page
	if err := encoder.Encode(s.status(pages)); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	header := w.Header()
	header.Set("Content-Type", "application/json")
	header.Set("Cache-Control", "no-store")
	header.Set(devHeader, id)
	w.Write(body.Bytes())
}

// words tells a status in words: the errors with the lines of the files
// around them, as the other commands tell them, or ok; the warnings; and
// the pages when they were asked for.
func (c *command) words(status Status) string {
	var out strings.Builder
	for _, p := range status.Errors {
		out.WriteString("error: " + c.described(p))
	}
	if len(status.Errors) == 0 {
		out.WriteString("ok\n")
	}
	for _, p := range status.Warnings {
		out.WriteString("warning: " + placed(p) + "\n")
	}
	if c.pages != nil {
		pagesInWords(&out, *c.pages, status.Pages)
		if len(status.SpaScreens) > 0 {
			fmt.Fprintf(&out, "SPA screens (%d)\n", len(status.SpaScreens))
			for _, screen := range status.SpaScreens {
				fmt.Fprintf(&out, "  %s  %s\n", screen.Route, screen.File)
			}
		}
	}
	return strings.TrimSuffix(out.String(), "\n")
}

// placed is a problem after its place, as the compiler tells one.
func placed(p Problem) string {
	return (&compile.Error{Path: p.File, Line: p.Line, Column: p.Column, Message: p.Message}).Error()
}

// described is an error with the lines of the file around its place: a
// mistake after its place, as the compiler tells one, and a failure of the
// project's code with what was being computed and the places it went
// through.
func (c *command) described(p Problem) string {
	text := placed(p) + "\n"
	if p.While != "" || len(p.Stack) > 0 {
		text = p.Message + "\n"
		if p.While != "" {
			text += "  while computing " + p.While + "\n"
		}
		for _, at := range p.Stack {
			text += fmt.Sprintf("  at %s:%d:%d\n", at.File, at.Line, at.Column)
		}
	}
	if p.File != "" && p.Line > 0 {
		text += excerpt(c.project, p.File, p.Line, p.Column)
	}
	return text
}

// pagesInWords tells the routes with their files and, for those that have
// other addresses than their pattern, the addresses.
func pagesInWords(out *strings.Builder, text string, routes []Route) {
	what := fmt.Sprintf("pages with %q in the address", text)
	if text == "" || text == "/" {
		what = "pages"
	}
	if routes == nil {
		fmt.Fprintf(out, "%s: not known while an error stops the site\n", what)
		return
	}
	if len(routes) == 0 {
		fmt.Fprintf(out, "%s: none\n", what)
		return
	}
	total, width := 0, 0
	for _, r := range routes {
		total += r.Count
		width = max(width, utf8.RuneCountInString(r.Route))
	}
	fmt.Fprintf(out, "%s: %d in %s\n", what, total, counted(len(routes), "route"))
	for _, r := range routes {
		fmt.Fprintf(out, "  %-*s  %s", width, r.Route, r.File)
		if r.Count == 1 && len(r.Paths) == 1 && r.Paths[0] == r.Route {
			out.WriteString("\n")
			continue
		}
		fmt.Fprintf(out, ", %s\n", counted(r.Count, "page"))
		for _, path := range r.Paths {
			fmt.Fprintf(out, "    %s\n", path)
		}
		if more := r.Count - len(r.Paths); more > 0 {
			fmt.Fprintf(out, "    and %d more\n", more)
		}
	}
}

// counted is a number of things: "1 page", "2 pages".
func counted(n int, thing string) string {
	if n != 1 {
		thing += "s"
	}
	return strconv.Itoa(n) + " " + thing
}

// note leaves in devFile where development mode answers, for status.
func (c *command) note(addr net.Addr, id string) error {
	written, err := json.Marshal(devNote{Address: reachable(addr), ID: id, Root: c.project.Root})
	if err != nil {
		return err
	}
	// Written whole or not at all: status may read it at any moment.
	file, err := os.CreateTemp(c.project.Out(), ".dev-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err := file.Write(written); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), c.project.Out(devFile))
}

// forget removes devFile, unless another development mode of the project
// has written its own since.
func (c *command) forget(id string) {
	path := c.project.Out(devFile)
	var note devNote
	if written, err := os.ReadFile(path); err == nil && json.Unmarshal(written, &note) == nil && note.ID == id {
		os.Remove(path)
	}
}

// reachable is the address a listener is reached at: one that listens on
// every address of the machine is reached on its loopback.
func reachable(addr net.Addr) string {
	tcp, ok := addr.(*net.TCPAddr)
	if !ok || !tcp.IP.IsUnspecified() {
		return addr.String()
	}
	loopback := net.IPv6loopback
	if tcp.IP.To4() != nil {
		loopback = net.IPv4(127, 0, 0, 1)
	}
	return net.JoinHostPort(loopback.String(), strconv.Itoa(tcp.Port))
}
