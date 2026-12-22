package auth

import (
	"fmt"

	"github.com/google/uuid"
	"github.com/spf13/cobra"

	"github.com/censys/cencli/internal/command"
	"github.com/censys/cencli/internal/pkg/cenclierrors"
	"github.com/censys/cencli/internal/pkg/credential"
	"github.com/censys/cencli/internal/pkg/flags"
)

type setOrgCommand struct {
	*command.BaseCommand
	noOrg flags.BoolFlag
}

var _ command.Command = (*setOrgCommand)(nil)

func newSetOrgCommand(cmdContext *command.Context) *setOrgCommand {
	return &setOrgCommand{BaseCommand: command.NewBaseCommand(cmdContext)}
}

func (c *setOrgCommand) Use() string { return "set-org [org-id]" }
func (c *setOrgCommand) Short() string {
	return "Set the default organization of a personal access token profile"
}

func (c *setOrgCommand) Long() string {
	return `Set the default organization of a personal access token profile. Commands
use it unless --org-id or --no-org chooses another one. --no-org clears it, so
commands use your free account.

This changes the profile that --profile, CENSYS_PROFILE or the active profile
selects. Browser logins and service accounts are bound when you log in, so they
have no default to change.`
}

func (c *setOrgCommand) Examples() []string {
	return []string{
		"11111111-2222-3333-4444-555555555555",
		"--no-org --profile personal",
	}
}

func (c *setOrgCommand) Args() command.PositionalArgs { return command.RangeArgs(0, 1) }

func (c *setOrgCommand) DefaultOutputType() command.OutputType { return command.OutputTypeShort }

func (c *setOrgCommand) SupportedOutputTypes() []command.OutputType {
	return []command.OutputType{command.OutputTypeShort}
}

func (c *setOrgCommand) Init() error {
	c.noOrg = flags.NewBoolFlag(c.Flags(), "no-org", "", false, "clear the default organization")
	return nil
}

func (c *setOrgCommand) PreRun(cmd *cobra.Command, args []string) cenclierrors.CencliError {
	return nil
}

func (c *setOrgCommand) Run(cmd *cobra.Command, args []string) cenclierrors.CencliError {
	ctx := cmd.Context()
	noOrg, _ := c.noOrg.Value()
	switch {
	case noOrg && len(args) == 1:
		return cenclierrors.NewUsageError(fmt.Errorf("pass an organization ID or --no-org, not both"))
	case !noOrg && len(args) == 0:
		return cenclierrors.NewUsageError(fmt.Errorf("pass an organization ID, or --no-org to clear the default"))
	}

	sel, err := c.SelectCredential(ctx)
	if err != nil {
		return cenclierrors.NewCencliError(err)
	}
	if sel.Info.Kind != credential.KindPersonalAccessToken {
		return cenclierrors.NewCencliError(fmt.Errorf(
			"%s set-org works only with personal access tokens. To use another organization, run 'censys auth login --profile <name>'",
			command.CredentialBinding(sel.Info)))
	}
	if sel.Profile == nil {
		return cenclierrors.NewCencliError(fmt.Errorf(
			"the token comes from %s, not a saved profile. Set %s instead", credential.EnvAPIToken, credential.EnvOrgID))
	}

	orgID, orgName := "", ""
	if !noOrg {
		id, perr := uuid.Parse(args[0])
		if perr != nil {
			return cenclierrors.NewUsageError(fmt.Errorf("%q is not an organization ID", args[0]))
		}
		token, perr := credential.ParsePersonalAccessToken(sel.Profile.Credential)
		if perr != nil {
			return cenclierrors.NewCencliError(perr)
		}
		name, cerr := organizationName(ctx, c.Context, token, id.String())
		if cerr != nil {
			return rejected(cerr, fmt.Sprintf(
				"the default organization was not changed. The token cannot read the organization %q", id.String()))
		}
		orgID, orgName = id.String(), name
	}
	if err := c.Store().UpdateProfileOrg(ctx, sel.Profile.ID, orgID, orgName); err != nil {
		return cenclierrors.NewCencliError(err)
	}

	if noOrg {
		printDone(c.Context, "The profile %q has no default organization now. Commands use your free account unless you pass --org-id.", sel.Profile.Name)
	} else {
		printDone(c.Context, "The default organization of the profile %q is now %q.", sel.Profile.Name, orgLabel(orgID, orgName))
	}
	warnOrgIDEnv(c.Context)
	return nil
}
