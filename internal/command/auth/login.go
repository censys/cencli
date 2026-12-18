package auth

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/google/uuid"
	"github.com/samber/mo"
	"github.com/spf13/cobra"

	"github.com/censys/cencli/internal/command"
	"github.com/censys/cencli/internal/pkg/browser"
	"github.com/censys/cencli/internal/pkg/cenclierrors"
	"github.com/censys/cencli/internal/pkg/credential"
	"github.com/censys/cencli/internal/pkg/flags"
	"github.com/censys/cencli/internal/pkg/formatter"
	"github.com/censys/cencli/internal/pkg/oauth"
	"github.com/censys/cencli/internal/pkg/secretinput"
	"github.com/censys/cencli/internal/pkg/term"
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

--client-id saves a service account. It reads the client secret from stdin, or
asks for it with hidden input in a terminal. The profile is bound to the
service account's organization.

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
		"save a service account with this client ID; the secret is read from stdin or a hidden prompt")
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
	replaceID, proceed, err := c.confirmReplace(cmd, name)
	if err != nil || !proceed {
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
// requires --replace outside one. proceed is false when the user declines.
func (c *loginCommand) confirmReplace(cmd *cobra.Command, name string) (replaceID int64, proceed bool, _ cenclierrors.CencliError) {
	existing, err := existingProfile(cmd.Context(), c.Context, name)
	if err != nil || existing == nil {
		return 0, err == nil, err
	}
	if replace, _ := c.flags.replace.Value(); replace {
		return existing.ID, true, nil
	}
	if in, ok := cmd.InOrStdin().(*os.File); !ok || !term.IsTTY(in) {
		return 0, false, cenclierrors.NewUsageError(fmt.Errorf(
			"the profile %q already exists. Pass --replace to replace it, or --profile to choose another name", name))
	}
	ok, cerr := form.Confirm(cmd.Context(), fmt.Sprintf("Replace the profile %q (%s)?", name, kindLabel(existing.Kind)))
	if errors.Is(cerr, form.ErrUserAborted) {
		return 0, false, cenclierrors.NewInterruptedError()
	}
	if cerr != nil {
		return 0, false, cenclierrors.NewCencliError(cerr)
	}
	if !ok {
		formatter.Printf(formatter.Stderr, "Login cancelled. The profile %q was not changed.\n", name)
		return 0, false, nil
	}
	return existing.ID, true, nil
}

func (c *loginCommand) browserProfile(ctx context.Context, noBrowser bool) (store.Profile, cenclierrors.CencliError) {
	sess, loginErr := newOAuthClient().Login(ctx, func(authorizeURL string) error {
		if noBrowser {
			formatter.Printf(formatter.Stdout, "Go to the following link in your browser:\n\n    %s\n\nWaiting for login to complete...\n", authorizeURL)
			return nil
		}
		formatter.Printf(formatter.Stdout, "Opening your browser to:\n\n    %s\n\nWaiting for login to complete...\n", authorizeURL)
		if openErr := browser.Open(authorizeURL); openErr != nil {
			printWarning("Could not open your browser (%v). Open the link above manually.", openErr)
		}
		return nil
	})
	if errors.Is(loginErr, context.Canceled) {
		return store.Profile{}, cenclierrors.NewInterruptedError()
	}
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
		printWarning("No refresh token was granted. You will need to log in again when the login expires.")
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
	token, err := readSecret(cmd, "Personal access token")
	if err != nil {
		return store.Profile{}, err
	}

	p := store.Profile{Kind: store.ProfileKindPersonalAccessToken}
	if orgID.IsPresent() {
		p.OrgID = orgID.MustGet().String()
		name, cerr := organizationName(ctx, c.Context, token, p.OrgID)
		if cerr != nil {
			return store.Profile{}, rejected(cerr, fmt.Sprintf(
				"the personal access token was not saved. It cannot read the organization %q", p.OrgID))
		}
		p.OrgName = name
	} else if cerr := checkPersonalAccessToken(ctx, c.Context, token); cerr != nil {
		return store.Profile{}, rejected(cerr, "the personal access token was not saved. The API rejected it")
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
	secret, cerr := readSecret(cmd, "Client secret")
	if cerr != nil {
		return store.Profile{}, cerr
	}

	oauthClient := newOAuthClient()
	tok, err := oauthClient.ServiceAccountToken(ctx, clientID, secret)
	var serverErr *oauth.ServerError
	if errors.As(err, &serverErr) && refused(serverErr.StatusCode) {
		return store.Profile{}, cenclierrors.NewCencliError(fmt.Errorf("the client ID and secret were rejected: %w", err))
	}
	if err != nil {
		return store.Profile{}, cenclierrors.NewCencliError(err)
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
	if !c.Config().Quiet {
		c.describeSaved(p)
	}
	warnProfileOverride(c.Context, p.Name)
	if p.Kind == store.ProfileKindPersonalAccessToken {
		warnOrgIDEnv(c.Context)
	}
}

func (c *loginCommand) describeSaved(p *store.Profile) {
	if p.Kind == store.ProfileKindBrowser {
		formatter.Println(formatter.Stdout)
	}
	printDone(c.Context, "Saved your %s as the profile %q. It is now active.", kindLabel(p.Kind), p.Name)
	switch {
	case p.Kind == store.ProfileKindPersonalAccessToken && p.OrgID != "":
		formatter.Printf(formatter.Stdout, "Its default organization is %q. Use --org-id or --no-org to choose another for one command.\n", orgLabel(p.OrgID, p.OrgName))
	case p.Kind == store.ProfileKindPersonalAccessToken:
		formatter.Printf(formatter.Stdout, "It uses your free account unless you pass --org-id, or set a default with 'censys auth set-org'.\n")
	case p.OrgID != "":
		formatter.Printf(formatter.Stdout, "It is bound to the organization %q.\n", orgLabel(p.OrgID, p.OrgName))
	default:
		formatter.Printf(formatter.Stdout, "It is bound to your free account.\n")
	}
}

// readSecret reads a secret from stdin or a hidden prompt.
func readSecret(cmd *cobra.Command, label string) (string, cenclierrors.CencliError) {
	secret, err := secretinput.Read(cmd.Context(), cmd.InOrStdin(), formatter.Stderr, label)
	if errors.Is(err, context.Canceled) {
		return "", cenclierrors.NewInterruptedError()
	}
	if err != nil {
		return "", cenclierrors.NewUsageError(err)
	}
	return secret, nil
}
