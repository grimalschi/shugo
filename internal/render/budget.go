package render

import (
	"context"
	"errors"
)

// ErrTooMuch ends a page that takes more than one request may.
var ErrTooMuch = errors.New("the page takes more than one request may")

// weight is how many bytes of a text or of JSON that is gone through count as
// one step.
const weight = 256

// Budget is what one request may take. What a page is put together from is
// data that the project made, and data can ask for work without end: shared
// blocks that show one another over and over write nothing and never finish.
// A nil Budget has no end; an export takes the time it takes.
type Budget struct {
	ctx    context.Context
	steps  int
	bytes  int
	asking int // the steps until ctx is asked again
}

// NewBudget gives a request so many steps, and so many bytes to read from the
// store, for as long as ctx is not done.
func NewBudget(ctx context.Context, steps, bytes int) *Budget {
	return &Budget{ctx: ctx, steps: steps, bytes: bytes}
}

// Step takes n steps.
func (b *Budget) Step(n int) error {
	if b == nil {
		return nil
	}
	if b.steps -= n; b.steps < 0 {
		return ErrTooMuch
	}
	if b.asking -= n; b.asking < 0 {
		b.asking = 1000
		return b.ctx.Err()
	}
	return nil
}

// Read takes n bytes of the store.
func (b *Budget) Read(n int) error {
	if b == nil {
		return nil
	}
	if b.bytes -= n; b.bytes < 0 {
		return ErrTooMuch
	}
	return nil
}

// Left is how many steps are left.
func (b *Budget) Left() int { return b.steps }

// through takes the steps of going through n bytes.
func (b *Budget) through(n int) error { return b.Step(1 + n/weight) }
