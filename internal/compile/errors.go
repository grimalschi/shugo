package compile

import (
	"fmt"
	"strings"

	"github.com/grimalschi/shugo/internal/svelte"
)

// Error is a mistake at a place in a file of the project, or a warning
// about one. A message about a whole file has no line, and one about no
// file in particular has no path.
type Error struct {
	Path    string `json:"file,omitempty"`
	Line    int    `json:"line,omitempty"`   // from 1
	Column  int    `json:"column,omitempty"` // from 1, in characters
	Message string `json:"message"`
}

func (e *Error) Error() string {
	switch {
	case e.Path == "":
		return e.Message
	case e.Line == 0:
		return e.Path + ": " + e.Message
	}
	return fmt.Sprintf("%s:%d:%d: %s", e.Path, e.Line, e.Column, e.Message)
}

// Errors are the mistakes found in a project, or the warnings, each with
// its place.
type Errors []*Error

func (e Errors) Error() string {
	lines := make([]string, len(e))
	for i, err := range e {
		lines[i] = err.Error()
	}
	return strings.Join(lines, "\n")
}

// mistakes places the mistakes Svelte found in a file.
func mistakes(path string, found svelte.Mistakes) Errors {
	out := make(Errors, len(found))
	for i, m := range found {
		out[i] = &Error{Path: path, Line: m.Line, Column: m.Column, Message: m.Text}
	}
	return out
}

// once returns the errors with each one told once: Svelte compiles a file
// that pages, islands and SPAs share for each of them, and warns every time.
func (es Errors) once() Errors {
	var out Errors
	told := map[Error]bool{}
	for _, e := range es {
		if !told[*e] {
			told[*e] = true
			out = append(out, e)
		}
	}
	return out
}
