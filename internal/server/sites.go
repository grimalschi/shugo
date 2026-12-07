package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/fsnotify/fsnotify"
	"github.com/grimalschi/shugo/internal/render"
)

// Sites serves the published projects listed in a configuration file.
type Sites struct {
	config  string
	failed  func(error)
	watcher *fsnotify.Watcher
	done    chan struct{}

	mu     sync.RWMutex
	byHost map[string]hostedSite
	// Only the configuration watcher changes the projects after startup.
	projects map[string]*hostedProject
	retired  sync.WaitGroup
}

type hostedSite struct {
	project     *hostedProject // nil when the host has no available release
	publication render.Publication
}

type hostedProject struct {
	server   *Server
	release  func()
	requests sync.WaitGroup
}

// OpenSites loads the configuration and watches its directory for edits.
func OpenSites(path string, failed func(error)) (*Sites, error) {
	config, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	if err := watcher.Add(filepath.Dir(config)); err != nil {
		watcher.Close()
		return nil, err
	}
	s := &Sites{config: config, failed: failed, watcher: watcher, done: make(chan struct{})}
	if err := s.reload(); err != nil {
		watcher.Close()
		return nil, fmt.Errorf("%s: %w", config, err)
	}
	go s.watch()
	return s, nil
}

func (s *Sites) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	host := hostname(r.Host)
	s.mu.RLock()
	site, configured := s.byHost[host]
	project := site.project
	if project != nil {
		project.requests.Add(1)
	}
	s.mu.RUnlock()
	switch {
	case !configured:
		http.NotFound(w, r)
		return
	case project == nil:
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, "site unavailable", http.StatusServiceUnavailable)
		return
	}
	defer project.requests.Done()
	project.server.serveHTTP(w, r, site.publication)
}

// Close stops watching the configuration and closes the projects once their
// requests have finished.
func (s *Sites) Close() {
	s.watcher.Close()
	<-s.done
	s.mu.Lock()
	s.byHost = nil
	s.mu.Unlock()
	for _, project := range s.projects {
		project.close()
	}
	s.retired.Wait()
}

func (s *Sites) watch() {
	defer close(s.done)
	var settle <-chan time.Time
	for {
		select {
		case event, ok := <-s.watcher.Events:
			if !ok {
				return
			}
			if event.Name == s.config && event.Op&(fsnotify.Create|fsnotify.Write|fsnotify.Remove|fsnotify.Rename) != 0 {
				settle = time.After(80 * time.Millisecond)
			}
		case <-settle:
			settle = nil
			if err := s.reload(); err != nil && s.failed != nil {
				s.failed(fmt.Errorf("reload %s: %w", s.config, err))
			}
		case err, ok := <-s.watcher.Errors:
			if !ok {
				return
			}
			if s.failed != nil {
				s.failed(fmt.Errorf("watch %s: %w", s.config, err))
			}
			if errors.Is(err, fsnotify.ErrEventOverflow) {
				settle = time.After(80 * time.Millisecond)
			}
		}
	}
}

type siteBinding struct {
	folder      string
	host        string
	publication render.Publication
}

// ReadDevelopmentConfig reads a site and its publication settings for dev.
func ReadDevelopmentConfig(filename string) (string, render.Publication, error) {
	sites, err := readSiteConfig(filename)
	if err != nil {
		return "", render.Publication{}, err
	}
	if len(sites) != 1 {
		return "", render.Publication{}, errors.New("development configuration must contain exactly one site")
	}
	return sites[0].folder, sites[0].publication, nil
}

func readSiteConfig(filename string) ([]siteBinding, error) {
	file, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	var config struct {
		Sites []struct {
			Site   string             `json:"site"`
			Folder string             `json:"folder"`
			Origin *string            `json:"origin"`
			Inject []render.Injection `json:"inject"`
		} `json:"sites"`
	}
	decoder := json.NewDecoder(file)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&config); err != nil {
		return nil, err
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); err != io.EOF {
		return nil, errors.New("expected one JSON object")
	}
	if config.Sites == nil {
		return nil, errors.New("expected a sites array")
	}

	bindings := make([]siteBinding, 0, len(config.Sites))
	seen := make(map[string]bool, len(config.Sites))
	for i, entry := range config.Sites {
		origin, host, err := parseOrigin(entry.Site)
		if err != nil || !strings.HasPrefix(origin, "http://") {
			return nil, fmt.Errorf("site %d: site must be an http:// address with only a host and optional port", i+1)
		}
		if seen[host] {
			return nil, fmt.Errorf("site %d: duplicate host %q", i+1, host)
		}
		if entry.Origin != nil {
			origin, err = ParseOrigin(*entry.Origin)
			if err != nil {
				return nil, fmt.Errorf("site %d (%s): %w", i+1, host, err)
			}
		}
		if strings.TrimSpace(entry.Folder) == "" {
			return nil, fmt.Errorf("site %d (%s): folder is required", i+1, host)
		}
		for j, injection := range entry.Inject {
			route := injection.Route
			if route != "*" && (!strings.HasPrefix(route, "/") || path.Clean(route) != route ||
				strings.IndexFunc(route, unicode.IsControl) >= 0) {
				return nil, fmt.Errorf("site %d (%s): inject rule %d: route must be * or a canonical route pattern", i+1, host, j+1)
			}
			if injection.Head == "" && injection.Body == "" {
				return nil, fmt.Errorf("site %d (%s): inject rule %d: head or body must contain markup", i+1, host, j+1)
			}
		}
		folder := entry.Folder
		if !filepath.IsAbs(folder) {
			folder = filepath.Join(filepath.Dir(filename), folder)
		}
		bindings = append(bindings, siteBinding{
			folder:      filepath.Clean(folder),
			host:        host,
			publication: render.Publication{Origin: origin, Inject: entry.Inject},
		})
		seen[host] = true
	}
	return bindings, nil
}

