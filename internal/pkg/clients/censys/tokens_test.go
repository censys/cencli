package censys

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/oauth2"

	"github.com/censys/censys-sdk-go/models/sdkerrors"

	"github.com/censys/cencli/internal/config"
	"github.com/censys/cencli/internal/pkg/credential"
	"github.com/censys/cencli/internal/pkg/oauth"
	"github.com/censys/cencli/internal/store"
)

// countingStore counts profile reads, to check that token sources keep the
// token in memory.
type countingStore struct {
	store.Store
	reads atomic.Int32
}

func (c *countingStore) GetProfileByID(ctx context.Context, id int64) (*store.Profile, error) {
	c.reads.Add(1)
	return c.Store.GetProfileByID(ctx, id)
}

func newTestStore(t *testing.T) *countingStore {
	t.Helper()
	s, err := store.New(t.TempDir())
	require.NoError(t, err)
	return &countingStore{Store: s}
}

func saveSession(t *testing.T, s store.Store, name string, sess *oauth.Session) *store.Profile {
	t.Helper()
	value, err := sess.Marshal()
	require.NoError(t, err)
	p, err := s.SaveProfile(context.Background(), store.Profile{Name: name, Kind: store.ProfileKindBrowser, Credential: value}, 0)
	require.NoError(t, err)
	return p
}

func storedSession(t *testing.T, s store.Store, id int64) *oauth.Session {
	t.Helper()
	p, err := s.GetProfileByID(context.Background(), id)
	require.NoError(t, err)
	sess, err := oauth.ParseSession(p.Credential)
	require.NoError(t, err)
	return sess
}

func TestBrowserTokens(t *testing.T) {
	ctx := context.Background()
	valid := func(token string) *oauth.Session {
		return &oauth.Session{AccessToken: token, RefreshToken: "rt-" + token, ExpiresAt: time.Now().Add(time.Hour), Email: "me@example.com"}
	}
	expired := func(token string) *oauth.Session {
		return &oauth.Session{AccessToken: token, RefreshToken: "rt-" + token, ExpiresAt: time.Now().Add(-time.Minute), Email: "me@example.com"}
	}
	failRefresh := func(context.Context, string) (*oauth.Session, error) { return nil, errors.New("invalid_grant") }

	t.Run("a valid token is reused from memory", func(t *testing.T) {
		s := newTestStore(t)
		p := saveSession(t, s, "default", valid("at-1"))
		src := &browserTokens{ds: s, profileID: p.ID, name: p.Name, refresh: failRefresh}
		for range 3 {
			got, err := src.Token(ctx)
			require.NoError(t, err)
			assert.Equal(t, "at-1", got)
		}
		assert.Equal(t, int32(1), s.reads.Load())
	})

	t.Run("an expired token is refreshed and saved to its own profile only", func(t *testing.T) {
		s := newTestStore(t)
		other := saveSession(t, s, "other", valid("other-at"))
		p := saveSession(t, s, "work", expired("at-old"))
		require.NoError(t, s.SetActiveProfile(ctx, other.ID))

		src := &browserTokens{ds: s, profileID: p.ID, name: p.Name, refresh: func(_ context.Context, rt string) (*oauth.Session, error) {
			assert.Equal(t, "rt-at-old", rt)
			return &oauth.Session{AccessToken: "at-new", RefreshToken: "rt-new", ExpiresAt: time.Now().Add(time.Hour)}, nil
		}}
		got, err := src.Token(ctx)
		require.NoError(t, err)
		assert.Equal(t, "at-new", got)

		saved := storedSession(t, s, p.ID)
		assert.Equal(t, "at-new", saved.AccessToken)
		assert.Equal(t, "me@example.com", saved.Email, "identity claims carry over")
		assert.Equal(t, "other-at", storedSession(t, s, other.ID).AccessToken)
		active, err := s.GetActiveProfile(ctx)
		require.NoError(t, err)
		assert.Equal(t, other.ID, active.ID, "a refresh must not change the active profile")
	})

	t.Run("a failed refresh uses a token another process saved", func(t *testing.T) {
		s := newTestStore(t)
		p := saveSession(t, s, "default", expired("at-old"))
		src := &browserTokens{ds: s, profileID: p.ID, name: p.Name, refresh: func(ctx context.Context, _ string) (*oauth.Session, error) {
			value, err := valid("at-other-process").Marshal()
			require.NoError(t, err)
			ok, err := s.UpdateProfileCredential(ctx, p.ID, p.Credential, value)
			require.NoError(t, err)
			require.True(t, ok)
			return nil, errors.New("invalid_grant")
		}}
		got, err := src.Token(ctx)
		require.NoError(t, err)
		assert.Equal(t, "at-other-process", got)
	})

	t.Run("a failed refresh with nothing to recover names the profile", func(t *testing.T) {
		s := newTestStore(t)
		p := saveSession(t, s, "work", expired("at-old"))
		src := &browserTokens{ds: s, profileID: p.ID, name: p.Name, refresh: failRefresh}
		_, err := src.Token(ctx)
		require.ErrorContains(t, err, "censys auth login --profile work")
	})

	t.Run("invalidate forces a refresh on the next command", func(t *testing.T) {
		s := newTestStore(t)
		p := saveSession(t, s, "default", valid("at-1"))
		src := &browserTokens{ds: s, profileID: p.ID, name: p.Name, refresh: failRefresh}
		_, err := src.Token(ctx)
		require.NoError(t, err)
		src.Invalidate(ctx)
		saved := storedSession(t, s, p.ID)
		assert.Empty(t, saved.AccessToken, "the rejected token is dropped")
		assert.Equal(t, "rt-at-1", saved.RefreshToken, "the refresh token is kept")
	})

	t.Run("a refresh is saved even if another process dropped the access token meanwhile", func(t *testing.T) {
		s := newTestStore(t)
		p := saveSession(t, s, "default", expired("at-old"))
		src := &browserTokens{ds: s, profileID: p.ID, name: p.Name, refresh: func(ctx context.Context, _ string) (*oauth.Session, error) {
			// Another process handles a 401 while this refresh is in flight.
			dropped := expired("at-old")
			dropped.AccessToken = ""
			value, err := dropped.Marshal()
			require.NoError(t, err)
			ok, err := s.UpdateProfileCredential(ctx, p.ID, p.Credential, value)
			require.NoError(t, err)
			require.True(t, ok)
			return &oauth.Session{AccessToken: "at-new", RefreshToken: "rt-new", ExpiresAt: time.Now().Add(time.Hour)}, nil
		}}
		got, err := src.Token(ctx)
		require.NoError(t, err)
		assert.Equal(t, "at-new", got)
		assert.Equal(t, "rt-new", storedSession(t, s, p.ID).RefreshToken, "the rotated refresh token must not be lost")
	})

	t.Run("a stale process does not overwrite a newer login", func(t *testing.T) {
		s := newTestStore(t)
		p := saveSession(t, s, "default", valid("at-1"))
		src := &browserTokens{ds: s, profileID: p.ID, name: p.Name, refresh: failRefresh}
		_, err := src.Token(ctx)
		require.NoError(t, err)

		// Another process refreshes and saves a rotated refresh token.
		rotated, err := valid("at-2").Marshal()
		require.NoError(t, err)
		ok, err := s.UpdateProfileCredential(ctx, p.ID, p.Credential, rotated)
		require.NoError(t, err)
		require.True(t, ok)

		src.Invalidate(ctx)
		assert.Equal(t, "rt-at-2", storedSession(t, s, p.ID).RefreshToken)
	})
}

