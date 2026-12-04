package test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/grimalschi/shugo/internal/server"
)

const publicationDocument = `
-- src/document.html --
<!doctype html><html><head><meta property="og:image" content="%shugo.origin%/card.png">%shugo.head%</head><body>%shugo.body%</body></html>
`

const publicationPages = `
-- shugo.json --
{"database": "data/shop.db"}
` + publicationDocument + `
-- src/pages/+layout.svelte --
<script>
  import { page } from "shugo"
  let { children } = $props()
</script>
<svelte:head><link rel="canonical" href={page.url.href} /></svelte:head>
{@render children()}
-- src/pages/index.svelte --
<script>
  import { page, query } from "shugo"
  const { note } = query("messages").first()
  const search = new URLSearchParams({ size: "1", color: "2" }).toString()
  const structuredData = JSON.stringify({
    "@context": "https://schema.org",
    "@type": "WebPage",
    url: new URL("/", page.url).href,
    description: note
  }).replace(/</g, "\\u003c")
</script>
<svelte:head>
  {@html '<script type="application/ld+json">' + structuredData + '</script>'}
</svelte:head>
<a href={new URL("/offers?" + search, page.url).href}>Offers</a>
<p>Published at {page.url.origin}</p>
<p data-note={note}>{note}</p>
<p data-literal="%shugo.origin%"></p>
-- src/pages/café.svelte --
<h1>Café</h1>
-- src/pages/sitemap.xml.ts --
import { page, query } from "shugo"
export function GET(): string {
  const paths: string[] = [encodeURI("/café"), "/offers?size=1&amp;color=2"]
  const { note } = query("messages").first()
  return ` + "`" + `<urlset>${paths.map(path => ` + "`" + `<loc>${page.url.origin}${path}</loc>` + "`" + `).join("")}<note>${note}</note></urlset>` + "`" + `
}
-- src/pages/robots.txt.js --
import { page } from "shugo"
export function GET() {
  return ` + "`" + `User-agent: *\nSitemap: ${new URL("/sitemap.xml?size=1&color=2", page.url).href}\n` + "`" + `
}
-- src/pages/offer.json.ts --
import { query } from "shugo"
import { siteURL } from "@/lib/links"
export function GET() {
  const url = siteURL(` + "`" + `/offers?q=${encodeURIComponent('"jug"')}&size=2` + "`" + `)
  const { note } = query("messages").first()
  return JSON.stringify({ url, note, details: JSON.stringify({ url, note }) })
}
-- src/pages/note.txt.ts --
import { query } from "shugo"
export function GET() {
  return ` + "`" + `${query("messages").first().note} %shugo.origin%` + "`" + `
}
-- src/lib/links.ts --
import { page } from "shugo"
export function siteURL(path: string): string {
  return new URL(path, page.url).href
}
`

