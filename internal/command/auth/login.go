package auth

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/samber/mo"
	"github.com/spf13/cobra"

	"github.com/censys/cencli/internal/command"
	"github.com/censys/cencli/internal/pkg/browser"
	"github.com/censys/cencli/internal/pkg/cenclierrors"
	"github.com/censys/cencli/internal/pkg/credential"
	"github.com/censys/cencli/internal/pkg/flags"
	"github.com/censys/cencli/internal/pkg/formatter"
	"github.com/censys/cencli/internal/pkg/secretinput"
	"github.com/censys/cencli/internal/pkg/ui/form"
	"github.com/censys/cencli/internal/store"
)

type loginCommand struct {
	*command.BaseCommand
	flags loginCommandFlags
}

type loginCommandFlags struct {
	withToken flags.BoolFlag
	clientID  flags.StringFlag
	orgID     flags.UUIDFlag
	noBrowser flags.BoolFlag
	replace   flags.BoolFlag
}

var _ command.Command = (*loginCommand)(nil)

func newLoginCommand(cmdContext *command.Context) *loginCommand {
	return &loginCommand{
		BaseCommand: command.NewBaseCommand(cmdContext),
	}
}

func (c *loginCommand) Use() string   { return "login" }
func (c *loginCommand) Short() string { return "Save a credential as a profile and make it active" }
func (c *loginCommand) Long() string {
	return `Save a credential as a profile and make it the active profile.

With no flags, this logs in with your browser. On the consent page you choose
one organization or your free account, and the profile is bound to that choice.
Tokens are refreshed automatically.

--with-token saves a personal access token. It reads the token from stdin, or
asks for it with hidden input in a terminal. --org-id sets the profile's
default organization.

--client-id saves a Service Account. It reads the client secret from stdin, or
asks for it with hidden input in a terminal. The profile is bound to the
Service Account's organization.

The profile is named "default" unless --profile names another one. Logging in
again to an existing profile replaces it, after asking in a terminal. Outside
a terminal, pass --replace.`
}

func (c *loginCommand) Examples() []string {
	return []string{
		"                                # browser login, profile \"default\"",
		"--profile acme",
		"--with-token < token.txt",
		"--with-token --org-id 11111111-2222-3333-4444-555555555555",
		"--client-id 1a2b3c4d-0000-0000-0000-000000000000 < secret.txt",
	}
}

func (c *loginCommand) Args() command.PositionalArgs { return command.ExactArgs(0) }

func (c *loginCommand) DefaultOutputType() command.OutputType {
	return command.OutputTypeShort
}

func (c *loginCommand) SupportedOutputTypes() []command.OutputType {
	return []command.OutputType{command.OutputTypeShort}
}

func (c *loginCommand) Init() error {
	c.flags.withToken = flags.NewBoolFlag(c.Flags(), "with-token", "", false,
		"save a personal access token, read from stdin or a hidden prompt")
	c.flags.clientID = flags.NewStringFlag(c.Flags(), false, "client-id", "", "",
		"save a Service Account with this client ID; the secret is read from stdin or a hidden prompt")
	c.flags.orgID = flags.NewUUIDFlag(c.Flags(), false, "org-id", "o", mo.None[uuid.UUID](),
		"default organization for a personal access token profile (with --with-token)")
	c.flags.noBrowser = flags.NewBoolFlag(c.Flags(), "no-browser", "", false,
		"print the login URL instead of opening a browser")
	c.flags.replace = flags.NewBoolFlag(c.Flags(), "replace", "", false,
		"replace an existing profile with the same name without asking")
	return nil
}

func (c *loginCommand) PreRun(cmd *cobra.Command, args []string) cenclierrors.CencliError {
	return nil
}

