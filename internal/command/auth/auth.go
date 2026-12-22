// Package auth implements the `censys auth` command group, which saves
// credentials as named profiles and chooses the active one.
package auth

import (
	"net/http"
	"time"

	"github.com/spf13/cobra"

	"github.com/censys/cencli/internal/command"
	"github.com/censys/cencli/internal/pkg/cenclierrors"
	"github.com/censys/cencli/internal/pkg/oauth"
)

// newOAuthClient builds the OAuth2 client used by the auth commands. It is a
// package-level indirection so tests can substitute a client backed by a stub
// transport instead of reaching the real authorization server.
var newOAuthClient = func() *oauth.Client {
	return oauth.NewClient(oauth.Config{}, &http.Client{Timeout: 30 * time.Second})
}

type Command struct {
	*command.BaseCommand
}

var _ command.Command = (*Command)(nil)

func NewAuthCommand(cmdContext *command.Context) *Command {
	return &Command{
		BaseCommand: command.NewBaseCommand(cmdContext),
	}
}

func (c *Command) Use() string   { return "auth" }
func (c *Command) Short() string { return "Log in and manage saved profiles" }
func (c *Command) Long() string {
	return `Log in to the Censys Platform and manage saved profiles. A profile holds one
credential: a browser login, a personal access token or a service account.

Commands use the active profile. --profile chooses another saved profile for one
command. When CENSYS_API_TOKEN, or CENSYS_CLIENT_ID and CENSYS_CLIENT_SECRET,
are set, commands use them instead of the active profile.`
}

func (c *Command) Init() error {
	return c.AddSubCommands(
		newLoginCommand(c.Context),
		newStatusCommand(c.Context),
		newListCommand(c.Context),
		newSwitchCommand(c.Context),
		newSetOrgCommand(c.Context),
		newLogoutCommand(c.Context),
		newTokenCommand(c.Context),
	)
}

func (c *Command) Args() command.PositionalArgs { return command.SubcommandArgs() }

func (c *Command) DefaultOutputType() command.OutputType {
	return command.OutputTypeShort
}

func (c *Command) SupportedOutputTypes() []command.OutputType {
	return []command.OutputType{command.OutputTypeShort}
}

func (c *Command) PreRun(cmd *cobra.Command, args []string) cenclierrors.CencliError {
	return nil
}

func (c *Command) Run(cmd *cobra.Command, args []string) cenclierrors.CencliError {
	return cenclierrors.NewCencliError(cmd.Help())
}
