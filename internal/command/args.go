package command

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/censys/cencli/internal/pkg/cenclierrors"
)

// suggestionDistance is Cobra's own default edit distance for suggestions.
const suggestionDistance = 2

// Essentially the same as cobra.PositionalArgs, but with its
// own error type.
type PositionalArgs func(cmd *cobra.Command, args []string) error

type ArgCountError interface {
	cenclierrors.CencliError
}

type argCountError struct {
	err error
}

func (e *argCountError) Error() string {
	return e.err.Error()
}

func (e *argCountError) Title() string {
	return "Incorrect Number of Arguments"
}

func (e *argCountError) ShouldPrintUsage() bool {
	return true
}

func NewArgCountError(err error) ArgCountError {
	return &argCountError{
		err: err,
	}
}

func ExactArgs(n int) PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if err := cobra.ExactArgs(n)(cmd, args); err != nil {
			return NewArgCountError(err)
		}
		return nil
	}
}

type unknownCommandError struct{ msg string }

func (e *unknownCommandError) Error() string          { return e.msg }
func (e *unknownCommandError) Title() string          { return "Unknown Command" }
func (e *unknownCommandError) ShouldPrintUsage() bool { return true }

// SubcommandArgs is for commands that only group subcommands. It reports an
// argument as an unknown command and suggests similar names. Cobra does this by
// default for the root command only.
func SubcommandArgs() PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if len(args) == 0 {
			return nil
		}
		msg := fmt.Sprintf("unknown command %q for %q", args[0], cmd.CommandPath())
		cmd.SuggestionsMinimumDistance = suggestionDistance
		if names := cmd.SuggestionsFor(args[0]); len(names) > 0 {
			msg += "\n\nDid you mean this?\n\t" + strings.Join(names, "\n\t")
		}
		return &unknownCommandError{msg: msg}
	}
}

func RangeArgs(min, max int) PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if err := cobra.RangeArgs(min, max)(cmd, args); err != nil {
			return NewArgCountError(err)
		}
		return nil
	}
}

func MinimumNArgs(n int) PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if err := cobra.MinimumNArgs(n)(cmd, args); err != nil {
			return NewArgCountError(err)
		}
		return nil
	}
}
