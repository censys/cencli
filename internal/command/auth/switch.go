package auth

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/censys/cencli/internal/command"
	"github.com/censys/cencli/internal/pkg/cenclierrors"
	"github.com/censys/cencli/internal/pkg/credential"
	"github.com/censys/cencli/internal/pkg/formatter"
	"github.com/censys/cencli/internal/store"
)

type switchCommand struct {
	*command.BaseCommand
}

var _ command.Command = (*switchCommand)(nil)

func newSwitchCommand(cmdContext *command.Context) *switchCommand {
	return &switchCommand{BaseCommand: command.NewBaseCommand(cmdContext)}
}

func (c *switchCommand) Use() string   { return "switch <profile>" }
func (c *switchCommand) Short() string { return "Make a saved profile active" }
func (c *switchCommand) Long() string {
	return `Make a saved profile active. Commands use the active profile unless
--profile, CENSYS_PROFILE or credential environment variables choose another
credential.`
}

func (c *switchCommand) Examples() []string { return []string{"acme"} }

func (c *switchCommand) Args() command.PositionalArgs { return command.ExactArgs(1) }

func (c *switchCommand) DefaultOutputType() command.OutputType { return command.OutputTypeShort }

func (c *switchCommand) SupportedOutputTypes() []command.OutputType {
	return []command.OutputType{command.OutputTypeShort}
}

func (c *switchCommand) PreRun(cmd *cobra.Command, args []string) cenclierrors.CencliError {
	return nil
}

func (c *switchCommand) Run(cmd *cobra.Command, args []string) cenclierrors.CencliError {
	ctx := cmd.Context()
	p, err := c.Store().GetProfileByName(ctx, args[0])
	if errors.Is(err, store.ErrProfileNotFound) {
		return cenclierrors.NewCencliError(fmt.Errorf("there is no profile named %q. Run `censys auth list` to see your profiles", args[0]))
	}
	if err != nil {
		return cenclierrors.NewCencliError(err)
	}
	if err := c.Store().SetActiveProfile(ctx, p.ID); err != nil {
		return cenclierrors.NewCencliError(err)
	}

	formatter.Printf(formatter.Stdout, "✅ The profile [%s] is now active: a %s.\n", p.Name, kindLabel(p.Kind))
	if c.Getenv(credential.EnvAPIToken) != "" || c.Getenv(credential.EnvClientID) != "" {
		formatter.Printf(formatter.Stderr, "⚠️  Credential environment variables are set, so commands use them instead of the active profile.\n")
	} else if name := c.Getenv(credential.EnvProfile); name != "" && name != p.Name {
		formatter.Printf(formatter.Stderr, "⚠️  %s is set to %q, so commands use that profile instead.\n", credential.EnvProfile, name)
	}
	return nil
}
