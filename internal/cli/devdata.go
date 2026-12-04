package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/grimalschi/shugo/internal/adapter"
	"github.com/grimalschi/shugo/internal/evaluate"
	"github.com/grimalschi/shugo/internal/project"
)

// Development mode keeps a site of its own, in project.Dev, with its own
// copy of the data of the tables of data/. It takes that data itself only
// when it starts and when the code of a table changes. Otherwise it takes
// it when it is asked to, at updatePath, which update -dev does: when and
// how often is for whoever asks to decide.

// updatePath is where development mode takes the data again when it is
// asked to.
const updatePath = "/_shugo/update"

// updateAnswer is what development mode answers at updatePath, and what
// update -dev prints with -json: the report of the update, as update
// gives it, nothing when there was nothing to compute; what the tables of
// data/ gave; and what stopped it, at its place in a file of the project
// when it has one, as status tells it.
type updateAnswer struct {
	*evaluate.Report
	Sync   *adapter.Report `json:"sync"`
	Errors []Problem       `json:"errors,omitempty"`
}

// takeData gives the site of development mode its own copy of the data of
// the tables of data/, as development mode takes it when it starts.
func (s *site) takeData() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.taking.Lock()
	report, err := s.c.takeData()
	s.taking.Unlock()
	s.took(report, err)
}

// took notes what came of taking the data, and tells it, for a caller that
// holds mu. Data taken ends what stopped the taking before; nothing to take
// changes nothing.
func (s *site) took(report *adapter.Report, err error) {
	switch {
	case err != nil:
		s.dataFailed = err
		s.c.report(fmt.Errorf("the data of %s/: %w", adapter.Folder, err))
	case report != nil:
		s.dataFailed = nil
		s.c.tell(report)
	}
}

// takeData gives development mode its own copy of the data of the tables of
// data/: the tables whose code gave the data of the site that is built come
// from a copy of it, and the others are called, all() of every one. A
// project without tables, or one that reads a database another program
// writes, has nothing to take.
func (c *command) takeData() (*adapter.Report, error) {
	p := c.project
	if p.Config.Database != "" || !p.HasTables() {
		return nil, nil
	}
	started := time.Now()
	codes, err := adapter.Codes(p)
	if err != nil {
		return nil, err
	}
	built := p.Path(project.Output, project.DataFile)
	kept, err := adapter.Kept(built)
	if err != nil {
		kept = nil // a copy that cannot be read is no copy
	}
	var copied, called []string
	for name, code := range codes {
		if kept[name] == code {
			copied = append(copied, name)
		} else {
			called = append(called, name)
		}
	}
	slices.Sort(copied)
	slices.Sort(called)
	if len(copied) > 0 {
		if err := adapter.Copy(built, p.Data()); err != nil {
			return nil, err
		}
	}
	report := &adapter.Report{}
	switch {
	case len(called) > 0:
		options := adapter.Options{DropGone: true, Log: c.stderr}
		if len(copied) > 0 {
			options.Tables = called
		}
		if report, err = adapter.Sync(p, options); err != nil {
			return nil, err
		}
	default:
		// The copy may hold tables whose files are gone.
		if report.Dropped, err = adapter.Drop(p); err != nil {
			return nil, err
		}
	}
	report.Copied = copied
	report.Time = float64(time.Since(started).Microseconds()) / 1000
	return report, nil
}

// dataEdited tells whether a file of data/ is not what it was: the code of
// a table, the code the tables share, or a file they read.
func (c *command) dataEdited(before, after snapshot) bool {
	dir := c.project.Path(project.Tables) + string(filepath.Separator)
	for path, now := range after {
		if !strings.HasPrefix(path, dir) {
			continue
		}
		was, known := before[path]
		if !known || was.size != now.size || was.changed != now.changed ||
			was.sum != nil && now.sum != nil && *was.sum != *now.sum {
			return true
		}
	}
	for path := range before {
		if _, there := after[path]; strings.HasPrefix(path, dir) && !there {
			return true
		}
	}
	return false
}

// retake calls the tables whose code is no longer the code that gave their
// rows, all() of each, and drops the tables whose files are gone: an edit of
// data/ is an edit of code, as one of src/ is. It returns nothing when no
// table has changed.
func (c *command) retake() (*adapter.Report, error) {
	p := c.project
	if p.Config.Database != "" || !p.HasTables() {
		return nil, nil
	}
	codes, err := adapter.Codes(p)
	if err != nil {
		return nil, err
	}
	kept, err := adapter.Kept(p.Data())
	if err != nil {
		return nil, err
	}
	var changed []string
	for name, code := range codes {
		if kept[name] != code {
			changed = append(changed, name)
		}
	}
	if len(changed) == 0 {
		dropped, err := adapter.Drop(p)
		if err != nil || len(dropped) == 0 {
			return nil, err
		}
		return &adapter.Report{Dropped: dropped}, nil
	}
	slices.Sort(changed)
	return adapter.Sync(p, adapter.Options{Tables: changed, DropGone: true, Log: c.stderr})
}

// pass is a taking of the data that development mode was asked for. Those
// who ask for the same while it waits to begin share it: asking often piles
// nothing up, and whoever asks gets data taken after the asking.
type pass struct {
	options adapter.Options
	done    chan struct{}
	synced  *adapter.Report
	report  *evaluate.Report
	err     error
}

