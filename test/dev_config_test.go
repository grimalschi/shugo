package test

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDevelopmentConfig(t *testing.T) {
	s := newSite(t, `
-- src/pages/index.svelte --
<script>import { page } from "shugo";</script>
<h1>Home</h1>
<p>{page.url.origin}</p>
-- src/pages/admin.spa/index.svelte --
<h1>Admin</h1>
-- public/file.html --
<p>As written</p>
`)
	dir := t.TempDir()
	folder, err := filepath.Rel(dir, s.root)
	if err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(dir, "serve.json")
	if err := os.WriteFile(config, []byte(fmt.Sprintf(`{"sites":[{
		"folder":%q,
		"site":"http://preview.internal",
		"origin":"https://preview.example.org",
		"inject":[
			{"route":"*","head":"<!-- common head -->"},
			{"route":"/admin","head":"<!-- admin head -->","body":"<!-- admin body -->"}
		]
	}]}`, folder)), 0o644); err != nil {
		t.Fatal(err)
	}
	d := startDevWithArgs(t, s.root, "-config", config)
	if home := d.get("/"); !strings.Contains(home, "<!-- common head -->") ||
		strings.Contains(home, "<!-- admin head -->") || !strings.Contains(home, "/_shugo/live") ||
		!strings.Contains(home, "<p>https://preview.example.org</p>") {
		t.Errorf("home: %s", home)
	}
	checkAdmin := func(page string) {
		t.Helper()
		common := strings.Index(page, "<!-- common head -->")
		admin := strings.Index(page, "<!-- admin head -->")
		body := strings.Index(page, "<!-- admin body -->")
		if common < 0 || admin <= common || body <= admin {
			t.Errorf("admin: %s", page)
		}
	}
	checkAdmin(d.get("/admin"))
	request, err := http.NewRequest(http.MethodGet, "http://"+d.address+"/admin/missing", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Host = "another-preview.example.org"
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	missing, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusNotFound {
		t.Errorf("missing admin screen: HTTP %d", response.StatusCode)
	}
	checkAdmin(string(missing))
	if file := d.get("/file.html"); strings.TrimSpace(file) != "<p>As written</p>" {
		t.Errorf("public file: %q", file)
	}
}

func TestDevelopmentRejectsInvalidConfig(t *testing.T) {
	const site = `{"folder":"./shop","site":"http://preview.internal"}`
	for _, test := range []struct {
		config string
		error  string
	}{
		{`null`, "expected a sites array"},
		{`{"sites":[]}`, "exactly one site"},
		{`{"sites":[` + site + `,{"folder":"./journal","site":"http://journal.internal"}]}`, "exactly one site"},
		{`{"sites":[` + site + `]} {}`, "expected one JSON object"},
		{`{"sites":[{"folder":"./shop","site":"http://preview.internal","inject":[{"route":"*","unknown":true}]}]}`, "unknown field"},
		{`{"sites":[{"folder":"./shop","site":"http://preview.internal","inject":[{"route":"/admin/../","head":"<!-- head -->"}]}]}`, "canonical route pattern"},
	} {
		config := filepath.Join(t.TempDir(), "serve.json")
		if err := os.WriteFile(config, []byte(test.config), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, stderr, code := shugo(t, "dev", "-config", config); code != 1 || !strings.Contains(stderr, test.error) {
			t.Errorf("%s: dev returned %d and %q; want %q", test.config, code, stderr, test.error)
		}
	}
}

func TestDevelopmentConfigConflictingOptions(t *testing.T) {
	for _, test := range []struct {
		args  []string
		error string
	}{
		{[]string{"dev", "-config", ""}, "takes a non-empty file path"},
		{[]string{"dev", "-config", "serve.json", "./shop"}, "and no project folder"},
		{[]string{"dev", "-config", "serve.json", "-site", "http://preview.internal"}, "cannot use -site with -config"},
	} {
		if _, stderr, code := shugo(t, test.args...); code != 2 || !strings.Contains(stderr, test.error) {
			t.Errorf("%v: dev returned %d and %q; want %q", test.args, code, stderr, test.error)
		}
	}
}