func TestServiceAccountTokens(t *testing.T) {
	ctx := context.Background()
	grants := func(n *atomic.Int32, expiry time.Duration) clientCredentialsGrant {
		return func(_ context.Context, id, secret string) (*oauth2.Token, error) {
			assert.Equal(t, "id", id)
			assert.Equal(t, "secret", secret)
			n.Add(1)
			return &oauth2.Token{AccessToken: "sa-at", Expiry: time.Now().Add(expiry)}, nil
		}
	}
	saveSA := func(t *testing.T, s store.Store) *store.Profile {
		t.Helper()
		value, err := credential.ServiceAccount{ClientID: "id", ClientSecret: "secret"}.Marshal()
		require.NoError(t, err)
		p, err := s.SaveProfile(ctx, store.Profile{Name: "sa", Kind: store.ProfileKindServiceAccount, Credential: value, OrgID: "org"}, 0)
		require.NoError(t, err)
		return p
	}

	t.Run("a saved profile requests one token and keeps it between commands", func(t *testing.T) {
		s := newTestStore(t)
		p := saveSA(t, s)
		var n atomic.Int32

		first := &serviceAccountTokens{ds: s, profileID: p.ID, grant: grants(&n, time.Hour), sa: credential.ServiceAccount{ClientID: "id", ClientSecret: "secret"}, stored: p.Credential}
		got, err := first.Token(ctx)
		require.NoError(t, err)
		assert.Equal(t, "sa-at", got)

		// The next command loads the saved token from the profile.
		stored, err := s.GetProfileByID(ctx, p.ID)
		require.NoError(t, err)
		sa, err := credential.ParseServiceAccount(stored.Credential)
		require.NoError(t, err)
		second := &serviceAccountTokens{ds: s, profileID: p.ID, grant: grants(&n, time.Hour), sa: sa, stored: stored.Credential}
		got, err = second.Token(ctx)
		require.NoError(t, err)
		assert.Equal(t, "sa-at", got)
		assert.Equal(t, int32(1), n.Load())
	})

	t.Run("a token about to expire is replaced", func(t *testing.T) {
		var n atomic.Int32
		src := &serviceAccountTokens{grant: grants(&n, 30*time.Second), sa: credential.ServiceAccount{ClientID: "id", ClientSecret: "secret"}}
		_, err := src.Token(ctx)
		require.NoError(t, err)
		_, err = src.Token(ctx)
		require.NoError(t, err)
		assert.Equal(t, int32(2), n.Load())
	})

	t.Run("invalidate clears the saved token", func(t *testing.T) {
		s := newTestStore(t)
		p := saveSA(t, s)
		var n atomic.Int32
		src := &serviceAccountTokens{ds: s, profileID: p.ID, grant: grants(&n, time.Hour), sa: credential.ServiceAccount{ClientID: "id", ClientSecret: "secret"}, stored: p.Credential}
		_, err := src.Token(ctx)
		require.NoError(t, err)
		src.Invalidate(ctx)
		stored, err := s.GetProfileByID(ctx, p.ID)
		require.NoError(t, err)
		sa, err := credential.ParseServiceAccount(stored.Credential)
		require.NoError(t, err)
		assert.Empty(t, sa.AccessToken)
		_, err = src.Token(ctx)
		require.NoError(t, err)
		assert.Equal(t, int32(2), n.Load())
	})
}

