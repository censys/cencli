package auth

import (
	"github.com/spf13/cobra"

	"github.com/censys/cencli/internal/command"
	"github.com/censys/cencli/internal/pkg/cenclierrors"
	"github.com/censys/cencli/internal/pkg/formatter"
)

type tokenCommand struct {
	*command.BaseCommand
}

var _ command.Command = (*tokenCommand)(nil)

func newTokenCommand(cmdContext *command.Context) *tokenCommand {
	return &tokenCommand{BaseCommand: command.NewBaseCommand(cmdContext)}
}

func (c *tokenCommand) Use() string   { return "token" }
func (c *tokenCommand) Short() string { return "Print the access token of the current credential" }
func (c *tokenCommand) Long() string {
	return `Print the access token that the next command would send, so you can call
the API with other tools. It refreshes or requests the token first if needed.
For a personal access token it prints the token itself.

The output is a secret. Do not paste it into logs or chats.`
}

func (c *tokenCommand) Args() command.PositionalArgs { return command.ExactArgs(0) }

func (c *tokenCommand) DefaultOutputType() command.OutputType { return command.OutputTypeShort }

func (c *tokenCommand) SupportedOutputTypes() []command.OutputType {
	return []command.OutputType{command.OutputTypeShort}
}

func (c *tokenCommand) PreRun(cmd *cobra.Command, args []string) cenclierrors.CencliError {
	return nil
}

func (c *tokenCommand) Run(cmd *cobra.Command, args []string) cenclierrors.CencliError {
	cli, err := c.APIClient()
	if err != nil {
		return err
	}
	token, terr := cli.AccessToken(cmd.Context())
	if terr != nil {
		return cenclierrors.NewCencliError(terr)
	}
	formatter.Println(formatter.Stdout, token)
	return nil
}
