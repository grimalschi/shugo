package server

import (
	"bytes"
	"compress/gzip"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/grimalschi/shugo/internal/onlyread"
	"github.com/grimalschi/shugo/internal/skeleton"
	"github.com/grimalschi/shugo/internal/store"
)

func TestCompiledAssetNames(t *testing.T) {
	for address, want := range map[string]string{
		"/_assets/a.css":                            "a.css",
		"/_assets/spa/admin/app.js":                 "spa/admin/app.js",
		"/_assets/spa/labs~2fcaf~c3~a9/logo%20.svg": "spa/labs~2fcaf~c3~a9/logo .svg",
		"/_assets/spa/admin/":                       "",
		"/_assets/SPA/admin/app.js":                 "",
		"/_assets/spa/Admin/app.js":                 "",
		"/_assets/spa/%61dmin/app.js":               "",
		"/_assets/spa/./admin/app.js":               "",
	} {
		u, err := url.Parse(address)
		if err != nil {
			t.Fatal(err)
		}
		if got := compiledAssetName(u); got != want {
			t.Errorf("%s: got %q, want %q", address, got, want)
		}
	}
}

// Files are served from the folder of the site, and only from it.
func TestFilesOfTheSite(t *testing.T) {
	other := t.TempDir()
	root := filepath.Join(other, "site")
	public, assets := filepath.Join(root, "public"), filepath.Join(root, "_build", "assets")
	put := func(name, text string) {
		path := filepath.Join(public, name)
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("a.txt", strings.Repeat("plain text ", 400))
	put("pic.bin", "0123456789")
	put("sub/index.html", "<p>an index</p>")
	put("../_build/assets/a.css", "a{}")
	put("../README.txt", "of the site itself")
	os.WriteFile(filepath.Join(other, "secret.txt"), []byte("a secret of another site"), 0o644)
	os.Symlink("../../secret.txt", filepath.Join(public, "out.txt"))
	os.Symlink("/etc/hostname", filepath.Join(public, "host.txt"))
	os.Symlink("a.txt", filepath.Join(public, "in.txt"))
	os.Symlink("../README.txt", filepath.Join(public, "readme.txt"))
	os.Symlink("../..", filepath.Join(public, "up"))
	os.Symlink("../../../secret.txt", filepath.Join(assets, "out.txt"))
	syscall.Mkfifo(filepath.Join(public, "pipe.txt"), 0o644)

	st, err := store.Open(filepath.Join(root, "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	db, err := sql.Open("sqlite", filepath.Join(root, "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(skeleton.Site{Version: skeleton.Version, Routes: []skeleton.Route{{Pattern: "/"}}})
	if _, err := db.Exec("INSERT INTO meta (name, value) VALUES ('build', 'b'), ('site', ?)", raw); err != nil {
		t.Fatal(err)
	}
	db.Close()
	s := &Server{Pages: NewPages(st), Root: root, Failed: func(err error) { t.Log(err) }}
	ts := httptest.NewServer(s)
	defer ts.Close()
	client := &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{DisableCompression: true}}
	get := func(path string, headers ...string) *http.Response {
		t.Helper()
		r, _ := http.NewRequest("GET", ts.URL+path, nil)
		for i := 0; i+1 < len(headers); i += 2 {
			r.Header.Set(headers[i], headers[i+1])
		}
		resp, err := client.Do(r)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		return resp
	}
	body := func(r *http.Response) string {
		defer r.Body.Close()
		b, _ := io.ReadAll(r.Body)
		return string(b)
	}

	if r := get("/a.txt"); r.StatusCode != 200 || !strings.HasPrefix(body(r), "plain text") || !strings.HasPrefix(r.Header.Get("Content-Type"), "text/plain") {
		t.Errorf("a file: %d", r.StatusCode)
	}
	if r := get("/in.txt"); r.StatusCode != 200 || !strings.HasPrefix(body(r), "plain text") {
		t.Errorf("a link inside the folder: %d", r.StatusCode)
	}
	if r := get("/readme.txt"); r.StatusCode != 200 || body(r) != "of the site itself" {
		t.Errorf("a link to another folder of the site: %d", r.StatusCode)
	}
	if r := get("/_assets/a.css"); r.StatusCode != 200 || body(r) != "a{}" || !strings.Contains(r.Header.Get("Cache-Control"), "immutable") {
		t.Errorf("an asset: %d", r.StatusCode)
	}
	nothing := func(paths ...string) {
		t.Helper()
		for _, path := range paths {
			r := get(path)
			if text := body(r); r.StatusCode != http.StatusNotFound || strings.Contains(text, "a secret") || strings.Contains(r.Header.Get("Cache-Control"), "immutable") {
				t.Errorf("%s: %d %q", path, r.StatusCode, text)
			}
		}
	}
	nothing("/out.txt", "/host.txt", "/up/secret.txt", "/../secret.txt", "/../README.txt", "/..%2fREADME.txt", "/pipe.txt", "/sub", "/none.txt", "/", "/a%00.txt",
		"/_assets/out.txt", "/_assets/none.css", "/_assets/", "/_assets/../README.txt", "/_assets/..%2f..%2fREADME.txt")

	// A text file goes compressed, and everything else as a file does.
	r := get("/a.txt", "Accept-Encoding", "gzip")
	if r.Header.Get("Content-Encoding") != "gzip" {
		t.Error("a text file is not compressed")
	}
	if z, err := gzip.NewReader(r.Body); err != nil {
		t.Error(err)
	} else if text, _ := io.ReadAll(z); !bytes.HasPrefix(text, []byte("plain text")) {
		t.Errorf("a compressed file: %.20q", text)
	}
	if r := get("/pic.bin", "Range", "bytes=2-4"); r.StatusCode != 206 || body(r) != "234" {
		t.Errorf("a part of a file: %d", r.StatusCode)
	}
	modified := get("/pic.bin").Header.Get("Last-Modified")
	if r := get("/pic.bin", "If-Modified-Since", modified); r.StatusCode != 304 {
		t.Errorf("a file that has not changed: %d", r.StatusCode)
	}
	if r := get("/sub/index.html"); r.StatusCode != 301 || r.Header.Get("Location") != "/sub/" {
		t.Errorf("an index: %d %q", r.StatusCode, r.Header.Get("Location"))
	}

	// The folders themselves may be links, and lead out no more than a file does.
	for _, folder := range []string{public, assets, filepath.Join(root, "_build")} {
		os.Rename(folder, folder+".old")
		os.Symlink(other, folder)
	}
	nothing("/secret.txt", "/_assets/secret.txt", "/a.txt", "/_assets/a.css")
	os.Remove(public)
	os.Symlink("public.old", public)
	if r := get("/a.txt"); r.StatusCode != 200 {
		t.Errorf("a link to a folder of the site: %d", r.StatusCode)
	}

	// A server without a folder has no files.
	s.Root = ""
	nothing("/a.txt", "/_assets/a.css")
}

// A file that grows while it is served is served as long as it was.
func TestFileThatGrows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.txt")
	if err := os.WriteFile(path, bytes.Repeat([]byte("a"), 2000), 0o644); err != nil {
		t.Fatal(err)
	}
	file, err := onlyread.Open(filepath.Dir(path), "a.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := os.WriteFile(path, bytes.Repeat([]byte("a"), 100_000), 0o644); err != nil {
		t.Fatal(err)
	}
	w, r := httptest.NewRecorder(), httptest.NewRequest("GET", "/a.txt", nil)
	r.Header.Set("Accept-Encoding", "gzip")
	serveFile(w, r, file)
	z, err := gzip.NewReader(w.Body)
	if err != nil {
		t.Fatal(err)
	}
	if text, err := io.ReadAll(z); err != nil || string(text) != strings.Repeat("a", 2000) {
		t.Errorf("%d bytes, %v", len(text), err)
	}
}

// A store that is being written makes visitors come again.
func TestBusyStore(t *testing.T) {
	var told []error
	s := &Server{Failed: func(err error) { told = append(told, err) }}
	w := httptest.NewRecorder()
	s.fail(w, store.ErrBusy)
	if w.Code != http.StatusServiceUnavailable || w.Header().Get("Retry-After") == "" || len(told) != 1 {
		t.Errorf("%d %q, told %v", w.Code, w.Header().Get("Retry-After"), told)
	}
}
