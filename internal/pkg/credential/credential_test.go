package credential

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/censys/cencli/internal/store"
)

func env(vars map[string]string) func(string) string {
	return func(k string) string { return vars[k] }
}

func newStore(t *testing.T) store.Store {
	t.Helper()
	s, err := store.New(t.TempDir())
	require.NoError(t, err)
	return s
}

func savePAT(t *testing.T, s store.Store, name, token, orgID string) {
	t.Helper()
	cred, err := MarshalPersonalAccessToken(token)
	require.NoError(t, err)
	_, err = s.SaveProfile(context.Background(), store.Profile{
		Name: name, Kind: store.ProfileKindPersonalAccessToken, Credential: cred, OrgID: orgID,
	}, 0)
	require.NoError(t, err)
}

func TestSelect(t *testing.T) {
	ctx := context.Background()

	t.Run("nothing configured", func(t *testing.T) {
		_, err := Select(ctx, newStore(t), "", env(nil))
		assert.ErrorIs(t, err, ErrNoCredential)
		assert.NotErrorIs(t, err, ErrNoActiveProfile)
	})

	t.Run("profiles saved but none active", func(t *testing.T) {
		s := newStore(t)
		savePAT(t, s, "other", "t1", "")
		savePAT(t, s, "work", "t2", "")
		active, err := s.GetActiveProfile(ctx)
		require.NoError(t, err)
		require.NoError(t, s.DeleteProfile(ctx, active.ID))
		_, err = Select(ctx, s, "", env(nil))
		assert.ErrorIs(t, err, ErrNoActiveProfile)
		assert.ErrorIs(t, err, ErrNoCredential)
	})

	t.Run("the active profile", func(t *testing.T) {
		s := newStore(t)
		savePAT(t, s, "other", "t1", "")
		savePAT(t, s, "work", "t2", "org-a")
		sel, err := Select(ctx, s, "", env(nil))
		require.NoError(t, err)
		assert.Equal(t, SourceActive, sel.Info.Source)
		assert.Equal(t, "work", sel.Info.Profile)
		assert.Equal(t, "org-a", sel.Info.OrgID)
	})

	t.Run("--profile beats environment credentials", func(t *testing.T) {
		s := newStore(t)
		savePAT(t, s, "ci", "t1", "")
		sel, err := Select(ctx, s, "ci", env(map[string]string{EnvAPIToken: "from-env"}))
		require.NoError(t, err)
		assert.Equal(t, SourceFlag, sel.Info.Source)
		assert.Equal(t, "ci", sel.Info.Profile)
	})

	t.Run("environment credentials beat CENSYS_PROFILE and the active profile", func(t *testing.T) {
		s := newStore(t)
		savePAT(t, s, "ci", "t1", "")
		sel, err := Select(ctx, s, "", env(map[string]string{EnvAPIToken: "from-env", EnvProfile: "ci", EnvOrgID: "org-env"}))
		require.NoError(t, err)
		assert.Equal(t, SourceEnv, sel.Info.Source)
		assert.Nil(t, sel.Profile)
		assert.Equal(t, "from-env", sel.Token)
		assert.Equal(t, "org-env", sel.Info.OrgID)
	})

	t.Run("CENSYS_PROFILE beats the active profile", func(t *testing.T) {
		s := newStore(t)
		savePAT(t, s, "ci", "t1", "")
		savePAT(t, s, "active", "t2", "")
		sel, err := Select(ctx, s, "", env(map[string]string{EnvProfile: "ci"}))
		require.NoError(t, err)
		assert.Equal(t, SourceProfileEnv, sel.Info.Source)
		assert.Equal(t, "ci", sel.Info.Profile)
	})

	t.Run("an unknown profile name is an error", func(t *testing.T) {
		_, err := Select(ctx, newStore(t), "nope", env(nil))
		var unknown *UnknownProfileError
		require.ErrorAs(t, err, &unknown)
		assert.Contains(t, err.Error(), "--profile")

		_, err = Select(ctx, newStore(t), "", env(map[string]string{EnvProfile: "nope"}))
		require.ErrorAs(t, err, &unknown)
		assert.Contains(t, err.Error(), EnvProfile)
	})

	t.Run("a service account from the environment", func(t *testing.T) {
		sel, err := Select(ctx, newStore(t), "", env(map[string]string{EnvClientID: "id", EnvClientSecret: "secret"}))
		require.NoError(t, err)
		assert.Equal(t, KindServiceAccount, sel.Info.Kind)
		assert.Equal(t, "id", sel.ClientID)
		assert.True(t, sel.Info.IsBoundToOrg())
		assert.False(t, sel.Info.AllowsManualOrg())
	})

	t.Run("conflicting or incomplete environment credentials are errors", func(t *testing.T) {
		for _, vars := range []map[string]string{
			{EnvAPIToken: "t", EnvClientID: "id", EnvClientSecret: "s"},
			{EnvClientID: "id"},
			{EnvClientSecret: "s"},
		} {
			_, err := Select(ctx, newStore(t), "", env(vars))
			require.Error(t, err, vars)
		}
	})

	t.Run("CENSYS_ORG_ID replaces a token profile's default organization only", func(t *testing.T) {
		s := newStore(t)
		savePAT(t, s, "pat", "t", "org-profile")
		sel, err := Select(ctx, s, "pat", env(map[string]string{EnvOrgID: "org-env"}))
		require.NoError(t, err)
		assert.Equal(t, "org-env", sel.Info.OrgID)

		_, err = s.SaveProfile(ctx, store.Profile{Name: "browser", Kind: store.ProfileKindBrowser, Credential: `{"access_token":"at","email":"me@example.com"}`, OrgID: "org-bound"}, 0)
		require.NoError(t, err)
		sel, err = Select(ctx, s, "browser", env(map[string]string{EnvOrgID: "org-env"}))
		require.NoError(t, err)
		assert.Equal(t, "org-bound", sel.Info.OrgID)
		assert.Equal(t, "me@example.com", sel.Info.Account)
	})
}

func TestInfoScope(t *testing.T) {
	assert.True(t, Info{Kind: KindPersonalAccessToken}.AllowsManualOrg())
	assert.True(t, Info{Kind: KindNone}.AllowsManualOrg())
	assert.False(t, Info{Kind: KindBrowser}.AllowsManualOrg())
	assert.True(t, Info{Kind: KindBrowser}.IsBoundToFreeAccount())
	assert.True(t, Info{Kind: KindBrowser, OrgID: "o"}.IsBoundToOrg())
	assert.True(t, Info{Kind: KindServiceAccount}.IsBoundToOrg())
	assert.False(t, Info{Kind: KindServiceAccount}.IsBoundToFreeAccount())
}

func TestStoredForms(t *testing.T) {
	cred, err := MarshalPersonalAccessToken("tok")
	require.NoError(t, err)
	got, err := ParsePersonalAccessToken(cred)
	require.NoError(t, err)
	assert.Equal(t, "tok", got)
	_, err = ParsePersonalAccessToken(`{}`)
	require.Error(t, err)

	sa := ServiceAccount{ClientID: "id", ClientSecret: "secret"}
	value, err := sa.Marshal()
	require.NoError(t, err)
	back, err := ParseServiceAccount(value)
	require.NoError(t, err)
	assert.Equal(t, sa, back)
	_, err = ParseServiceAccount(`{"client_id":"id"}`)
	require.Error(t, err)
}