func (c *loginCommand) Run(cmd *cobra.Command, args []string) cenclierrors.CencliError {
	ctx := cmd.Context()
	withToken, _ := c.flags.withToken.Value()
	clientID, err := c.flags.clientID.Value()
	if err != nil {
		return err
	}
	orgID, err := c.flags.orgID.Value()
	if err != nil {
		return err
	}
	noBrowser, _ := c.flags.noBrowser.Value()

	switch {
	case cmd.Flags().Changed("client-id") && clientID == "":
		return cenclierrors.NewUsageError(fmt.Errorf("--client-id needs a value"))
	case withToken && clientID != "":
		return flags.NewConflictingFlagsError("with-token", "client-id")
	case orgID.IsPresent() && !withToken:
		return cenclierrors.NewUsageError(fmt.Errorf("--org-id applies only with --with-token"))
	case noBrowser && (withToken || clientID != ""):
		return cenclierrors.NewUsageError(fmt.Errorf("--no-browser applies only to the browser login"))
	}

	name, err := targetProfileName(c.Context)
	if err != nil {
		return err
	}
	replaceID, err := c.confirmReplace(cmd, name)
	if err != nil {
		return err
	}

	var p store.Profile
	switch {
	case withToken:
		p, err = c.tokenProfile(cmd, orgID)
	case clientID != "":
		p, err = c.serviceAccountProfile(cmd, clientID)
	default:
		p, err = c.browserProfile(ctx, noBrowser)
	}
	if err != nil {
		return err
	}
	p.Name = name

	saved, saveErr := c.Store().SaveProfile(ctx, p, replaceID)
	if errors.Is(saveErr, store.ErrProfileExists) {
		return cenclierrors.NewCencliError(fmt.Errorf(
			"another command saved the profile %q while you logged in. Run the login again to replace it", name))
	}
	if saveErr != nil {
		return cenclierrors.NewCencliError(saveErr)
	}
	c.printSaved(saved)
	return nil
}

// confirmReplace returns the ID of the existing profile with this name that
// login may replace, or 0 if there is none. It asks in a terminal, and
// requires --replace outside one.
func (c *loginCommand) confirmReplace(cmd *cobra.Command, name string) (int64, cenclierrors.CencliError) {
	existing, err := existingProfile(cmd.Context(), c.Context, name)
	if err != nil || existing == nil {
		return 0, err
	}
	if replace, _ := c.flags.replace.Value(); replace {
		return existing.ID, nil
	}
	if !secretinput.IsTerminal(cmd.InOrStdin()) {
		return 0, cenclierrors.NewUsageError(fmt.Errorf(
			"the profile %q already exists. Pass --replace to replace it, or --profile to choose another name", name))
	}
	ok, cerr := form.Confirm(cmd.Context(), fmt.Sprintf("Replace the profile %q (%s)?", name, kindLabel(existing.Kind)))
	if cerr != nil {
		return 0, cenclierrors.NewCencliError(cerr)
	}
	if !ok {
		return 0, cenclierrors.NewCencliError(fmt.Errorf("login cancelled; the profile %q was not changed", name))
	}
	return existing.ID, nil
}

func (c *loginCommand) browserProfile(ctx context.Context, noBrowser bool) (store.Profile, cenclierrors.CencliError) {
	sess, loginErr := newOAuthClient().Login(ctx, func(authorizeURL string) error {
		if noBrowser {
			formatter.Printf(formatter.Stdout, "Go to the following link in your browser:\n\n    %s\n\nWaiting for login to complete...\n", authorizeURL)
			return nil
		}
		formatter.Printf(formatter.Stdout, "Your browser has been opened to visit:\n\n    %s\n\nWaiting for login to complete...\n", authorizeURL)
		if openErr := browser.Open(authorizeURL); openErr != nil {
			formatter.Printf(formatter.Stderr, "⚠️  Could not open your browser (%v) - open the link above manually.\n", openErr)
		}
		return nil
	})
	if loginErr != nil {
		return store.Profile{}, cenclierrors.NewCencliError(fmt.Errorf("login failed: %w", loginErr))
	}

	// The token carries only the organization ID. Look up the name once with
	// the new session's own token, so status and list can show it offline.
	if sess.OrgID != "" {
		if name, err := organizationName(ctx, c.Context, sess.AccessToken, sess.OrgID); err == nil {
			sess.OrgName = name
		}
	}
	value, err := sess.Marshal()
	if err != nil {
		return store.Profile{}, cenclierrors.NewCencliError(err)
	}
	if sess.RefreshToken == "" {
		formatter.Printf(formatter.Stderr, "⚠️  No refresh token was granted; you will need to log in again when the login expires.\n")
	}
	return store.Profile{
		Kind:       store.ProfileKindBrowser,
		Credential: value,
		OrgID:      sess.OrgID,
		OrgName:    sess.OrgName,
	}, nil
}

