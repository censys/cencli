package auth

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/censys/cencli/internal/app/credits"
	"github.com/censys/cencli/internal/app/organizations"
	"github.com/censys/cencli/internal/command"
	"github.com/censys/cencli/internal/pkg/cenclierrors"
	client "github.com/censys/cencli/internal/pkg/clients/censys"
	"github.com/censys/cencli/internal/pkg/credential"
	"github.com/censys/cencli/internal/pkg/domain/identifiers"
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
