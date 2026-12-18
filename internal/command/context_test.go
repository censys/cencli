package command

import (
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/samber/mo"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	clientmocks "github.com/censys/cencli/gen/client/mocks"
	storemocks "github.com/censys/cencli/gen/store/mocks"
	"github.com/censys/cencli/internal/config"
	client "github.com/censys/cencli/internal/pkg/clients/censys"
	"github.com/censys/cencli/internal/pkg/credential"
	authdom "github.com/censys/cencli/internal/pkg/domain/auth"
	"github.com/censys/cencli/internal/pkg/domain/identifiers"
	"github.com/censys/cencli/internal/pkg/flags"
)

func TestResolveOrgID(t *testing.T) {
	sessionUUID := uuid.New()
	otherUUID := uuid.New()
	orgFlag := func(u uuid.UUID) flags.OrgSelection {
		return flags.OrgSelection{OrgID: mo.Some(identifiers.NewOrganizationID(u))}
	}
	none := flags.OrgSelection{}
	noOrg := flags.OrgSelection{NoOrg: true}

	newCtx := func(t *testing.T, info credential.Info) *Context {
		t.Helper()
		ctrl := gomock.NewController(t)
		t.Cleanup(ctrl.Finish)
		viper.Reset()
		cfg, err := config.New(t.TempDir())
		require.NoError(t, err)
		c := NewCommandContext(cfg, storemocks.NewMockStore(ctrl))
		cli := clientmocks.NewMockClient(ctrl)
		cli.EXPECT().CredentialInfo().Return(info).AnyTimes()
		c.SetCensysClient(cli)
		return c
	}

	t.Run("org-bound oauth without a flag uses the session org", func(t *testing.T) {
		c := newCtx(t, credential.Info{Kind: credential.KindBrowser, OrgID: sessionUUID.String(), OrgName: "Censys"})
		got, err := c.ResolveOrgID(none)
		require.Nil(t, err)
		require.True(t, got.IsPresent())
		assert.Equal(t, sessionUUID.String(), got.MustGet().String())
	})

	// --org-id is a personal-access-token concept, so it is rejected under OAuth
	// even when it names the very org the session is bound to.
	t.Run("org-bound oauth rejects --org-id naming the same org", func(t *testing.T) {
		c := newCtx(t, credential.Info{Kind: credential.KindBrowser, OrgID: sessionUUID.String(), OrgName: "Censys"})
		_, err := c.ResolveOrgID(orgFlag(sessionUUID))
		require.NotNil(t, err)
		assert.Contains(t, err.Error(), "apply only to personal access tokens")
		assert.True(t, err.ShouldPrintUsage())
	})

	t.Run("org-bound oauth rejects --org-id naming a different org", func(t *testing.T) {
		c := newCtx(t, credential.Info{Kind: credential.KindBrowser, OrgID: sessionUUID.String(), OrgName: "Censys"})
		_, err := c.ResolveOrgID(orgFlag(otherUUID))
		require.NotNil(t, err)
		assert.Contains(t, err.Error(), `the organization "Censys"`)
	})

	t.Run("free-account oauth rejects --org-id", func(t *testing.T) {
		c := newCtx(t, credential.Info{Kind: credential.KindBrowser})
		_, err := c.ResolveOrgID(orgFlag(otherUUID))
		require.NotNil(t, err)
		assert.Contains(t, err.Error(), "bound to your free account")
	})

	t.Run("free-account oauth without a flag resolves to none", func(t *testing.T) {
		c := newCtx(t, credential.Info{Kind: credential.KindBrowser})
		got, err := c.ResolveOrgID(none)
		require.Nil(t, err)
		assert.False(t, got.IsPresent())
	})

	t.Run("pat uses the flag when provided", func(t *testing.T) {
		c := newCtx(t, credential.Info{Kind: credential.KindPersonalAccessToken})
		got, err := c.ResolveOrgID(orgFlag(otherUUID))
		require.Nil(t, err)
		assert.Equal(t, otherUUID.String(), got.MustGet().String())
	})

	t.Run("pat falls back to its default organization", func(t *testing.T) {
		c := newCtx(t, credential.Info{Kind: credential.KindPersonalAccessToken, OrgID: otherUUID.String()})
		got, err := c.ResolveOrgID(none)
		require.Nil(t, err)
		assert.Equal(t, otherUUID.String(), got.MustGet().String())
	})

	t.Run("free-account credential: required-org commands say why", func(t *testing.T) {
		c := newCtx(t, credential.Info{Kind: credential.KindBrowser})
		_, err := c.ResolveRequiredOrgID(&cobra.Command{Use: "enrich"}, none)
		require.NotNil(t, err)
		assert.Equal(t, "Organization Required", err.Title())
		assert.Contains(t, err.Error(), "needs an organization")
		assert.Contains(t, err.Error(), "is bound to your free account")
		// Must NOT suggest --org-id or set-org, which cannot help here.
		assert.NotContains(t, err.Error(), "set-org")
	})

	t.Run("pat with no org configured still gets the org-id guidance", func(t *testing.T) {
		c := newCtx(t, credential.Info{Kind: credential.KindPersonalAccessToken})
		_, err := c.ResolveRequiredOrgID(&cobra.Command{Use: "enrich"}, none)
		require.NotNil(t, err)
		assert.Contains(t, err.Error(), "censys auth set-org")
	})

	t.Run("org-bound credential cannot read the free account", func(t *testing.T) {
		c := newCtx(t, credential.Info{Kind: credential.KindBrowser, OrgID: sessionUUID.String(), OrgName: "Censys"})
		err := c.EnsureFreeAccountAccess(&cobra.Command{Use: "credits"}, "To see your organization's credits, run 'censys org credits'.")
		require.NotNil(t, err)
		assert.Equal(t, "Free Account Required", err.Title())
		assert.Contains(t, err.Error(), `the organization "Censys"`)
		assert.Contains(t, err.Error(), "censys org credits")
	})

	t.Run("free-account and pat credentials may read the free account", func(t *testing.T) {
		free := newCtx(t, credential.Info{Kind: credential.KindBrowser})
		require.Nil(t, free.EnsureFreeAccountAccess(&cobra.Command{Use: "credits"}, ""))
		pat := newCtx(t, credential.Info{Kind: credential.KindPersonalAccessToken})
		require.Nil(t, pat.EnsureFreeAccountAccess(&cobra.Command{Use: "credits"}, ""))
	})

	t.Run("pat with --no-org skips its default organization", func(t *testing.T) {
		c := newCtx(t, credential.Info{Kind: credential.KindPersonalAccessToken, OrgID: otherUUID.String()})
		got, err := c.ResolveOrgID(noOrg)
		require.Nil(t, err)
		assert.False(t, got.IsPresent())
	})

	t.Run("no credential on an org-required command says to log in", func(t *testing.T) {
		c := newCtx(t, credential.Info{Kind: credential.KindNone})
		_, err := c.ResolveRequiredOrgID(&cobra.Command{Use: "enrich"}, none)
		require.NotNil(t, err)
		assert.Contains(t, err.Error(), "censys auth login")
	})

	t.Run("oauth rejects --no-org", func(t *testing.T) {
		c := newCtx(t, credential.Info{Kind: credential.KindBrowser, OrgID: sessionUUID.String()})
		_, err := c.ResolveOrgID(noOrg)
		require.NotNil(t, err)
		assert.Equal(t, "Organization ID Not Applicable", err.Title())
	})

	t.Run("a credential error is reported instead of a missing organization", func(t *testing.T) {
		viper.Reset()
		cfg, err := config.New(t.TempDir())
		require.NoError(t, err)
		c := NewCommandContext(cfg, storemocks.NewMockStore(gomock.NewController(t)),
			WithGetenv(envToken), WithClientFactory(func(credential.Selection) (client.Client, error) {
				return nil, errors.New("corrupt store")
			}))
		_, rErr := c.ResolveRequiredOrgID(&cobra.Command{Use: "enrich"}, none)
		require.NotNil(t, rErr)
		assert.Contains(t, rErr.Error(), "corrupt store")
	})

	t.Run("pat with no default organization resolves to none", func(t *testing.T) {
		c := newCtx(t, credential.Info{Kind: credential.KindPersonalAccessToken})
		got, err := c.ResolveOrgID(none)
		require.Nil(t, err)
		assert.False(t, got.IsPresent())
	})
}

