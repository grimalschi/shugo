package render

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/grimalschi/shugo/internal/record"
	"github.com/grimalschi/shugo/internal/skeleton"
)

// shows is a shared block that shows the shared blocks of those numbers, in
// its body or in its head, and writes nothing.
func shows(head bool, numbers ...int64) *record.Record {
	r := &record.Record{Blocks: []record.Block{{}}}
	f := record.Fragment{Texts: make([][]byte, len(numbers)+1)}
	for i, number := range numbers {
		r.Blocks = append(r.Blocks, record.Block{Use: true, Shared: number})
		f.Holes = append(f.Holes, record.Hole{Kind: record.Child, Block: i + 1})
	}
	if head {
		r.Blocks[0].Head = f
	} else {
		r.Blocks[0].Body = f
	}
	return r
}

// within renders the page that shows the shared block 1 and tells how it went.
func within(t *testing.T, budget *Budget, src *memory) error {
	t.Helper()
	for number, r := range src.shared {
		if err := r.Check(); err != nil {
			t.Fatalf("the shared block %d is not one that is kept: %v", number, err)
		}
	}
	start := time.Now()
	_, err := PageWithIslands(budget, nil, site, 0, shows(false, 1), src, nil, Publication{})
	if took := time.Since(start); took > 20*time.Second {
		t.Errorf("it took %v", took)
	}
	return err
}

func TestBudgetOfAPage(t *testing.T) {
	// Every block shows the next one twice: 2^60 of them, and not a byte written.
	doubles := &memory{shared: map[int64]*record.Record{60: shows(false)}}
	for i := int64(1); i < 60; i++ {
		doubles.shared[i] = shows(false, i+1, i+1)
	}
	for name, src := range map[string]*memory{
		"blocks that show one another twice":    doubles,
		"a block that shows itself in its head": {shared: map[int64]*record.Record{1: shows(true, 1)}},
		"and twice":                             {shared: map[int64]*record.Record{1: shows(true, 1, 1)}},
	} {
		if err := within(t, NewBudget(t.Context(), 100_000, 1<<20), src); !errors.Is(err, ErrTooMuch) {
			t.Errorf("%s: %v", name, err)
		}
	}

	// A visitor who leaves ends the page.
	ctx, leave := context.WithCancel(t.Context())
	leave()
	if err := within(t, NewBudget(ctx, 1<<40, 1<<20), doubles); !errors.Is(err, context.Canceled) {
		t.Errorf("a visitor who left: %v", err)
	}
	ctx, done := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer done()
	if err := within(t, NewBudget(ctx, 1<<40, 1<<20), doubles); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a page that takes too long: %v", err)
	}
}

// Looking for a snippet goes through those a place gave.
func TestBudgetOfSnippets(t *testing.T) {
	const many = 5000
	asks := record.Fragment{Texts: make([][]byte, many+1)}
	for range many {
		asks.Holes = append(asks.Holes, record.Hole{Kind: record.Given, Text: []byte("none")})
	}
	src := &memory{shared: map[int64]*record.Record{1: {Blocks: []record.Block{{Body: asks}}}}}
	page := &record.Record{Blocks: []record.Block{{Use: true, Shared: 1}}}
	for i := range many {
		page.Blocks[0].Snippets = append(page.Blocks[0].Snippets, record.Snippet{Name: fmt.Sprint("s", i)})
	}
	if _, err := PageWithIslands(NewBudget(t.Context(), 100_000, 1<<20), nil, site, 0, page, src, nil, Publication{}); !errors.Is(err, ErrTooMuch) {
		t.Errorf("a place with many snippets, asked for one that it did not give: %v", err)
	}
}

func TestBudgetOfAnIsland(t *testing.T) {
	list := func(n int) json.RawMessage {
		return json.RawMessage("[" + strings.TrimSuffix(strings.Repeat("0,", n), ",") + "]")
	}
	each := func(name string, value *skeleton.IslandValue, body ...skeleton.IslandOp) skeleton.IslandOp {
		return skeleton.IslandOp{Kind: "each", Text: name, Value: value, Body: body}
	}
	constant := func(data json.RawMessage) *skeleton.IslandValue { return &skeleton.IslandValue{Const: data} }
	large, _ := json.Marshal(strings.Repeat("x", 1<<20))
	for name, program := range map[string]skeleton.IslandOp{
		"repetitions inside one another, with nothing in them": each("a", constant(list(1000)), each("b", constant(list(1000)), each("c", constant(list(1000))))),
		"a large constant over and over":                       each("a", constant(list(1000)), skeleton.IslandOp{Kind: "component", Text: "none", Props: map[string]skeleton.IslandValue{"p": {Const: large}}}),
		"a long name of an attribute that is not written":      each("a", constant(list(1000)), skeleton.IslandOp{Kind: "attr", Text: strings.Repeat("x", 1<<20), Value: constant(json.RawMessage("null"))}),
	} {
		islands := &skeleton.Site{IslandPrograms: map[string][]skeleton.IslandOp{"island": {program}, "none": {}}}
		start := time.Now()
		_, err := IslandBody(NewBudget(t.Context(), 100_000, 1<<20), islands, "island", json.RawMessage("{}"))
		if !errors.Is(err, ErrTooMuch) {
			t.Errorf("%s: %v", name, err)
		}
		if took := time.Since(start); took > 20*time.Second {
			t.Errorf("%s took %v", name, took)
		}
	}
}

// What people write takes little of what a request may.
func TestBudgetOfOrdinaryPages(t *testing.T) {
	price := &record.Record{Blocks: []record.Block{{Body: html("<i>1</i>")}}}
	card := &record.Record{Blocks: []record.Block{{Body: html("<li>", "c1", "", "c2", "</li>")}, {Use: true, Shared: 2}, {Use: true, Shared: 2}}}
	src := &memory{shared: map[int64]*record.Record{1: card, 2: price}}
	list := &record.Record{Blocks: []record.Block{{}}}
	list.Blocks[0].Body.Texts = [][]byte{nil}
	for i := range 5000 {
		list.Blocks = append(list.Blocks, record.Block{Use: true, Shared: 1})
		list.Blocks[0].Body.Holes = append(list.Blocks[0].Body.Holes, record.Hole{Kind: record.Child, Block: i + 1})
		list.Blocks[0].Body.Texts = append(list.Blocks[0].Body.Texts, nil)
	}
	for _, data := range []*record.Record{list, card, price} {
		if _, parts, err := record.DecodeWithin(data.Encode(), 100_000); err != nil || parts > 10_001 {
			t.Errorf("a record of %d parts: %v", parts, err)
		}
	}
	out, err := PageWithIslands(NewBudget(t.Context(), 100_000, 1<<20), nil, site, 0, list, src, nil, Publication{})
	if err != nil || strings.Count(string(out), "<li>") != 5000 {
		t.Errorf("a list of 5000 products: %v", err)
	}
}