// fakeTokens records invalidations.
type fakeTokens struct{ invalidated atomic.Int32 }

func (f *fakeTokens) Token(context.Context) (string, error) { return "t", nil }
func (f *fakeTokens) Invalidate(context.Context)            { f.invalidated.Add(1) }

func TestUnauthorizedInvalidatesTheToken(t *testing.T) {
	tokens := &fakeTokens{}
	c := &censysSDK{tokens: tokens, retryStrategy: config.RetryStrategy{MaxAttempts: 1}}
	err, _ := c.executeWithRetry(context.Background(), func() ClientError {
		return NewCensysClientUnauthorizedError(&sdkerrors.AuthenticationError{})
	})
	require.NotNil(t, err)
	assert.Equal(t, int32(1), tokens.invalidated.Load())

	err, _ = c.executeWithRetry(context.Background(), func() ClientError {
		return NewClientError(&sdkerrors.SDKError{Message: "unexpected content type", StatusCode: 401})
	})
	require.NotNil(t, err)
	assert.Equal(t, int32(2), tokens.invalidated.Load(), "a 401 with an unexpected body also clears the token")

	err, _ = c.executeWithRetry(context.Background(), func() ClientError {
		return NewClientError(errors.New("boom"))
	})
	require.NotNil(t, err)
	assert.Equal(t, int32(2), tokens.invalidated.Load(), "other errors keep the token")
}

func TestNewCensysSDK(t *testing.T) {
	ctx := context.Background()
	viper.Reset()
	cfg, err := config.New(t.TempDir())
	require.NoError(t, err)
	s := newTestStore(t)

	t.Run("each credential kind builds a client that reports its info", func(t *testing.T) {
		pat, err := credential.MarshalPersonalAccessToken("tok")
		require.NoError(t, err)
		patProfile, err := s.SaveProfile(ctx, store.Profile{Name: "pat", Kind: store.ProfileKindPersonalAccessToken, Credential: pat}, 0)
		require.NoError(t, err)
		browser := saveSession(t, s, "browser", &oauth.Session{AccessToken: "at", ExpiresAt: time.Now().Add(time.Hour)})

		for name, sel := range map[string]credential.Selection{
			"environment token":           {Info: credential.Info{Kind: credential.KindPersonalAccessToken, Source: credential.SourceEnv}, Token: "env-tok"},
			"environment Service Account": {Info: credential.Info{Kind: credential.KindServiceAccount, Source: credential.SourceEnv}, ClientID: "id", ClientSecret: "s"},
			"token profile":               {Info: credential.Info{Kind: credential.KindPersonalAccessToken, Profile: "pat"}, Profile: patProfile},
			"browser profile":             {Info: credential.Info{Kind: credential.KindBrowser, Profile: "browser"}, Profile: browser},
		} {
			cli, err := NewCensysSDK(s, cfg, sel)
			require.NoError(t, err, name)
			assert.Equal(t, sel.Info, cli.CredentialInfo(), name)
		}
	})

	t.Run("a token profile returns its token", func(t *testing.T) {
		pat, err := credential.MarshalPersonalAccessToken("tok-2")
		require.NoError(t, err)
		p, err := s.SaveProfile(ctx, store.Profile{Name: "pat2", Kind: store.ProfileKindPersonalAccessToken, Credential: pat}, 0)
		require.NoError(t, err)
		cli, err := NewCensysSDK(s, cfg, credential.Selection{Info: credential.Info{Kind: credential.KindPersonalAccessToken}, Profile: p})
		require.NoError(t, err)
		got, err := cli.AccessToken(ctx)
		require.NoError(t, err)
		assert.Equal(t, "tok-2", got)
	})

	t.Run("an unreadable credential is an error", func(t *testing.T) {
		_, err := NewCensysSDK(s, cfg, credential.Selection{
			Info:    credential.Info{Kind: credential.KindPersonalAccessToken},
			Profile: &store.Profile{Name: "bad", Credential: "{}"},
		})
		require.Error(t, err)
	})
}

func TestMalformedUnauthorizedResponseKeepsItsStatus(t *testing.T) {
	err := NewClientError(&sdkerrors.ResponseValidationError{Message: "unexpected body", StatusCode: 401})
	code, ok := err.StatusCode().Get()
	require.True(t, ok)
	assert.Equal(t, int64(401), code)
	assert.True(t, isUnauthorized(err))
}
