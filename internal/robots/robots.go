// Package robots reads what the markup of a page asks of search engines.
package robots

import (
	"bytes"
	"slices"
	"strings"

	"golang.org/x/net/html"
)

// Noindex tells whether markup asks every search engine not to index the page
// it stands in: <meta name="robots" content="noindex">. noindex may stand
// among other rules, between commas, and none says the same. Letter case does
// not matter, nor does the place of the tag, the head or the body: that is how
// Google reads it,
// https://developers.google.com/search/docs/crawling-indexing/robots-meta-tag.
// A tag for one robot, such as name="googlebot", asks nothing of the others.
//
// The pieces of the markup are read as one text.
func Noindex(pieces ...[]byte) bool {
	// Nearly all markup says nothing to robots and is not read tag by tag.
	if !slices.ContainsFunc(pieces, mentions) {
		return false
	}
	tags := html.NewTokenizer(bytes.NewReader(bytes.Join(pieces, nil)))
	for {
		switch tags.Next() {
		case html.ErrorToken: // the end of the markup
			return false
		case html.StartTagToken, html.SelfClosingTagToken:
			if forbids(tags.Token()) {
				return true
			}
		}
	}
}

// mentions tells whether a piece of markup has the word robots.
func mentions(piece []byte) bool {
	const word = "robots"
	for ; len(piece) >= len(word); piece = piece[1:] {
		if (piece[0] == 'r' || piece[0] == 'R') && bytes.EqualFold(piece[:len(word)], []byte(word)) {
			return true
		}
	}
	return false
}

// forbids tells whether a tag is the one that asks not to index the page.
func forbids(tag html.Token) bool {
	if tag.Data != "meta" || !strings.EqualFold(attribute(tag, "name"), "robots") {
		return false
	}
	for rule := range strings.SplitSeq(attribute(tag, "content"), ",") {
		if rule = strings.ToLower(strings.TrimSpace(rule)); rule == "noindex" || rule == "none" {
			return true
		}
	}
	return false
}

// attribute returns the value of an attribute of a tag: the first, if the tag
// has it twice.
func attribute(tag html.Token, name string) string {
	for _, one := range tag.Attr {
		if one.Key == name {
			return one.Val
		}
	}
	return ""
}
