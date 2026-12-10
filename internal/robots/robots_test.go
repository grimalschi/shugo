package robots

import "testing"

func TestNoindex(t *testing.T) {
	for html, want := range map[string]bool{
		``:                    false,
		`<title>Cart</title>`: false,
		// Quotes, the order of the attributes, letter case, spaces.
		`<meta name="robots" content="noindex">`:                      true,
		`<meta name="robots" content="noindex"/>`:                     true,
		`<meta name='robots' content='noindex'>`:                      true,
		`<meta name=robots content=noindex>`:                          true,
		`<meta name='robots' content="noindex">`:                      true,
		`<meta content="noindex" name="robots">`:                      true,
		`<meta id=a content='noindex' data-b="c" name=robots hidden>`: true,
		`<META NAME="ROBOTS" CONTENT="NOINDEX">`:                      true,
		"<meta\n\tname = \"Robots\"\n\tcontent = \"NoIndex\"\n/>":     true,
		`<meta name="robots" content="no&#105;ndex">`:                 true,
		// Among other rules and other tags.
		`<meta name="robots" content="noindex,nofollow">`:                                 true,
		`<meta name="robots" content="max-snippet:-1 , noindex">`:                         true,
		`<meta name="robots" content="none">`:                                             true,
		`<meta name="robots" content="index"><meta name="robots" content="noindex">`:      true,
		`<link rel="canonical" href="/a>b"><meta name="robots" content="noindex">`:        true,
		`<script>1 < 2</script><meta name="robots" content="noindex">`:                    true,
		`<!-- a --><meta name="robots" content="noindex"><!-- b -->`:                      true,
		`<html><head><title>a</title></head><body><meta name="robots" content="noindex">`: true,
		// It is said to one robot, of another thing, or not said.
		`<meta name="googlebot" content="noindex">`:                  false,
		`<meta name="robots" content="index, follow">`:               false,
		`<meta name="robots" content="noindexing">`:                  false,
		`<meta name="robots">`:                                       false,
		`<meta name="description" content="noindex for all robots">`: false,
		`<meta property="robots" content="noindex">`:                 false,
		`<a name="robots" content="noindex">`:                        false,
		// What is text and not a tag.
		`<!-- <meta name="robots" content="noindex"> -->`:                               false,
		`<script type="application/ld+json">"<meta name=robots content=none>"</script>`: false,
		`<title><meta name="robots" content="noindex"></title>`:                         false,
		`<p>&lt;meta name="robots" content="noindex"&gt;</p>`:                           false,
		`<meta name="robots" content="noindex`:                                          false,
	} {
		if got := Noindex([]byte(html)); got != want {
			t.Errorf("%s: %v, want %v", html, got, want)
		}
	}
}

// Markup that comes in pieces is one text: a tag or a script may go on in the
// next piece.
func TestNoindexOfPieces(t *testing.T) {
	pieces := func(pieces ...string) bool {
		var texts [][]byte
		for _, piece := range pieces {
			texts = append(texts, []byte(piece))
		}
		return Noindex(texts...)
	}
	if pieces() {
		t.Error("no pieces at all")
	}
	if !pieces(`<link rel="canonical" href="`, `/cart"><meta name="robots" content="noindex">`) {
		t.Error("a tag after a place for the address of the site")
	}
	if pieces(`<script>const site = "`, `", tag = '<meta name="robots" content="noindex">'</script>`) {
		t.Error("the text of a script with such a place in it")
	}
}