// ParseOrigin validates a public HTTP or HTTPS origin and removes a trailing slash.
func ParseOrigin(raw string) (string, error) {
	origin, _, err := parseOrigin(raw)
	return origin, err
}

func parseOrigin(raw string) (origin, host string, err error) {
	address, err := url.Parse(raw)
	if err == nil && (address.Scheme == "http" || address.Scheme == "https") && address.User == nil &&
		!address.ForceQuery && address.RawQuery == "" && !strings.Contains(raw, "#") &&
		(address.EscapedPath() == "" || address.EscapedPath() == "/") {
		if host = hostname(address.Host); host != "" {
			return address.Scheme + "://" + address.Host, host, nil
		}
	}
	return "", "", errors.New("origin must be an http:// or https:// address with only a host and optional port")
}

// hostname uses the same host key for configured addresses and requests.
func hostname(authority string) string {
	host := authority
	bracketed := strings.HasPrefix(host, "[")
	if strings.Contains(authority, ":") {
		name, port, err := net.SplitHostPort(authority)
		switch {
		case err == nil:
			if _, err := strconv.ParseUint(port, 10, 16); err != nil {
				return ""
			}
			host = name
		case bracketed && strings.HasSuffix(host, "]"):
			host = host[1 : len(host)-1]
		default:
			return ""
		}
	}
	if bracketed {
		if ip, err := netip.ParseAddr(host); err == nil && ip.Is6() && ip.Zone() == "" {
			return ip.String()
		}
		return ""
	}
	host = strings.TrimSuffix(host, ".")
	if len(host) > 253 {
		return ""
	}
	for label := range strings.SplitSeq(host, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return ""
		}
		for _, char := range label {
			if (char < 'a' || char > 'z') && (char < 'A' || char > 'Z') && (char < '0' || char > '9') && char != '-' {
				return ""
			}
		}
	}
	return strings.ToLower(host)
}

// reload applies a valid configuration, keeping the previous release of a host
// if its replacement cannot be opened.
func (s *Sites) reload() error {
	bindings, err := readSiteConfig(s.config)
	if err != nil {
		return err
	}
	type checkedProject struct {
		project *hostedProject
		err     error
	}
	checked := make(map[string]checkedProject, len(bindings))
	resolve := func(folder string) (*hostedProject, error) {
		if result, ok := checked[folder]; ok {
			return result.project, result.err
		}
		project := s.projects[folder]
		var err error
		if project == nil {
			project, err = s.openProject(folder)
		} else if err = project.server.Pages.Ready(); err != nil {
			project = nil
		}
		checked[folder] = checkedProject{project, err}
		return project, err
	}

	byHost := make(map[string]hostedSite, len(bindings))
	projects := make(map[string]*hostedProject, len(bindings))
	var failures []error
	for _, binding := range bindings {
		project := s.byHost[binding.host].project
		if project == nil || project.server.Root != binding.folder {
			candidate, err := resolve(binding.folder)
			if err != nil {
				failures = append(failures, fmt.Errorf("%s: site %s (%s): %w", s.config, binding.host, binding.folder, err))
			} else {
				project = candidate
			}
		}
		byHost[binding.host] = hostedSite{project: project, publication: binding.publication}
		if project != nil {
			projects[project.server.Root] = project
		}
	}

	s.mu.Lock()
	s.byHost = byHost
	s.mu.Unlock()
	for folder, project := range s.projects {
		if projects[folder] == nil {
			s.retired.Go(project.close)
		}
	}
	s.projects = projects
	if s.failed != nil {
		for _, err := range failures {
			s.failed(err)
		}
	}
	return nil
}

func (s *Sites) openProject(folder string) (*hostedProject, error) {
	server, release, err := OpenPublished(folder)
	if err != nil {
		return nil, err
	}
	if s.failed != nil {
		server.Failed = func(err error) { s.failed(fmt.Errorf("project %s: %w", folder, err)) }
	}
	return &hostedProject{server: server, release: release}, nil
}

func (p *hostedProject) close() {
	p.requests.Wait()
	p.release()
}
