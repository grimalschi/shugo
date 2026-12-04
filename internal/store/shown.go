package store

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/grimalschi/shugo/internal/onlyread"
)

// A store that is shown is read where it lies, and nothing beside it: SQLite
// keeps other files with it and takes locks, and writes into those files even
// when it only reads, which harms an update that runs in another sandbox. An
// update puts everything into the file of the store when it ends.
//
// The file changes then, page after page, so what is read meanwhile is not one
// state. It is opened when it has not changed for a moment, and what is read
// counts if it has not changed since it was opened. The time of a file moves in
// steps of a few milliseconds, which the moment covers: a change while it is
// read makes the file younger by the moment, less a step.

// quiet is how long a file must not have changed before it is opened.
const quiet = 50 * time.Millisecond

// patience is how long a reading waits for a file that keeps changing.
const patience = 2 * time.Second

// ErrBusy tells that the file of the store has been changing for too long.
var ErrBusy = errors.New("the store is being written")

// errFormat tells that a store is not one of this version of Shugo.
var errFormat = errors.New("the site store has an incompatible format")

// shown is a store that is shown.
type shown struct {
	folder, name string

	opening sync.Mutex // held while the file is opened
	mu      sync.Mutex
	now     *generation // none when its file has changed
	looked  time.Time   // when it was last looked whether its file is in place
}

// generation is one state of the file, and the connections that read it.
type generation struct {
	file  *onlyread.File
	store *Store
	users int
	over  bool
}

// OpenShown opens the store that lies in a folder for showing it. Nothing is
// looked at before the first View.
func OpenShown(folder, name string) *Store {
	return &Store{shown: &shown{folder: folder, name: name}}
}

// view is View for a store that is shown. Whether the file has changed is asked
// once, after it was read: that tells of every change since it was opened.
func (s *shown) view(longest int, read func(*View) error) error {
	for end := time.Now().Add(patience); ; {
		g, err := s.take(longest, end)
		if err != nil {
			return err
		}
		err = g.store.View(read)
		changed := g.file.Changed()
		s.release(g, changed)
		if !changed {
			return err
		}
		if time.Now().After(end) {
			return ErrBusy
		}
	}
}

// take takes the state there is, and opens the file if there is none.
func (s *shown) take(longest int, end time.Time) (*generation, error) {
	if g := s.use(); g != nil {
		return g, nil
	}
	s.opening.Lock()
	defer s.opening.Unlock()
	if g := s.use(); g != nil {
		return g, nil // opened by another meanwhile
	}
	g, err := s.open(longest, end)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.now, s.looked = g, time.Now()
	return g, nil
}

// use takes the state there is. Now and then it looks whether its file is in
// place: another may have been put there, and the file itself does not tell.
func (s *shown) use() *generation {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.now != nil && time.Since(s.looked) > quiet {
		if s.looked = time.Now(); s.now.file.Replaced() {
			s.giveUp(s.now)
		}
	}
	if s.now != nil {
		s.now.users++
	}
	return s.now
}

// open opens the file when it is quiet.
func (s *shown) open(longest int, end time.Time) (*generation, error) {
	for {
		file, err := onlyread.Open(s.folder, s.name)
		if err != nil {
			return nil, err
		}
		if file.Quiet() >= quiet {
			db, err := file.SQLite(checkSchema)
			if err == nil {
				inner := &Store{read: db, longest: longest, used: make(chan struct{}, readers())}
				return &generation{file: file, store: inner, users: 1}, nil
			}
			if !file.Changed() {
				file.Close()
				return nil, err
			}
		}
		file.Close()
		if time.Now().After(end) {
			return nil, ErrBusy
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// release gives a state back, and gives it up if its file has changed.
func (s *shown) release(g *generation, changed bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	g.users--
	if changed || g.over {
		s.giveUp(g)
	}
}

// giveUp gives a state to nobody any more, and closes it when nobody uses it.
func (s *shown) giveUp(g *generation) {
	if g.over = true; s.now == g {
		s.now = nil
	}
	if g.users == 0 {
		g.close()
	}
}

func (g *generation) close() error { return errors.Join(g.store.closeReaders(), g.file.Close()) }

// close closes the store.
func (s *shown) close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.now == nil {
		return nil
	}
	g := s.now
	s.now = nil
	return g.close()
}

// The schema of a store as SQLite keeps it.
var (
	ownSchema     []string
	ownSchemaOnce sync.Once
	ownSchemaErr  error
)

// checkSchema takes the schema that Shugo makes and no other, statement for
// statement: a view, a trigger and a generated column run SQL when the file is
// read, and what is in the statement of an ordinary table changes how it reads.
func checkSchema(entries []onlyread.Entry) error {
	ownSchemaOnce.Do(func() { ownSchema, ownSchemaErr = schemaOf(schema) })
	if ownSchemaErr != nil {
		return ownSchemaErr
	}
	if !slices.Equal(schemaLines(entries), ownSchema) {
		return fmt.Errorf("%w; run `shugo build` with this version of Shugo", errFormat)
	}
	return nil
}

func schemaLines(entries []onlyread.Entry) []string {
	lines := make([]string, len(entries))
	for i, e := range entries {
		lines[i] = strings.Join([]string{e.Type, e.Name, e.Table, e.SQL}, "\x00")
	}
	slices.Sort(lines)
	return lines
}

// schemaOf makes the schema of a statement in memory.
func schemaOf(statements string) ([]string, error) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return nil, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(statements); err != nil {
		return nil, err
	}
	rows, err := db.Query("SELECT type, name, tbl_name, coalesce(sql, '') FROM sqlite_schema")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var entries []onlyread.Entry
	for rows.Next() {
		var e onlyread.Entry
		if err := rows.Scan(&e.Type, &e.Name, &e.Table, &e.SQL); err != nil {
			return nil, err
		}
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		return nil, fmt.Errorf("no schema")
	}
	return schemaLines(entries), nil
}