// Every command that accepts --org-id must reject it the same way under a
// credential that defines its own organization — including the org-required
// commands, which resolve through ResolveRequiredOrgID.
func TestOrgIDFlagRejectedConsistently(t *testing.T) {
	ctrl := gomock.NewController(t)
	t.Cleanup(ctrl.Finish)
	viper.Reset()
	cfg, cErr := config.New(t.TempDir())
	require.NoError(t, cErr)

	c := NewCommandContext(cfg, storemocks.NewMockStore(ctrl))
	cli := clientmocks.NewMockClient(ctrl)
	cli.EXPECT().CredentialInfo().
		Return(credential.Info{Kind: credential.KindBrowser}).AnyTimes()
	c.SetCensysClient(cli)

	flag := flags.OrgSelection{OrgID: mo.Some(identifiers.NewOrganizationID(uuid.New()))}

	// Optional-org commands (search, view, history, censeye, aggregate).
	_, err := c.ResolveOrgID(flag)
	require.NotNil(t, err)
	assert.Equal(t, "Organization ID Not Applicable", err.Title())

	// Required-org commands (enrich, org *): same error, not "Organization Required".
	_, rErr := c.ResolveRequiredOrgID(&cobra.Command{Use: "enrich"}, flag)
	require.NotNil(t, rErr)
	assert.Equal(t, "Organization ID Not Applicable", rErr.Title())
}

