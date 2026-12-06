package test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/grimalschi/shugo/internal/cli"
	"github.com/grimalschi/shugo/internal/project"
	"github.com/grimalschi/shugo/internal/server"
)

func TestServeConfig(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"shop", "journal", "replacement"} {
		s := openSite(t, filepath.Join(dir, name))
		s.write("-- src/pages/index.svelte --\n<h1>" + name + "</h1>\n-- public/name.txt --\n" + name)
		s.build()
		if err := s.store.Close(); err != nil {
			t.Fatal(err)
		}
		if err := os.RemoveAll(filepath.Join(s.root, "src")); err != nil {
			t.Fatal(err)
		}
	}
	corrupt := filepath.Join(dir, "corrupt", project.Output)
	if err := os.MkdirAll(corrupt, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(corrupt, cli.Store), []byte("not a SQLite store"), 0o644); err != nil {
		t.Fatal(err)
	}

	config := filepath.Join(dir, "serve.json")
	write := func(contents string) {
		t.Helper()
		replacement := config + ".tmp"
		if err := os.WriteFile(replacement, []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(replacement, config); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"sites":[
		{"folder":"./shop","site":"http://shop.example.com","inject":[{"route":"*","head":"<!-- hosted shop -->"}]},
		{"folder":"./missing","site":"http://missing.example.org"},
		{"folder":"./corrupt","site":"http://broken.example.org"},
		{"folder":"./journal","site":"http://journal.example.net"}
	]}`)

	ctx, cancel := context.WithCancel(t.Context())
	stdout, stderr := make(serveLog, 8), make(serveLog, 8)
	done := make(chan struct{})
	var exit int
	go func() {
		exit = cli.Run(ctx, []string{"serve", "-addr", "127.0.0.1:0", "-config", config}, stdout, stderr)
		close(done)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
			if exit != 0 {
				t.Errorf("serve exited with status %d", exit)
			}
		case <-time.After(5 * time.Second):
			t.Error("serve did not stop")
		}
	})

	var address string
	select {
	case line := <-stdout:
		address = strings.TrimSpace(strings.TrimPrefix(line, "the site is at "))
	case <-done:
		t.Fatalf("serve ended before listening: status %d", exit)
	case <-time.After(5 * time.Second):
		t.Fatal("serve did not announce its listening address")
	}

	client := &http.Client{Timeout: time.Second}
	defer client.CloseIdleConnections()
	request := func(host, path string) (int, string) {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, address+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Host = host
		req.Header.Set("X-Forwarded-Host", "journal.example.net")
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		return res.StatusCode, string(body)
	}
	expect := func(host, path string, status int, contains string) {
		t.Helper()
		if got, body := request(host, path); got != status || !strings.Contains(body, contains) {
			t.Errorf("Host %s path %s: got %d %q, want %d with %q", host, path, got, body, status, contains)
		}
	}
	await := func(host, contains string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			status, body := request(host, "/")
			if status == http.StatusOK && strings.Contains(body, contains) {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("Host %s did not serve %q: got %d %q", host, contains, status, body)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	expectLog := func(parts ...string) {
		t.Helper()
		var log strings.Builder
		deadline := time.After(5 * time.Second)
		for _, part := range parts {
			for !strings.Contains(log.String(), part) {
				select {
				case line := <-stderr:
					log.WriteString(line)
				case <-deadline:
					t.Fatalf("Serve log did not contain %q: %s", part, log.String())
				}
			}
		}
	}

	expect("SHOP.example.com.:8080", "/", http.StatusOK, "<h1>shop</h1>")
	expect("shop.example.com", "/", http.StatusOK, "<!-- hosted shop -->")
	expect("journal.example.net", "/", http.StatusOK, "<h1>journal</h1>")
	expect("shop.example.com", "/name.txt", http.StatusOK, "shop")
	expect("journal.example.net", "/name.txt", http.StatusOK, "journal")
	expect("missing.example.org", "/", http.StatusServiceUnavailable, "")
	expect("broken.example.org", "/", http.StatusServiceUnavailable, "")
	expect("unknown.example.org", "/", http.StatusNotFound, "")
	expectLog("missing.example.org", filepath.Join(dir, "missing"), "broken.example.org", filepath.Join(dir, "corrupt"))

	write(`{"sites":[
		{"folder":"./shop","site":"http://store.example.com"}
	]}`)
	await("store.example.com", "<h1>shop</h1>")
	expect("shop.example.com", "/", http.StatusNotFound, "")
	expect("journal.example.net", "/", http.StatusNotFound, "")
	expect("missing.example.org", "/", http.StatusNotFound, "")
	expect("broken.example.org", "/", http.StatusNotFound, "")

	withReplacement := `{"sites":[
		{"folder":"./candidate","site":"http://store.example.com"},
		{"folder":"./journal","site":"http://journal.example.net"},
		{"folder":"./missing","site":"http://missing.example.org"}
	]}`
	write(withReplacement)
	await("journal.example.net", "<h1>journal</h1>")
	expect("store.example.com", "/", http.StatusOK, "<h1>shop</h1>")
	expect("store.example.com", "/name.txt", http.StatusOK, "shop")
	expect("missing.example.org", "/", http.StatusServiceUnavailable, "")
	expectLog("store.example.com", filepath.Join(dir, "candidate"), "missing.example.org", filepath.Join(dir, "missing"))

	if err := os.Rename(filepath.Join(dir, "replacement"), filepath.Join(dir, "candidate")); err != nil {
		t.Fatal(err)
	}
	write(withReplacement)
	await("store.example.com", "<h1>replacement</h1>")
	expect("store.example.com", "/name.txt", http.StatusOK, "replacement")
	expect("journal.example.net", "/", http.StatusOK, "<h1>journal</h1>")
	expectLog("missing.example.org", filepath.Join(dir, "missing"))

	write(`{"sites":[
		{"folder":"./candidate","site":"http://duplicate.example.com"},
		{"folder":"./journal","site":"http://duplicate.example.com"}
	]}`)
	expectLog("duplicate host", "duplicate.example.com")
	expect("store.example.com", "/", http.StatusOK, "<h1>replacement</h1>")
	expect("journal.example.net", "/", http.StatusOK, "<h1>journal</h1>")
	expect("duplicate.example.com", "/", http.StatusNotFound, "")
}

func TestServeConfigInject(t *testing.T) {
	s := newSite(t, `
-- shugo.json --
{"redirects":{"/admin/old":"/admin"}}
-- src/document.html --
<html><head>%shugo.head%</head><body>%shugo.body%</body></html>
-- src/pages/index.svelte --
<h1>Shop</h1>
-- src/pages/products/[id].svelte --
<script module>
export const getStaticPaths = () => [{ params: { id: "7" } }]
</script>
<h1>Shop product</h1>
-- src/pages/login.spa.svelte --
<h1>Login</h1>
-- src/pages/standalone.html.ts --
export function GET() { return "<html><head></head><body>File route</body></html>" }
-- src/pages/admin.spa/document.html --
<html><head>%shugo.head%</head><body data-surface="admin">%shugo.body%</body></html>
-- src/pages/admin.spa/index.svelte --
<h1>Admin</h1>
-- src/pages/admin.spa/products/[id].svelte --
<h1>Product</h1>
-- public/admin/report.html --
<h1>Report</h1>
`)
	s.build()
	if err := s.store.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(s.root, "src")); err != nil {
		t.Fatal(err)
	}

	config := filepath.Join(s.root, "serve.json")
	write := func(settings string) {
		t.Helper()
		contents := `{"sites":[
			{"folder":".","site":"http://admin.example", "origin":"https://shop.example"` + settings + `},
			{"folder":".","site":"http://shop.example", "origin":"https://shop.example"}
		]}`
		replacement := config + ".tmp"
		if err := os.WriteFile(replacement, []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(replacement, config); err != nil {
			t.Fatal(err)
		}
	}
	write(`,"inject":[
		{"route":"*","head":"<!-- inject first -->","body":"<!-- inject body -->"},
		{"route":"/admin","head":"<script src=\"/__creai/admin-navigation.js\"></script>","body":"<!-- inject admin -->"},
		{"route":"*","head":"<!-- inject last -->"},
		{"route":"/products/[id]","head":"<!-- inject product -->"},
		{"route":"/products/7","head":"<!-- unexpected -->"}
	]`)
	failures := make(chan error, 1)
	sites, err := server.OpenSites(config, func(err error) {
		select {
		case failures <- err:
		default:
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(sites.Close)

	request := func(host, path, tag string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "http://"+host+path, nil)
		if tag != "" {
			req.Header.Set("If-None-Match", tag)
		}
		res := httptest.NewRecorder()
		sites.ServeHTTP(res, req)
		return res
	}
	const (
		firstHead = `<!-- inject first -->`
		lastHead  = `<!-- inject last -->`
		adminTag  = `<script src="/__creai/admin-navigation.js"></script>`
		adminHead = firstHead + adminTag + lastHead
		otherHead = firstHead + lastHead
		otherBody = `<!-- inject body -->`
		adminBody = otherBody + `<!-- inject admin -->`
	)
	for _, test := range []struct {
		host, path             string
		status                 int
		headSuffix, bodySuffix string
	}{
		{"admin.example", "/admin", http.StatusOK, adminHead, adminBody},
		{"admin.example", "/admin/products/7", http.StatusOK, adminHead, adminBody},
		{"admin.example", "/admin/unknown", http.StatusNotFound, adminHead, adminBody},
		{"admin.example", "/admin/report.html", http.StatusOK, "", ""},
		{"admin.example", "/admin/old", http.StatusMovedPermanently, "", ""},
		{"admin.example", "/standalone.html", http.StatusOK, "", ""},
		{"admin.example", "/login", http.StatusOK, otherHead, otherBody},
		{"admin.example", "/", http.StatusOK, otherHead, otherBody},
		{"admin.example", "/products/7", http.StatusOK, otherHead + `<!-- inject product -->`, otherBody},
		{"shop.example", "/admin", http.StatusOK, "", ""},
	} {
		res := request(test.host, test.path, "")
		document := res.Body.String()
		hasGlobalHead := strings.Contains(document, firstHead)
		hasGlobalBody := strings.Contains(document, otherBody)
		if res.Code != test.status || strings.Contains(document, "<!-- unexpected -->") ||
			hasGlobalHead != (test.headSuffix != "") || hasGlobalBody != (test.bodySuffix != "") ||
			strings.Contains(document, adminTag) != (test.headSuffix == adminHead) ||
			(test.headSuffix != "" && !strings.Contains(document, test.headSuffix+"</head>")) ||
			(test.bodySuffix != "" && !strings.Contains(document, test.bodySuffix+"</body>")) {
			t.Errorf("%s%s: got status %d and body %q, want status %d, head ending %q and body ending %q", test.host, test.path, res.Code, document, test.status, test.headSuffix, test.bodySuffix)
		}
	}

	tag := request("admin.example", "/admin", "").Header().Get("ETag")
	plainTag := request("shop.example", "/admin", "").Header().Get("ETag")
	if tag == "" || plainTag == "" || tag == plainTag {
		t.Fatalf("ETags with and without injected HTML: %q and %q", tag, plainTag)
	}

	write(`,"inject":[{"route":"/admin"}]`)
	select {
	case err := <-failures:
		if !strings.Contains(err.Error(), "inject") {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("serve accepted an inject rule without head or body")
	}
	if res := request("admin.example", "/admin", tag); res.Code != http.StatusNotModified {
		t.Errorf("after an invalid config reload: %d %q", res.Code, res.Body.String())
	}

	write("")
	deadline := time.Now().Add(5 * time.Second)
	for {
		res := request("admin.example", "/admin", tag)
		if res.Code == http.StatusOK {
			if strings.Contains(res.Body.String(), firstHead) || res.Header().Get("ETag") != plainTag {
				t.Errorf("after removing inject: tag %q and body %q", res.Header().Get("ETag"), res.Body.String())
			}
			break
		}
		if res.Code != http.StatusNotModified || time.Now().After(deadline) {
			t.Fatalf("serve did not reload the config: %d %q", res.Code, res.Body.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestServeConfigRequiresHTTP(t *testing.T) {
	config := filepath.Join(t.TempDir(), "serve.json")
	if err := os.WriteFile(config, []byte(`{"sites":[{"folder":".","site":"https://shop.example.com"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, errs, status := shugo(t, "serve", "-config", config); status != 1 || !strings.Contains(errs, "http://") {
		t.Errorf("HTTPS configuration: got status %d and error %q", status, errs)
	}
}

func TestServeConfigRejectsSandbox(t *testing.T) {
	_, errs, status := shugo(t, "serve", "-config", "serve.json", "-sandbox")
	if status != 2 || !strings.Contains(errs, "-sandbox requires a single project folder") {
		t.Errorf("config with sandbox: got status %d and error %q", status, errs)
	}
}

type serveLog chan string

func (log serveLog) Write(p []byte) (int, error) {
	log <- string(p)
	return len(p), nil
}