func TestPublicationOrigin(t *testing.T) {
	s := newSite(t, publicationPages)
	s.sql(`CREATE TABLE messages (id TEXT PRIMARY KEY, note TEXT NOT NULL);
INSERT INTO messages VALUES ('display', '%shugo.origin%');`)
	s.build()
	if err := s.store.Close(); err != nil {
		t.Fatal(err)
	}

	check := func(t *testing.T, origin string, read func(file, address string) string) {
		t.Helper()
		home := read("index.html", "/")
		for _, want := range []string{
			`href="` + origin + `/"`,
			`content="` + origin + `/card.png"`,
			`href="` + origin + `/offers?size=1&amp;color=2"`,
			`<p>Published at ` + origin + `</p>`,
			`<p data-note="%shugo.origin%">%shugo.origin%</p>`,
			`data-literal="%shugo.origin%"`,
			`<script type="application/ld+json">{"@context":"https://schema.org","@type":"WebPage","url":"` + origin + `/","description":"%shugo.origin%"}</script>`,
		} {
			if !strings.Contains(home, want) {
				t.Errorf("home page does not contain %q:\n%s", want, home)
			}
		}
		cafe := read("café.html", "/caf%C3%A9")
		if want := `href="` + origin + `/caf%C3%A9"`; !strings.Contains(cafe, want) {
			t.Errorf("café page does not contain %q:\n%s", want, cafe)
		}
		expect(t, read("sitemap.xml", "/sitemap.xml"), "<urlset><loc>"+origin+"/caf%C3%A9</loc><loc>"+origin+"/offers?size=1&amp;color=2</loc><note>%shugo.origin%</note></urlset>")
		expect(t, read("robots.txt", "/robots.txt"), "User-agent: *\nSitemap: "+origin+"/sitemap.xml?size=1&color=2\n")
		var offer struct{ URL, Note, Details string }
		if err := json.Unmarshal([]byte(read("offer.json", "/offer.json")), &offer); err != nil {
			t.Fatal(err)
		}
		wantURL := origin + "/offers?q=%22jug%22&size=2"
		expect(t, offer.URL, wantURL)
		expect(t, offer.Note, "%shugo.origin%")
		expect(t, offer.Details, `{"url":"`+wantURL+`","note":"%shugo.origin%"}`)
		expect(t, read("note.txt", "/note.txt"), "%shugo.origin% %shugo.origin%")
	}

	t.Run("serve", func(t *testing.T) {
		source, hidden := filepath.Join(s.root, "src"), filepath.Join(s.root, "source")
		if err := os.Rename(source, hidden); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := os.Rename(hidden, source); err != nil {
				t.Error(err)
			}
		})

		config := filepath.Join(s.root, "serve.json")
		write := func(origin string) {
			t.Helper()
			body := fmt.Sprintf(`{"sites":[
				{"folder":".","site":"http://shop.internal","origin":%q},
				{"folder":".","site":"http://preview.internal:8123"}
			]}`, origin)
			if err := os.WriteFile(config+".tmp", []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(config+".tmp", config); err != nil {
				t.Fatal(err)
			}
		}
		const first, second = "https://shop.example:8443", "https://new-shop.example"
		write(first)
		sites, err := server.OpenSites(config, func(err error) { t.Error(err) })
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(sites.Close)
		ts := httptest.NewServer(sites)
		t.Cleanup(ts.Close)
		read := func(host string) func(string, string) string {
			return func(_ string, address string) string {
				t.Helper()
				req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, ts.URL+address, nil)
				if err != nil {
					t.Fatal(err)
				}
				req.Host = host
				req.Header.Set("X-Forwarded-Host", "other-host.example")
				req.Header.Set("X-Forwarded-Proto", "https")
				res, err := ts.Client().Do(req)
				if err != nil {
					t.Fatal(err)
				}
				defer res.Body.Close()
				body, err := io.ReadAll(res.Body)
				if err != nil || res.StatusCode != http.StatusOK {
					t.Fatalf("%s %s: status %d, body %q, read error %v", host, address, res.StatusCode, body, err)
				}
				return string(body)
			}
		}
		shop, preview := read("shop.internal"), read("preview.internal")
		check(t, first, shop)
		check(t, "http://preview.internal:8123", preview)

		write(second)
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			if body := shop("", "/"); strings.Contains(body, second+"/") {
				break
			} else if time.Now().After(deadline) {
				t.Fatalf("changed origin did not take effect:\n%s", body)
			}
		}
		check(t, second, shop)
		check(t, "http://preview.internal:8123", preview)
	})

	t.Run("export", func(t *testing.T) {
		out := t.TempDir()
		if _, stderr, status := shugo(t, "export", "-out", out, s.root); status == 0 || !strings.Contains(stderr, "-site") {
			t.Fatalf("export without a publication origin: status %d, stderr %q", status, stderr)
		}
		export := func(origin string) server.Exported {
			t.Helper()
			stdout, stderr, status := shugo(t, "export", "-json", "-out", out, "-site", origin, s.root)
			if status != 0 {
				t.Fatalf("export with origin %s: status %d, stderr %q", origin, status, stderr)
			}
			var report server.Exported
			if err := json.Unmarshal([]byte(stdout), &report); err != nil {
				t.Fatalf("read export report %q: %v", stdout, err)
			}
			return report
		}
		read := func(file, _ string) string {
			t.Helper()
			body, err := os.ReadFile(filepath.Join(out, file))
			if err != nil {
				t.Fatal(err)
			}
			return string(body)
		}
		const first, second = "https://export.example", "https://other-export.example:8443"
		export(first)
		check(t, first, read)
		if report := export(first); report.Written != 0 || report.Built != 0 {
			t.Errorf("repeat export with the same origin: %+v", report)
		}
		export(second)
		check(t, second, read)
	})
}

