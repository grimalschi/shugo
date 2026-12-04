package test

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/grimalschi/shugo/internal/cli"
	"github.com/grimalschi/shugo/internal/project"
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
		{"folder":"./shop","site":"http://shop.example.com"},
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
