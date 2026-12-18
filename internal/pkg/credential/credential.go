// Package credential chooses the credential a command authenticates with and
// describes its organization scope. This is store/domain policy, kept out of
// the SDK-client layer.
package credential

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	authdom "github.com/censys/cencli/internal/pkg/domain/auth"
	"github.com/censys/cencli/internal/pkg/oauth"
	"github.com/censys/cencli/internal/store"
)

// Environment variables that supply credentials without a saved profile.
const (
	EnvAPIToken     = "CENSYS_API_TOKEN"
	EnvClientID     = "CENSYS_CLIENT_ID"
	EnvClientSecret = "CENSYS_CLIENT_SECRET"
	EnvOrgID        = "CENSYS_ORG_ID"
	EnvProfile      = "CENSYS_PROFILE"
)

// Kind identifies the type of credential authenticating requests. It is the
// saved profile's kind, and KindNone means no credential.
type Kind = store.ProfileKind

const (
	KindNone                Kind = ""
	KindPersonalAccessToken      = store.ProfileKindPersonalAccessToken
	KindBrowser                  = store.ProfileKindBrowser
	KindServiceAccount           = store.ProfileKindServiceAccount
)

// Source says where the chosen credential came from. Its value is the name
// used in structured output.
type Source string

const (
	// SourceFlag is a profile named with --profile.
	SourceFlag Source = "flag"
	// SourceEnv is a credential in CENSYS_API_TOKEN or CENSYS_CLIENT_ID.
	SourceEnv Source = "environment"
	// SourceProfileEnv is a profile named with CENSYS_PROFILE.
	SourceProfileEnv Source = "profile_environment"
	// SourceActive is the active profile.
	SourceActive Source = "active_profile"
)

// Info describes the chosen credential for scoping and display decisions.
type Info struct {
	Kind   Kind
	Source Source
	// Profile is the saved profile's name, or empty for environment credentials.
	Profile string
	// Account is the browser login's email address or the service account's
	// client ID.
	Account string
	// OrgID is the organization a browser login or service account is bound to.
	// For a personal access token it is the default organization, from
	// CENSYS_ORG_ID or the profile. Empty means none.
	OrgID   string
	OrgName string
}

// AllowsManualOrg reports whether the organization may be chosen per request
// with --org-id or --no-org.
//
// Only a personal access token works that way, because it is the one credential
// that is not organization-scoped. KindNone is included because no credential is
// configured at all, so the command fails on authentication rather than here.
// This is deliberately an allowlist: a kind added later is restrictive by default.
func (i Info) AllowsManualOrg() bool {
	return i.Kind == KindPersonalAccessToken || i.Kind == KindNone
}

// IsBoundToOrg reports whether the credential can act only on one organization.
// A service account always is, even before its organization ID is known.
func (i Info) IsBoundToOrg() bool {
	return i.Kind == KindServiceAccount || (i.Kind == KindBrowser && i.OrgID != "")
}

// IsBoundToFreeAccount reports whether the credential is a browser login locked
// to the user's free account.
func (i Info) IsBoundToFreeAccount() bool {
	return i.Kind == KindBrowser && i.OrgID == ""
}

// Selection is the credential a command will use.
type Selection struct {
	Info Info
	// Profile is the saved profile, or nil for environment credentials.
	Profile *store.Profile
	// Token is a personal access token from CENSYS_API_TOKEN.
	Token string
	// ClientID and ClientSecret are a service account from the environment.
	ClientID     string
	ClientSecret string
}

// ErrNoCredential is returned when no credential is configured.
var ErrNoCredential = authdom.ErrAuthNotFound

// ErrNoActiveProfile is returned when profiles are saved but none is active.
// It matches ErrNoCredential.
var ErrNoActiveProfile = fmt.Errorf("%w: no profile is active", ErrNoCredential)

// UnknownProfileError is returned when --profile or CENSYS_PROFILE names a
// profile that does not exist.
type UnknownProfileError struct {
	Name   string
	Source Source
}

func (e *UnknownProfileError) Error() string {
	from := "--profile"
	if e.Source == SourceProfileEnv {
		from = EnvProfile
	}
	return fmt.Sprintf("%s names the profile %q, which does not exist. Run `censys auth list` to see your profiles", from, e.Name)
}