func TestPublicationOriginRejectsInvalidAddresses(t *testing.T) {
	root := t.TempDir()
	for _, origin := range []string{"https://example.com/prefix", "https://user@example.com", "https://example.com?query=1", "file://example.com"} {
		if _, stderr, status := shugo(t, "export", "-site", origin, root); status != 2 || !strings.Contains(stderr, "-site") {
			t.Errorf("export with invalid origin %q: status %d, stderr %q", origin, status, stderr)
		}
	}
}

func TestPublicationOriginInExportedDocument(t *testing.T) {
	t.Run("file only", func(t *testing.T) {
		s := newSite(t, publicationDocument+`
-- src/pages/robots.txt.ts --
export function GET() { return "User-agent: *" }
`)
		s.build()
		s.export(filepath.Join(s.root, "dist"))
		expect(t, s.read("dist/robots.txt"), "User-agent: *")
	})

	t.Run("SPA fallback", func(t *testing.T) {
		s := newSite(t, publicationDocument+`
-- src/pages/admin.spa/index.svelte --
<h1>Admin</h1>
`)
		s.build()
		out := filepath.Join(s.root, "dist")
		if _, stderr, status := shugo(t, "export", "-out", out, "-site", "https://example.com", s.root); status != 0 {
			t.Fatalf("export: status %d, stderr %q", status, stderr)
		}
		for _, path := range []string{"dist/admin.html", "dist/404.html"} {
			if body := s.read(path); !strings.Contains(body, `content="https://example.com/card.png"`) {
				t.Errorf("%s: %s", path, body)
			}
		}
	})
}

// page.url is the address of the page on the published site. Its parts that
// the address of the site holds are not known while the page is computed,
// and a page has no query: reading them is a mistake that says so.
func TestPageURLMistakes(t *testing.T) {
	page := func(script, markup string) string {
		return "-- src/pages/index.svelte --\n<script>\nimport { page } from \"shugo\"\n" + script + "\n</script>\n" + markup
	}
	cases := []struct{ name, files, want string }{
		{"the host", page("", "<p>{page.url.host}</p>"), "page.url.host is a part of the address of the site"},
		{"the protocol", page("", "<p>{page.url.protocol}</p>"), "page.url.protocol is a part of the address of the site"},
		{"the query", page("const q = page.url.searchParams.get(\"q\")", "<p>{q}</p>"), "page.url.searchParams belongs to a request"},
		{"a change", page("page.url.pathname = \"/other\"", "<p>x</p>"), "page.url.pathname cannot be changed"},
		{"the address in a title", page("", "<svelte:head><title>{page.url.href}</title></svelte:head>"), "the address of the site cannot be used in <title>"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := newSite(t, c.files).tryBuild()
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("\n got: %v\nwant: %s", err, c.want)
			}
		})
	}

	// The rest of it is the address on the site.
	s := newSite(t, page("const other = new URL(\"/b?x=1\", page.url)", "<p>{page.url.pathname} {page.url.href} {page.url.origin} {other.href} {JSON.stringify({ at: page.url })}</p>"))
	s.build()
	expect(t, s.page("/"), `<p>/ https://shop.example/ https://shop.example https://shop.example/b?x=1 {"at":"https://shop.example/"}</p>`)
}
