package favicon

import (
	"github.com/spf13/cobra"

	"github.com/censys/cencli/internal/command"
	"github.com/censys/cencli/internal/pkg/cenclierrors"
)

// Command is the parent favicon command that groups favicon-related subcommands.
type Command struct {
	*command.BaseCommand
}

var _ command.Command = (*Command)(nil)

// NewFaviconCommand creates a new favicon command with all subcommands.
func NewFaviconCommand(cmdContext *command.Context) *Command {
	return &Command{BaseCommand: command.NewBaseCommand(cmdContext)}
}

func (c *Command) Use() string {
	return "favicon"
}

func (c *Command) Short() string {
	return "Find hosts and web properties by favicon"
}

func (c *Command) Long() string {
	return `Work with favicon images: hash local files or URLs and find the hosts and
web properties on the Censys Platform that serve the same favicon.`
}

func (c *Command) Args() command.PositionalArgs {
	return command.ExactArgs(0)
}

// The parent keeps BaseCommand's output defaults (data formats). Overriding them
// would register a shadowing --output-format flag whose default is inherited by
// `favicon search`, which should default to JSON like `search`.

func (c *Command) Init() error {
	return c.AddSubCommands(
		NewSearchCommand(c.Context),
	)
}

func (c *Command) PreRun(cmd *cobra.Command, args []string) cenclierrors.CencliError {
	return nil
}

func (c *Command) Run(cmd *cobra.Command, args []string) cenclierrors.CencliError {
	// Parent command shows help when run without subcommands
	if err := cmd.Help(); err != nil {
		return cenclierrors.NewCencliError(err)
	}
	return nil
}
