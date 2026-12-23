package favicon

import (
	"fmt"

	"github.com/censys/cencli/internal/pkg/cenclierrors"
)

type (
	// NoFaviconsError is returned when none of the inputs could be hashed.
	NoFaviconsError interface{ cenclierrors.CencliError }
	noFaviconsError struct {
		inputs int
	}
)

func newNoFaviconsError(inputs int) NoFaviconsError {
	return &noFaviconsError{inputs: inputs}
}

func (e *noFaviconsError) Error() string {
	return fmt.Sprintf("none of the %d input(s) could be read as a favicon image; see the warnings above", e.inputs)
}

func (e *noFaviconsError) Title() string { return "No Favicons To Search" }

func (e *noFaviconsError) ShouldPrintUsage() bool { return false }

type (
	// InvalidHashTypeError is returned when --hash names an unsupported hash.
	InvalidHashTypeError interface{ cenclierrors.CencliError }
	invalidHashTypeError struct {
		err error
	}
)

func newInvalidHashTypeError(err error) InvalidHashTypeError {
	return &invalidHashTypeError{err: err}
}

func (e *invalidHashTypeError) Error() string { return "--hash: " + e.err.Error() }

func (e *invalidHashTypeError) Title() string { return "Invalid Hash Type" }

func (e *invalidHashTypeError) ShouldPrintUsage() bool { return true }
