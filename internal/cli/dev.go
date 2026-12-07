package cli

import (
	"crypto/rand"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/fsnotify/fsnotify"

	"github.com/grimalschi/shugo/internal/evaluate"
	"github.com/grimalschi/shugo/internal/project"
	"github.com/grimalschi/shugo/internal/server"
)

// dev keeps a site of its own in project.Dev, shows it, and brings it up to
// date whenever a file of the project changes. A change of the project
// compiles it again and computes every page. A change of the data computes
// only what read the rows that changed. Pages open in a browser reload
// themselves. The data of the tables of data/ is a copy of its own: taken
// when development mode starts, again for a table whose code changes, and
// otherwise when it is asked to at updatePath. At statusPath it answers how
// the site stands, as `shugo status` tells it, once the site is up to date
// with the files and the data as they are when asked. The site that is
// built, in project.Output, it leaves as it is.
func (c *command) dev() error {
	st, err := c.open()
	if err != nil {
		return err
	}
	defer st.Close()
	// Updates are told from other goroutines than the one that tells where
	// the site is.
	var printing sync.Mutex
	c.stdout, c.stderr = &locked{&printing, c.stdout}, &locked{&printing, c.stderr}
	s := c.newSite(st)
	defer func() {
		// Stopped by its caller, which goes on running, dev lets an update
		// under way end. Stopped by a signal, it does not wait: the process
		// ends, and the project's code with it.
		if c.ctx.Err() != nil {
			s.close()
		}
	}()
	live := &server.Live{}
	pages := server.NewPages(st)
	pages.Mounts = map[string]string{"body": server.LiveScript}

	ctx, stop := signal.NotifyContext(c.ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	// A mistake in the project is not the end of development: it is
	// printed, and the last good site stays up until the next change.
	s.updated = func(report *evaluate.Report, err error) {
		switch {
		case ctx.Err() != nil:
			// Stopped: an interrupt stops the project's code too, and
			// what the update says of it is no news.
		case err != nil:
			c.report(err)
		default:
			c.print(report, func() string { return summary(verb(report), report) })
			live.Reload()
		}
	}

	// The files are watched from the start: a change made during the first
	// update is seen.
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}
	defer watcher.Close()
	if err := watch(watcher, c.project.Root); err != nil {
		return err
	}
	// A database that another program writes is watched, also when it lies
	// in a folder that is not. The copy of the data of data/ changes only
	// when development mode takes the data itself.
	if path := c.project.Data(); path != "" && c.project.Config.Database != "" && ignored(filepath.Dir(path)) {
		watcher.Add(filepath.Dir(path))
	}
	// The updates run apart from the watcher, which meanwhile notes the
	// changes as they come.
	asked := make(chan struct{}, 1)
	go func() {
		for {
			select {
			case <-asked:
				s.update()
			case <-ctx.Done():
				return
			}
		}
	}()
	go func() {
		// Editors write a file in several steps; wait until they are done.
		var settle <-chan time.Time
		for {
			select {
			case event, open := <-watcher.Events:
				if !open {
					return
				}
				if (ignored(event.Name) && !c.isData(event.Name)) || c.writesTo(event.Name) {
					continue
				}
				if event.Has(fsnotify.Create) {
					watch(watcher, event.Name) // a new folder
				}
				settle = time.After(80 * time.Millisecond)
			case <-settle:
				settle = nil
				// The update tells whether anything has changed: Shugo
				// writes to the data database itself, it makes an index, it
				// drops the lines of the journal it has read. Only what the
				// journal has not told yet is a change of the data.
				select {
				case asked <- struct{}{}:
				default: // an update is asked for already
				}
			case err, open := <-watcher.Errors:
				if !open {
					return
				}
				fmt.Fprintln(c.stderr, "error: watching files:", err)
			}
		}
	}()

	// Development mode listens and tells status where from the start, so
	// that status asks it rather than computing the site beside it. Until
	// the first update ends, every request waits: the store may hold the
	// site of another state of the project.
	site := &server.Server{Pages: pages, Live: live, Inject: c.inject}
	defer c.equip(site)()
	listener, err := net.Listen("tcp", c.addr)
	if err != nil {
		return err
	}
	site.Origin = c.servedOrigin(listener.Addr())
	id := rand.Text()
	if err := c.note(listener.Addr(), id); err != nil {
		listener.Close()
		return err
	}
	defer c.forget(id)
	ready := make(chan struct{})
	answer := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-ready:
		case <-r.Context().Done():
			return
		}
		if r.URL.Path == statusPath {
			s.serveStatus(w, r, id)
			return
		}
		if r.URL.Path == updatePath {
			s.serveUpdate(w, r, id)
			return
		}
		site.ServeHTTP(w, r)
	})}
	go func() {
		<-ctx.Done()
		answer.Close()
	}()
	served := make(chan error, 1)
	go func() { served <- answer.Serve(listener) }()

	first := make(chan struct{})
	go func() {
		// Development mode starts with data of its own: see takeData.
		s.takeData()
		s.update()
		close(first)
	}()
	select {
	case <-first:
	case <-ctx.Done():
		return nil
	}
	close(ready)
	fmt.Fprintf(c.stdout, "the site is at http://%s\n", listener.Addr())
	if err := <-served; ctx.Err() == nil {
		return err
	}
	return nil
}

// locked is a writer that is written to by one goroutine at a time.
type locked struct {
	mu *sync.Mutex
	w  io.Writer
}

func (l *locked) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

// isData tells whether a file is the data database of the project, or one
// of the files SQLite keeps beside it.
func (c *command) isData(path string) bool {
	database := c.project.Data()
	if database == "" {
		return false
	}
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		if path == database+suffix {
			return true
		}
	}
	return false
}

// writes tells whether the command itself writes to a file: its output
// may be sent to a file inside the project, and every build would then set
// off the next one.
func (c *command) writes(file os.FileInfo) bool {
	for _, output := range c.outputs {
		if os.SameFile(file, output) {
			return true
		}
	}
	return false
}

// writesTo is writes for a file by its path.
func (c *command) writesTo(path string) bool {
	file, err := os.Stat(path)
	return err == nil && c.writes(file)
}

// watch watches a folder and every folder inside it.
func watch(watcher *fsnotify.Watcher, root string) error {
	return filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.IsDir() {
			return nil // a file, or something that vanished meanwhile
		}
		if path != root && ignored(path) {
			return filepath.SkipDir
		}
		return watcher.Add(path)
	})
}

// ignored tells whether a path is not a source of the project: what the
// framework writes itself, installed packages and hidden files.
func ignored(path string) bool {
	name := filepath.Base(path)
	slashed := filepath.ToSlash(path)
	return name == project.Output || name == project.Dev || name == "node_modules" || strings.HasPrefix(name, ".") ||
		strings.Contains(slashed, "/"+project.Output+"/") || strings.Contains(slashed, "/"+project.Dev+"/")
}
