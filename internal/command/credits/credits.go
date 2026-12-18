package credits

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/censys/cencli/internal/app/credits"
	"github.com/censys/cencli/internal/command"
	"github.com/censys/cencli/internal/pkg/cenclierrors"
	"github.com/censys/cencli/internal/pkg/flags"
	"github.com/censys/cencli/internal/pkg/formatter"
)

const cmdName = "credits"

type Command struct {
	*command.BaseCommand
	// services the command uses
	creditsSvc credits.Service
	// result stored for rendering
	result credits.UserCreditDetailsResult
}

var _ command.Command = (*Command)(nil)

func NewCreditsCommand(cmdContext *command.Context) *Command {
	return &Command{
		BaseCommand: command.NewBaseCommand(cmdContext),
	}
}

func (c *Command) Use() string {
	return cmdName
}

func (c *Command) Short() string {
	return "Display credit details for your Censys account"
}

func (c *Command) Long() string {
	return `Display credit details for your Free user Censys account.

Note: This command only shows free user credits. If you want to see organization credits,
run "censys org credits" instead.`
}

func (c *Command) Args() command.PositionalArgs {
	return command.ExactArgs(0)
}

func (c *Command) DefaultOutputType() command.OutputType {
	return command.OutputTypeShort
}

func (c *Command) SupportedOutputTypes() []command.OutputType {
	return []command.OutputType{command.OutputTypeData, command.OutputTypeShort}
}

func (c *Command) Examples() []string {
	return []string{
		"# Show free user credits",
	}
}

func (c *Command) Init() error {
	return nil
}

func (c *Command) PreRun(cmd *cobra.Command, args []string) cenclierrors.CencliError {
	var err cenclierrors.CencliError
	c.creditsSvc, err = c.CreditsService()
	if err != nil {
		return err
	}
	// Free user credits are a free-account-only API, so a credential locked to an
	// organization can never read them.
	return c.EnsureFreeAccountAccess(cmd, "To see your organization's credits, run 'censys org credits'.")
}

func (c *Command) Run(cmd *cobra.Command, args []string) cenclierrors.CencliError {
	err := c.WithProgress(
		cmd.Context(),
		c.Logger(cmdName),
		"Fetching user credits...",
		func(pctx context.Context) cenclierrors.CencliError {
			var fetchErr cenclierrors.CencliError
			c.result, fetchErr = c.creditsSvc.GetUserCreditDetails(pctx)
			return fetchErr
		},
	)
	if err != nil {
		return err
	}

	c.PrintAppResponseMeta(c.result.Meta)
	if err := c.PrintData(c, c.result.Data); err != nil {
		return err
	}
	// Only a personal access token can have an organization here.
	if orgID, err := c.ResolveOrgID(flags.OrgSelection{}); err == nil && orgID.IsPresent() && !c.Config().Quiet {
		formatter.Println(formatter.Stderr, "These are your free account's credits. To see your organization's credits, run 'censys org credits'.")
	}
	return nil
}

func (c *Command) RenderShort() cenclierrors.CencliError {
	return c.showUserCredits(c.result)
}