// Select chooses the credential in this order: the profile named by --profile,
// credentials in environment variables, the profile named by CENSYS_PROFILE,
// then the active profile. It returns ErrNoCredential when none applies.
func Select(ctx context.Context, ds store.Store, profileFlag string, getenv func(string) string) (Selection, error) {
	if profileFlag != "" {
		return selectProfile(ctx, ds, profileFlag, SourceFlag, getenv)
	}

	token, clientID, clientSecret := getenv(EnvAPIToken), getenv(EnvClientID), getenv(EnvClientSecret)
	switch {
	case token != "" && (clientID != "" || clientSecret != ""):
		return Selection{}, fmt.Errorf("set either %s or %s with %s, not both", EnvAPIToken, EnvClientID, EnvClientSecret)
	case (clientID == "") != (clientSecret == ""):
		return Selection{}, fmt.Errorf("set both %s and %s", EnvClientID, EnvClientSecret)
	case token != "":
		return Selection{
			Info:  Info{Kind: KindPersonalAccessToken, Source: SourceEnv, OrgID: getenv(EnvOrgID)},
			Token: token,
		}, nil
	case clientID != "":
		return Selection{
			Info:         Info{Kind: KindServiceAccount, Source: SourceEnv, Account: clientID},
			ClientID:     clientID,
			ClientSecret: clientSecret,
		}, nil
	}

	if name := getenv(EnvProfile); name != "" {
		return selectProfile(ctx, ds, name, SourceProfileEnv, getenv)
	}

	p, err := ds.GetActiveProfile(ctx)
	if errors.Is(err, store.ErrProfileNotFound) {
		saved, lerr := ds.ListProfiles(ctx)
		if lerr != nil {
			return Selection{}, lerr
		}
		if len(saved) > 0 {
			return Selection{}, ErrNoActiveProfile
		}
		return Selection{}, ErrNoCredential
	}
	if err != nil {
		return Selection{}, err
	}
	return fromProfile(p, SourceActive, getenv)
}

func selectProfile(ctx context.Context, ds store.Store, name string, source Source, getenv func(string) string) (Selection, error) {
	p, err := ds.GetProfileByName(ctx, name)
	if errors.Is(err, store.ErrProfileNotFound) {
		return Selection{}, &UnknownProfileError{Name: name, Source: source}
	}
	if err != nil {
		return Selection{}, err
	}
	return fromProfile(p, source, getenv)
}

func fromProfile(p *store.Profile, source Source, getenv func(string) string) (Selection, error) {
	info := Info{
		Kind:    p.Kind,
		Source:  source,
		Profile: p.Name,
		OrgID:   p.OrgID,
		OrgName: p.OrgName,
	}
	switch info.Kind {
	case KindPersonalAccessToken:
		if org := getenv(EnvOrgID); org != "" {
			info.OrgID, info.OrgName = org, ""
		}
	case KindBrowser:
		if sess, err := oauth.ParseSession(p.Credential); err == nil {
			info.Account = sess.Account()
		}
	case KindServiceAccount:
		if sa, err := ParseServiceAccount(p.Credential); err == nil {
			info.Account = sa.ClientID
		}
	default:
		return Selection{}, fmt.Errorf("profile %q has an unknown kind %q", p.Name, p.Kind)
	}
	return Selection{Info: info, Profile: p}, nil
}

// PersonalAccessToken is the stored form of a personal access token profile.
type PersonalAccessToken struct {
	Token string `json:"token"`
}

// MarshalPersonalAccessToken returns the stored form of a token.
func MarshalPersonalAccessToken(token string) (string, error) {
	b, err := json.Marshal(PersonalAccessToken{Token: token})
	return string(b), err
}

// ParsePersonalAccessToken reads the stored form of a token.
func ParsePersonalAccessToken(credential string) (string, error) {
	var p PersonalAccessToken
	if err := json.Unmarshal([]byte(credential), &p); err != nil || p.Token == "" {
		return "", errors.New("the stored personal access token is unreadable. Run `censys auth login --with-token` again")
	}
	return p.Token, nil
}

// ServiceAccount is the stored form of a service account profile, including the
// saved access token.
type ServiceAccount struct {
	ClientID     string    `json:"client_id"`
	ClientSecret string    `json:"client_secret"`
	AccessToken  string    `json:"access_token,omitempty"`
	ExpiresAt    time.Time `json:"expires_at,omitempty"`
}

// Marshal returns the stored form of the service account.
func (s ServiceAccount) Marshal() (string, error) {
	b, err := json.Marshal(s)
	return string(b), err
}

// ParseServiceAccount reads the stored form of a service account.
func ParseServiceAccount(credential string) (ServiceAccount, error) {
	var s ServiceAccount
	if err := json.Unmarshal([]byte(credential), &s); err != nil || s.ClientID == "" || s.ClientSecret == "" {
		return ServiceAccount{}, errors.New("the stored service account is unreadable. Run `censys auth login --client-id` again")
	}
	return s, nil
}