func (c *loginCommand) tokenProfile(cmd *cobra.Command, orgID mo.Option[uuid.UUID]) (store.Profile, cenclierrors.CencliError) {
	ctx := cmd.Context()
	token, err := secretinput.Read(cmd.InOrStdin(), formatter.Stderr, "Personal access token")
	if err != nil {
		return store.Profile{}, cenclierrors.NewUsageError(err)
	}

	p := store.Profile{Kind: store.ProfileKindPersonalAccessToken}
	if orgID.IsPresent() {
		p.OrgID = orgID.MustGet().String()
		name, cerr := organizationName(ctx, c.Context, token, p.OrgID)
		if cerr != nil {
			return store.Profile{}, checkFailed("personal access token", cerr)
		}
		p.OrgName = name
	} else if cerr := checkPersonalAccessToken(ctx, c.Context, token); cerr != nil {
		return store.Profile{}, checkFailed("personal access token", cerr)
	}

	value, merr := credential.MarshalPersonalAccessToken(token)
	if merr != nil {
		return store.Profile{}, cenclierrors.NewCencliError(merr)
	}
	p.Credential = value
	return p, nil
}

func (c *loginCommand) serviceAccountProfile(cmd *cobra.Command, clientID string) (store.Profile, cenclierrors.CencliError) {
	ctx := cmd.Context()
	secret, err := secretinput.Read(cmd.InOrStdin(), formatter.Stderr, "Client secret")
	if err != nil {
		return store.Profile{}, cenclierrors.NewUsageError(err)
	}

	oauthClient := newOAuthClient()
	tok, err := oauthClient.ServiceAccountToken(ctx, clientID, secret)
	if err != nil {
		return store.Profile{}, cenclierrors.NewCencliError(fmt.Errorf("the client ID and secret were rejected: %w", err))
	}
	orgID, err := oauthClient.UserInfoOrgID(ctx, tok.AccessToken)
	if err != nil {
		return store.Profile{}, cenclierrors.NewCencliError(err)
	}
	orgName, _ := organizationName(ctx, c.Context, tok.AccessToken, orgID)

	sa := credential.ServiceAccount{
		ClientID:     clientID,
		ClientSecret: secret,
		AccessToken:  tok.AccessToken,
		ExpiresAt:    tok.Expiry,
	}
	value, merr := sa.Marshal()
	if merr != nil {
		return store.Profile{}, cenclierrors.NewCencliError(merr)
	}
	return store.Profile{
		Kind:       store.ProfileKindServiceAccount,
		Credential: value,
		OrgID:      orgID,
		OrgName:    orgName,
	}, nil
}

func (c *loginCommand) printSaved(p *store.Profile) {
	switch p.Kind {
	case store.ProfileKindBrowser:
		formatter.Printf(formatter.Stdout, "\n✅ Saved your browser login as the profile [%s], which is now active.\n", p.Name)
	case store.ProfileKindPersonalAccessToken:
		formatter.Printf(formatter.Stdout, "✅ Saved your personal access token as the profile [%s], which is now active.\n", p.Name)
	case store.ProfileKindServiceAccount:
		formatter.Printf(formatter.Stdout, "✅ Saved the Service Account as the profile [%s], which is now active.\n", p.Name)
	}
	switch {
	case p.Kind == store.ProfileKindPersonalAccessToken && p.OrgID != "":
		formatter.Printf(formatter.Stdout, "Its default organization is [%s]. Use --org-id or --no-org to choose another for one command.\n", orgLabel(p.OrgID, p.OrgName))
	case p.Kind == store.ProfileKindPersonalAccessToken:
		formatter.Printf(formatter.Stdout, "It uses your free account unless you pass --org-id, or set a default with 'censys auth set-org'.\n")
	case p.OrgID != "":
		formatter.Printf(formatter.Stdout, "It is bound to the organization [%s].\n", orgLabel(p.OrgID, p.OrgName))
	default:
		formatter.Printf(formatter.Stdout, "It is bound to your free account.\n")
	}
}

// checkFailed explains that a credential was not saved because the API
// rejected it.
func checkFailed(what string, err cenclierrors.CencliError) cenclierrors.CencliError {
	return cenclierrors.NewCencliError(fmt.Errorf("the %s was not saved because the check failed: %s", what, err.Error()))
}
