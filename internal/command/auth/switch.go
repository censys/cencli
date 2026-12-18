package auth

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/censys/cencli/internal/command"
	"github.com/censys/cencli/internal/pkg/cenclierrors"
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
	if c.ProfileFlag() != "" {
		return cenclierrors.NewUsageError(errors.New("--profile does not apply to this command. Pass the profile name as the argument only"))
	}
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

	printDone(c.Context, "The profile %q (%s) is now active.", p.Name, kindLabel(p.Kind))
	warnProfileOverride(c.Context, p.Name)
	return nil
}
