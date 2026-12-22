package config

import (
	"github.com/spf13/cobra"

	"github.com/censys/cencli/internal/command"
	"github.com/censys/cencli/internal/pkg/cenclierrors"
)

// movedCommand is a removed command. It stays hidden so that running it prints
// the commands that replace it. It never parses or prints its arguments, so a
// token passed to it is never echoed.
type movedCommand struct {
	*command.BaseCommand
	use    string
	detail string
}

var (
	_ command.Command        = (*movedCommand)(nil)
	_ command.HiddenCommand  = (*movedCommand)(nil)
	_ command.RawArgsCommand = (*movedCommand)(nil)
)

func newMovedAuthCommand(cmdContext *command.Context) *movedCommand {
	return &movedCommand{
		BaseCommand: command.NewBaseCommand(cmdContext),
		use:         "auth",
		detail: "'censys config auth' was removed. Credentials are now profiles under 'censys auth':\n" +
			"  censys config auth add       →  censys auth login --with-token [--profile <name>]\n" +
			"  censys config auth           →  censys auth list\n" +
			"  censys config auth activate  →  censys auth switch <profile>\n" +
			"  censys config auth delete    →  censys auth logout <profile>",
	}
}

func newMovedOrgIDCommand(cmdContext *command.Context) *movedCommand {
	return &movedCommand{
		BaseCommand: command.NewBaseCommand(cmdContext),
		use:         "org-id",
		detail: "'censys config org-id' was removed. A personal access token profile now keeps its own default organization:\n" +
			"  censys config org-id add, activate  →  censys auth set-org <org-id>, or --org-id with 'censys auth login --with-token'\n" +
			"  censys config org-id delete         →  censys auth set-org --no-org\n" +
			"  for one command                     →  --org-id <org-id> or --no-org",
	}
}

func (c *movedCommand) Use() string                  { return c.use }
func (c *movedCommand) Short() string                { return "Removed. Run it to see the replacement." }
func (c *movedCommand) Hidden() bool                 { return true }
func (c *movedCommand) DisableFlagParsing() bool     { return true }
func (c *movedCommand) Args() command.PositionalArgs { return command.MinimumNArgs(0) }

func (c *movedCommand) PreRun(cmd *cobra.Command, args []string) cenclierrors.CencliError {
	return nil
}

func (c *movedCommand) Run(cmd *cobra.Command, args []string) cenclierrors.CencliError {
	return cenclierrors.NewCommandMovedError(c.detail)
}
