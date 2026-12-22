package auth

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/censys/cencli/internal/command"
	"github.com/censys/cencli/internal/pkg/cenclierrors"
	"github.com/censys/cencli/internal/pkg/credential"
	"github.com/censys/cencli/internal/pkg/formatter"
	"github.com/censys/cencli/internal/pkg/oauth"
	"github.com/censys/cencli/internal/store"
)

type logoutCommand struct {
	*command.BaseCommand
}

var _ command.Command = (*logoutCommand)(nil)

func newLogoutCommand(cmdContext *command.Context) *logoutCommand {
	return &logoutCommand{
		BaseCommand: command.NewBaseCommand(cmdContext),
	}
}

func (c *logoutCommand) Use() string   { return "logout [profile]" }
func (c *logoutCommand) Short() string { return "Remove a saved profile" }
func (c *logoutCommand) Long() string {
	return `Remove a saved profile. With no name, this removes the profile that the
next command would use: the one named by --profile or CENSYS_PROFILE, or the
active profile.

For a browser login, this also revokes the login with the authorization server.
If the removed profile was active, no profile is active afterwards. Run
"censys auth switch" or "censys auth login" to choose one.`
}

func (c *logoutCommand) Examples() []string {
	return []string{
		"                                # the profile the next command would use",
		"acme",
	}
}

func (c *logoutCommand) Args() command.PositionalArgs { return command.RangeArgs(0, 1) }

func (c *logoutCommand) DefaultOutputType() command.OutputType {
	return command.OutputTypeShort
}

func (c *logoutCommand) SupportedOutputTypes() []command.OutputType {
	return []command.OutputType{command.OutputTypeShort}
}

func (c *logoutCommand) PreRun(cmd *cobra.Command, args []string) cenclierrors.CencliError {
	return nil
}

func (c *logoutCommand) Run(cmd *cobra.Command, args []string) cenclierrors.CencliError {
	ctx := cmd.Context()
	if len(args) == 1 && c.ProfileFlag() != "" {
		return cenclierrors.NewUsageError(errors.New("pass a profile name or --profile, not both"))
	}

	var p *store.Profile
	if len(args) == 1 {
		found, err := c.Store().GetProfileByName(ctx, args[0])
		if errors.Is(err, store.ErrProfileNotFound) {
			return cenclierrors.NewCencliError(fmt.Errorf("there is no profile named %q. Run `censys auth list` to see your profiles", args[0]))
		}
		if err != nil {
			return cenclierrors.NewCencliError(err)
		}
		p = found
	} else {
		sel, err := c.SelectCredential(ctx)
		if errors.Is(err, credential.ErrNoCredential) {
			formatter.Printf(formatter.Stdout, "No profile is active, so there is nothing to remove.\n")
			return nil
		}
		if err != nil {
			return cenclierrors.NewCencliError(err)
		}
		if sel.Profile == nil {
			return cenclierrors.NewCencliError(fmt.Errorf(
				"the credential comes from environment variables, not a saved profile. Unset %s, or %s and %s, to stop using it",
				credential.EnvAPIToken, credential.EnvClientID, credential.EnvClientSecret))
		}
		p = sel.Profile
	}

	active, err := c.Store().GetActiveProfile(ctx)
	if err != nil && !errors.Is(err, store.ErrProfileNotFound) {
		return cenclierrors.NewCencliError(err)
	}
	wasActive := err == nil && active.ID == p.ID

	if p.Kind == store.ProfileKindBrowser {
		// Revoking the refresh token ends the whole grant with the
		// authorization server. Removing the profile below is what logs out.
		if sess, err := oauth.ParseSession(p.Credential); err == nil {
			token := sess.RefreshToken
			if token == "" {
				token = sess.AccessToken
			}
			if err := newOAuthClient().Revoke(ctx, token); err != nil {
				printWarning("Failed to revoke the login with the authorization server: %v", err)
			}
		}
	}

	if err := c.Store().DeleteProfile(ctx, p.ID); err != nil {
		return cenclierrors.NewCencliError(fmt.Errorf("failed to remove the profile %q: %w", p.Name, err))
	}

	printDone(c.Context, "Removed the profile %q.", p.Name)
	if wasActive && !c.Config().Quiet {
		formatter.Printf(formatter.Stdout, "No profile is active now. Run `censys auth switch <profile>` or `censys auth login` to choose one.\n")
	}
	return nil
}
