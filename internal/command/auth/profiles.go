package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/google/uuid"

	"github.com/censys/cencli/internal/app/credits"
	"github.com/censys/cencli/internal/app/organizations"
	"github.com/censys/cencli/internal/command"
	"github.com/censys/cencli/internal/pkg/cenclierrors"
	client "github.com/censys/cencli/internal/pkg/clients/censys"
	"github.com/censys/cencli/internal/pkg/credential"
	"github.com/censys/cencli/internal/pkg/domain/identifiers"
	"github.com/censys/cencli/internal/pkg/formatter"
	"github.com/censys/cencli/internal/pkg/styles"
	"github.com/censys/cencli/internal/store"
)

// defaultProfileName names a profile created without --profile.
const defaultProfileName = "default"

// checkClient builds an API client that authenticates with one access token,
// used to check a credential before it is saved. Tests replace it.
var checkClient = func(c *command.Context, token string) (client.Client, error) {
	return client.NewCensysSDK(c.Store(), c.Config(), credential.Selection{
		Info:  credential.Info{Kind: credential.KindPersonalAccessToken},
		Token: token,
	})
}

// targetProfileName returns the profile that login creates: the --profile
// value, or "default".
func targetProfileName(c *command.Context) (string, cenclierrors.CencliError) {
	name := c.ProfileFlag()
	if name == "" {
		name = defaultProfileName
	}
	if !store.ValidProfileName(name) {
		return "", cenclierrors.NewUsageError(fmt.Errorf(
			"%q is not a valid profile name: use lower-case letters, digits, '-' and '_', starting with a letter or digit", name))
	}
	return name, nil
}

// organizationName checks that token can read the organization and returns
// its name. The organization details call is free.
func organizationName(ctx context.Context, c *command.Context, token, orgID string) (string, cenclierrors.CencliError) {
	uid, err := uuid.Parse(orgID)
	if err != nil {
		return "", cenclierrors.NewCencliError(fmt.Errorf("%q is not an organization ID", orgID))
	}
	cli, err := checkClient(c, token)
	if err != nil {
		return "", cenclierrors.NewCencliError(err)
	}
	res, cerr := organizations.New(cli).GetOrganizationDetails(ctx, identifiers.NewOrganizationID(uid), false)
	if cerr != nil {
		return "", cerr
	}
	return res.Data.Name, nil
}

// checkPersonalAccessToken checks that the token works with a free call that
// needs no organization.
func checkPersonalAccessToken(ctx context.Context, c *command.Context, token string) cenclierrors.CencliError {
	cli, err := checkClient(c, token)
	if err != nil {
		return cenclierrors.NewCencliError(err)
	}
	_, cerr := credits.New(cli).GetUserCreditDetails(ctx)
	return cerr
}

// existingProfile returns the saved profile with this name, or nil.
func existingProfile(ctx context.Context, c *command.Context, name string) (*store.Profile, cenclierrors.CencliError) {
	p, err := c.Store().GetProfileByName(ctx, name)
	if errors.Is(err, store.ErrProfileNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, cenclierrors.NewCencliError(err)
	}
	return p, nil
}

// orgLabel returns the organization's name, or its ID when the name is unknown.
func orgLabel(orgID, orgName string) string {
	if orgName != "" {
		return orgName
	}
	return orgID
}

// printDone prints a confirmation on stdout, styled like other commands',
// unless --quiet is set.
func printDone(c *command.Context, format string, a ...any) {
	if c.Config().Quiet {
		return
	}
	formatter.Println(formatter.Stdout, styles.GlobalStyles.Signature.Render(fmt.Sprintf(format, a...)))
}

// printWarning prints a warning on stderr, styled like other commands'.
func printWarning(format string, a ...any) {
	formatter.Println(formatter.Stderr, styles.GlobalStyles.Warning.Render(fmt.Sprintf(format, a...)))
}

// refused reports whether an HTTP status means the server refused the request:
// a 4xx other than 429. Rate limits and outages are not refusals.
func refused(status int) bool {
	return status >= 400 && status < 500 && status != http.StatusTooManyRequests
}

// rejected adds msg to an error when the API refused the request. Any other
// failure, such as a network error, a rate limit or an outage, is returned
// unchanged.
func rejected(err cenclierrors.CencliError, msg string) cenclierrors.CencliError {
	var apiErr client.ClientError
	if !errors.As(err, &apiErr) {
		return err
	}
	if code, ok := apiErr.StatusCode().Get(); !ok || !refused(int(code)) {
		return err
	}
	return cenclierrors.NewCencliError(fmt.Errorf("%s: %s", msg, err.Error()))
}

// warnProfileOverride warns when environment variables make commands use another
// credential than the active profile, named active.
func warnProfileOverride(c *command.Context, active string) {
	if c.Getenv(credential.EnvAPIToken) != "" || c.Getenv(credential.EnvClientID) != "" {
		printWarning("Credential environment variables are set, so commands use them instead of the active profile.")
	} else if name := c.Getenv(credential.EnvProfile); name != "" && name != active {
		printWarning("%s is set to %q, so commands use that profile instead.", credential.EnvProfile, name)
	}
}

// warnOrgIDEnv warns when CENSYS_ORG_ID overrides a token profile's default
// organization.
func warnOrgIDEnv(c *command.Context) {
	if org := c.Getenv(credential.EnvOrgID); org != "" {
		printWarning("%s is set to %q, so commands use that organization instead.", credential.EnvOrgID, org)
	}
}
