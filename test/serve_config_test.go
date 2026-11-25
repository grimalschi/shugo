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
)

func TestServeConfig(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"shop", "journal"} {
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
	case line := <-stderr:
		t.Fatalf("serve could not start: %s", line)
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

	expect("SHOP.example.com.:8080", "/", http.StatusOK, "<h1>shop</h1>")
	expect("journal.example.net", "/", http.StatusOK, "<h1>journal</h1>")
	expect("shop.example.com", "/name.txt", http.StatusOK, "shop")
	expect("journal.example.net", "/name.txt", http.StatusOK, "journal")
	expect("unknown.example.org", "/", http.StatusNotFound, "")

	write(`{"sites":[
		{"folder":"./shop","site":"http://store.example.com"}
	]}`)
	deadline := time.Now().Add(5 * time.Second)
	for {
		status, body := request("store.example.com", "/")
		if status == http.StatusOK && strings.Contains(body, "<h1>shop</h1>") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the updated host did not become available: %d %q", status, body)
		}
		time.Sleep(20 * time.Millisecond)
	}
	expect("shop.example.com", "/", http.StatusNotFound, "")
	expect("journal.example.net", "/", http.StatusNotFound, "")

	write(`{"sites":[
		{"folder":"./journal","site":"http://journal.example.net"},
		{"folder":"./missing","site":"http://missing.example.org"}
	]}`)
	select {
	case line := <-stderr:
		if !strings.Contains(line, "missing") {
			t.Errorf("invalid replacement: got error %q, want it to identify the missing site", line)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("serve did not report the invalid replacement")
	}
	expect("store.example.com", "/", http.StatusOK, "<h1>shop</h1>")
	expect("journal.example.net", "/", http.StatusNotFound, "")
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