func TestAPIClientIsBuiltOnFirstUse(t *testing.T) {
	newCtx := func(t *testing.T, factory ClientFactory) *Context {
		t.Helper()
		viper.Reset()
		cfg, err := config.New(t.TempDir())
		require.NoError(t, err)
		return NewCommandContext(cfg, storemocks.NewMockStore(gomock.NewController(t)), WithGetenv(envToken), WithClientFactory(factory))
	}

	t.Run("builds once, on the first service request", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		calls := 0
		c := newCtx(t, func(credential.Selection) (client.Client, error) {
			calls++
			return clientmocks.NewMockClient(ctrl), nil
		})
		assert.Equal(t, 0, calls, "constructing the context must not build the client")

		_, err := c.ViewService()
		require.Nil(t, err)
		_, err = c.SearchService()
		require.Nil(t, err)
		assert.Equal(t, 1, calls)
	})

	t.Run("no stored credential reports the client as not configured", func(t *testing.T) {
		c := newCtx(t, func(credential.Selection) (client.Client, error) {
			return nil, authdom.ErrAuthNotFound
		})
		_, err := c.ViewService()
		require.NotNil(t, err)
		assert.Equal(t, client.NewCensysClientNotConfiguredError().Error(), err.Error())
		info, infoErr := c.credentialInfo()
		require.Nil(t, infoErr)
		assert.Equal(t, credential.KindNone, info.Kind)
	})

	t.Run("other build errors reach the command that needs the client", func(t *testing.T) {
		c := newCtx(t, func(credential.Selection) (client.Client, error) {
			return nil, errors.New("corrupt store")
		})
		_, err := c.ViewService()
		require.NotNil(t, err)
		assert.Contains(t, err.Error(), "corrupt store")
	})
}

// envToken supplies a personal access token through CENSYS_API_TOKEN, so
// credential selection succeeds without reading the store.
func envToken(key string) string {
	if key == credential.EnvAPIToken {
		return "test-token"
	}
	return ""
}

func TestCredentialBinding(t *testing.T) {
	tests := []struct {
		name string
		info credential.Info
		want string
	}{
		{
			name: "profile bound to an organization",
			info: credential.Info{Kind: credential.KindBrowser, Source: credential.SourceActive, Profile: "work", OrgName: "Censys"},
			want: `The profile "work" is bound to the organization "Censys".`,
		},
		{
			name: "profile bound to the free account",
			info: credential.Info{Kind: credential.KindBrowser, Source: credential.SourceFlag, Profile: "free"},
			want: `The profile "free" is bound to your free account.`,
		},
		{
			name: "service account from the environment",
			info: credential.Info{Kind: credential.KindServiceAccount, Source: credential.SourceEnv},
			want: "The service account from CENSYS_CLIENT_ID is bound to its organization.",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, CredentialBinding(tc.info))
		})
	}
}
