package render

import (
	"errors"
	"strings"

	"github.com/grimalschi/shugo/internal/skeleton"
)

// ErrOriginRequired reports output that cannot be rendered without a public address.
var ErrOriginRequired = errors.New("this site needs a public origin")

// ShellWithOrigin fills origin placeholders in the authored document.
func ShellWithOrigin(shell skeleton.Shell, origin string) (skeleton.Shell, error) {
	place := skeleton.OriginPlace
	count := strings.Count(shell.Before, place) + strings.Count(shell.Middle, place) + strings.Count(shell.After, place)
	if count == 0 {
		return shell, nil
	}
	if origin == "" {
		return shell, ErrOriginRequired
	}
	escaped := string(appendEscaped(nil, []byte(origin), true))
	length := len(shell.Before) + len(shell.Middle) + len(shell.After)
	if int64(length)+int64(count)*int64(len(escaped)-len(place)) > maxOutput {
		return shell, errors.New("the document is too large")
	}
	return skeleton.Shell{
		Before: strings.ReplaceAll(shell.Before, place, escaped),
		Middle: strings.ReplaceAll(shell.Middle, place, escaped),
		After:  strings.ReplaceAll(shell.After, place, escaped),
	}, nil
}