// take asks for the data to be taken with the options, and returns the pass
// that will take it.
func (s *site) take(options adapter.Options) *pass {
	s.passes.Lock()
	defer s.passes.Unlock()
	if p := s.waiting; p != nil && sameOptions(p.options, options) {
		return p
	}
	p := &pass{options: options, done: make(chan struct{})}
	s.waiting = p
	go s.run(p)
	return p
}

// run takes the data of a pass when no other taking runs, and then brings
// the site up to date with it. While the tables give their rows, the site
// answers as it stands: a slow source holds up no status.
func (s *site) run(p *pass) {
	defer close(p.done)
	s.taking.Lock()
	s.passes.Lock()
	if s.waiting == p {
		s.waiting = nil // whoever asks from now on asks for another
	}
	s.passes.Unlock()
	s.mu.Lock()
	closed := s.closed
	s.mu.Unlock()
	if closed {
		s.taking.Unlock()
		p.err = errClosed
		return
	}
	options := p.options
	options.Log = s.c.stderr
	p.synced, p.err = adapter.Sync(s.c.project, options)
	s.taking.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.took(p.synced, p.err)
	if p.err != nil {
		return
	}
	p.report, p.err = s.bring()
}

// sameOptions tells whether two passes take the same.
func sameOptions(a, b adapter.Options) bool {
	tables := func(names []string) []string {
		names = slices.Clone(names)
		slices.Sort(names)
		return slices.Compact(names)
	}
	return a.Since == b.Since && a.AllowRemoval == b.AllowRemoval && slices.Equal(tables(a.Tables), tables(b.Tables))
}

// serveUpdate takes the data again, as update does for the site that is
// built, and brings the site of development mode up to date with it: POST
// at updatePath, with ?since=, ?table= and ?allow-removal as update takes
// -since, -table and -allow-removal. It answers with an updateAnswer as
// JSON, with the status 500 when something stopped it.
func (s *site) serveUpdate(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "the data is taken again with POST", http.StatusMethodNotAllowed)
		return
	}
	query := r.URL.Query()
	options := adapter.Options{Since: query.Get("since")}
	for _, names := range query["table"] {
		for _, name := range strings.Split(names, ",") {
			if name = strings.TrimSpace(name); name != "" {
				options.Tables = append(options.Tables, name)
			}
		}
	}
	if values, given := query["allow-removal"]; given {
		options.AllowRemoval = values[0] != "0" && values[0] != "false"
	}
	var answer updateAnswer
	status := http.StatusOK
	if _, err := adapter.ParseSince(options.Since); options.Since != "" && err != nil {
		answer.Errors, status = problems(err), http.StatusBadRequest
	} else {
		p := s.take(options)
		select {
		case <-p.done:
		case <-r.Context().Done():
			return // the data is taken all the same; whoever asked has left
		}
		answer = updateAnswer{Report: p.report, Sync: p.synced, Errors: problems(p.err)}
		if p.err != nil {
			status = http.StatusInternalServerError
		}
	}
	if len(answer.Errors) == 0 {
		answer.Errors = nil
	}
	var body bytes.Buffer
	encoder := json.NewEncoder(&body)
	encoder.SetEscapeHTML(false) // read by programs, never put into a page
	if err := encoder.Encode(answer); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	header := w.Header()
	header.Set("Content-Type", "application/json")
	header.Set("Cache-Control", "no-store")
	header.Set(devHeader, id)
	w.WriteHeader(status)
	w.Write(body.Bytes())
}

// updateDev asks the development mode that runs for the project to take the
// data again, as update does for the site that is built, and tells what
// came of it. The site that is built stays as it is.
func (c *command) updateDev() error {
	if c.check {
		return errors.New("shugo update -dev does not take -check: development mode computes what the data reaches")
	}
	if c.since != "" {
		if _, err := adapter.ParseSince(c.since); err != nil {
			return err
		}
	}
	note, found := c.devNote()
	if !found {
		return errors.New("development mode does not run for the project: start it with shugo dev")
	}
	query := url.Values{}
	if c.since != "" {
		query.Set("since", c.since)
	}
	if len(c.tables) > 0 {
		query.Set("table", strings.Join(c.tables, ","))
	}
	if c.allowRemoval {
		query.Set("allow-removal", "1")
	}
	address := url.URL{Scheme: "http", Host: note.Address, Path: updatePath, RawQuery: query.Encode()}
	response, err := devClient.Post(address.String(), "", nil)
	if err != nil {
		return fmt.Errorf("development mode does not answer at %s: %w", note.Address, err)
	}
	defer response.Body.Close()
	var answer updateAnswer
	if response.Header.Get(devHeader) != note.ID || json.NewDecoder(response.Body).Decode(&answer) != nil {
		return fmt.Errorf("development mode does not answer at %s", note.Address)
	}
	if c.json {
		encoder := json.NewEncoder(c.stdout)
		encoder.SetIndent("", "  ")
		encoder.SetEscapeHTML(false) // read by programs, never put into a page
		if err := encoder.Encode(answer); err != nil {
			return err
		}
	} else {
		c.tell(answer.Sync)
		for _, p := range answer.Errors {
			fmt.Fprint(c.stderr, "error: "+c.described(p))
		}
		switch {
		case len(answer.Errors) > 0:
		case answer.Report == nil:
			fmt.Fprintln(c.stdout, "development mode had nothing to compute: its site shows this data already")
		default:
			fmt.Fprintln(c.stdout, summary("updated development mode", answer.Report))
		}
	}
	if len(answer.Errors) > 0 {
		return errShown
	}
	return nil
}
