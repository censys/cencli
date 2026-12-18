package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/censys/censys-sdk-go/models/components"
	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	clientmocks "github.com/censys/cencli/gen/client/mocks"
	"github.com/censys/cencli/internal/command"
	"github.com/censys/cencli/internal/config"
	client "github.com/censys/cencli/internal/pkg/clients/censys"
	"github.com/censys/cencli/internal/pkg/credential"
	"github.com/censys/cencli/internal/pkg/formatter"
	"github.com/censys/cencli/internal/pkg/oauth"
	"github.com/censys/cencli/internal/store"
)

const testOrgID = "11111111-2222-3333-4444-555555555555"

// stubTransport answers authorization server requests locally.
type stubTransport func(*http.Request) (int, string)

func (f stubTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	status, body := f(r)
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{"Content-Type": {"application/json"}}}, nil
}

// authServer answers the token and userinfo endpoints like Hydra does for a
// Service Account, and every other request with 200 and an empty object.
func authServer(orgID string) stubTransport {
	return func(r *http.Request) (int, string) {
		switch r.URL.Path {
		case "/oauth2/token":
			return 200, `{"access_token":"sa-at","token_type":"bearer","expires_in":3600}`
		case "/userinfo":
			if orgID == "" {
				return 200, `{"aud":["client"]}`
			}
			return 200, `{"org_id":"` + orgID + `"}`
		default:
			return 200, `{}`
		}
	}
}

type harness struct {
	t      *testing.T
	store  store.Store
	api    *clientmocks.MockClient
	env    map[string]string
	stdout *bytes.Buffer
	stderr *bytes.Buffer
}

// newHarness builds the auth commands against a real store in a temporary
// directory, a stub authorization server and a mock API client for checks.
func newHarness(t *testing.T, auth stubTransport) *harness {
	t.Helper()
	viper.Reset()
	dir := t.TempDir()
	s, err := store.New(dir)
	require.NoError(t, err)

	h := &harness{t: t, store: s, env: map[string]string{}, stdout: &bytes.Buffer{}, stderr: &bytes.Buffer{}}
	h.api = clientmocks.NewMockClient(gomock.NewController(t))
	formatter.Stdout, formatter.Stderr = h.stdout, h.stderr

	origOAuth, origCheck := newOAuthClient, checkClient
	newOAuthClient = func() *oauth.Client {
		return oauth.NewClient(oauth.Config{}, &http.Client{Transport: auth})
	}
	checkClient = func(*command.Context, string) (client.Client, error) { return h.api, nil }
	t.Cleanup(func() { newOAuthClient, checkClient = origOAuth, origCheck })
	return h
}

// run executes `censys auth <args>` with stdin.
func (h *harness) run(stdin string, args ...string) error {
	h.t.Helper()
	h.stdout.Reset()
	h.stderr.Reset()
	viper.Reset()
	cfg, err := config.New(h.t.TempDir())
	require.NoError(h.t, err)
	ctx := command.NewCommandContext(cfg, h.store,
		command.WithGetenv(func(k string) string { return h.env[k] }),
		command.WithClientFactory(func(sel credential.Selection) (client.Client, error) {
			return client.NewCensysSDK(h.store, cfg, sel)
		}),
	)
	root, cerr := command.RootCommandToCobra(NewAuthCommand(ctx))
	require.NoError(h.t, cerr)
	root.PersistentFlags().String(command.ProfileFlagName, "", "")
	root.SetIn(strings.NewReader(stdin))
	root.SetArgs(args)
	return root.Execute()
}

func (h *harness) profile(name string) *store.Profile {
	h.t.Helper()
	p, err := h.store.GetProfileByName(context.Background(), name)
	require.NoError(h.t, err)
	return p
}

func (h *harness) activeName() string {
	h.t.Helper()
	p, err := h.store.GetActiveProfile(context.Background())
	if err != nil {
		return ""
	}
	return p.Name
}

func (h *harness) expectTokenCheck(err client.ClientError) {
	h.api.EXPECT().GetUserCreditDetails(gomock.Any()).
		Return(client.Result[components.UserCredits]{Data: &components.UserCredits{}}, err)
}

func (h *harness) expectOrgCheck(name string) {
	h.api.EXPECT().GetOrganizationDetails(gomock.Any(), testOrgID, false).
		Return(client.Result[components.OrganizationDetails]{Data: &components.OrganizationDetails{UID: testOrgID, Name: name}}, nil).AnyTimes()
}

func TestAuthHelpListsCommands(t *testing.T) {
	h := newHarness(t, authServer(""))
	require.NoError(t, h.run("", "--help"))
	for _, sub := range []string{"login", "status", "list", "switch", "set-org", "logout", "token"} {
		assert.Contains(t, h.stdout.String(), sub)
	}
}

func TestLoginWithToken(t *testing.T) {
	t.Run("saves a token from stdin as the default profile", func(t *testing.T) {
		h := newHarness(t, authServer(""))
		h.expectTokenCheck(nil)
		require.NoError(t, h.run("pat-123\n", "login", "--with-token"))

		p := h.profile("default")
		assert.Equal(t, store.ProfileKindPersonalAccessToken, p.Kind)
		token, err := credential.ParsePersonalAccessToken(p.Credential)
		require.NoError(t, err)
		assert.Equal(t, "pat-123", token)
		assert.Empty(t, p.OrgID)
		assert.Equal(t, "default", h.activeName())
		assert.NotContains(t, h.stdout.String()+h.stderr.String(), "pat-123")
	})

	t.Run("--org-id is checked and stored with its name", func(t *testing.T) {
		h := newHarness(t, authServer(""))
		h.expectOrgCheck("Acme")
		require.NoError(t, h.run("pat\n", "login", "--with-token", "--org-id", testOrgID, "--profile", "acme"))
		p := h.profile("acme")
		assert.Equal(t, testOrgID, p.OrgID)
		assert.Equal(t, "Acme", p.OrgName)
	})

	t.Run("a rejected token is not saved", func(t *testing.T) {
		h := newHarness(t, authServer(""))
		h.expectTokenCheck(client.NewClientError(io.ErrUnexpectedEOF))
		require.ErrorContains(t, h.run("bad\n", "login", "--with-token"), "was not saved")
		_, err := h.store.GetProfileByName(context.Background(), "default")
		assert.ErrorIs(t, err, store.ErrProfileNotFound)
	})

	t.Run("an existing profile needs --replace outside a terminal", func(t *testing.T) {
		h := newHarness(t, authServer(""))
		h.expectTokenCheck(nil)
		require.NoError(t, h.run("first\n", "login", "--with-token"))
		require.ErrorContains(t, h.run("second\n", "login", "--with-token"), "--replace")
		token, _ := credential.ParsePersonalAccessToken(h.profile("default").Credential)
		assert.Equal(t, "first", token)

		h.expectTokenCheck(nil)
		require.NoError(t, h.run("second\n", "login", "--with-token", "--replace"))
		token, _ = credential.ParsePersonalAccessToken(h.profile("default").Credential)
		assert.Equal(t, "second", token)
	})

	t.Run("flag misuse is rejected before reading stdin", func(t *testing.T) {
		h := newHarness(t, authServer(""))
		require.Error(t, h.run("x\n", "login", "--with-token", "--client-id", "id"))
		require.ErrorContains(t, h.run("x\n", "login", "--org-id", testOrgID), "--with-token")
		require.ErrorContains(t, h.run("x\n", "login", "--with-token", "--no-browser"), "--no-browser")
		require.ErrorContains(t, h.run("x\n", "login", "--with-token", "--profile", "Bad Name"), "not a valid profile name")
	})
}

func TestLoginWithClientID(t *testing.T) {
	t.Run("saves the Service Account with its organization and token", func(t *testing.T) {
		h := newHarness(t, authServer(testOrgID))
		h.expectOrgCheck("Acme")
		require.NoError(t, h.run("secret\n", "login", "--client-id", "client-1", "--profile", "ci"))

		p := h.profile("ci")
		assert.Equal(t, store.ProfileKindServiceAccount, p.Kind)
		assert.Equal(t, testOrgID, p.OrgID)
		sa, err := credential.ParseServiceAccount(p.Credential)
		require.NoError(t, err)
		assert.Equal(t, "client-1", sa.ClientID)
		assert.Equal(t, "secret", sa.ClientSecret)
		assert.Equal(t, "sa-at", sa.AccessToken)
		assert.False(t, sa.ExpiresAt.IsZero())
	})

	t.Run("login fails when userinfo reports no organization", func(t *testing.T) {
		h := newHarness(t, authServer(""))
		require.ErrorContains(t, h.run("secret\n", "login", "--client-id", "client-1"), "did not report an organization")
		_, err := h.store.GetProfileByName(context.Background(), "default")
		assert.ErrorIs(t, err, store.ErrProfileNotFound)
	})

	t.Run("a rejected secret is not saved", func(t *testing.T) {
		h := newHarness(t, func(*http.Request) (int, string) { return 401, `{"error":"invalid_client"}` })
		require.ErrorContains(t, h.run("secret\n", "login", "--client-id", "client-1"), "rejected")
	})
}

func savePAT(t *testing.T, h *harness, name, orgID string) {
	t.Helper()
	cred, err := credential.MarshalPersonalAccessToken("tok-" + name)
	require.NoError(t, err)
	_, err = h.store.SaveProfile(context.Background(), store.Profile{Name: name, Kind: store.ProfileKindPersonalAccessToken, Credential: cred, OrgID: orgID}, 0)
	require.NoError(t, err)
}

func saveBrowser(t *testing.T, h *harness, name, orgID string) {
	t.Helper()
	sess := &oauth.Session{AccessToken: "at-" + name, RefreshToken: "rt-" + name, Email: name + "@example.com", OrgID: orgID, ExpiresAt: time.Now().Add(time.Hour)}
	value, err := sess.Marshal()
	require.NoError(t, err)
	_, err = h.store.SaveProfile(context.Background(), store.Profile{Name: name, Kind: store.ProfileKindBrowser, Credential: value, OrgID: orgID}, 0)
	require.NoError(t, err)
}

func TestStatus(t *testing.T) {
	t.Run("no credential", func(t *testing.T) {
		h := newHarness(t, authServer(""))
		require.NoError(t, h.run("", "status"))
		assert.Contains(t, h.stdout.String(), "No credential is configured")
	})

	t.Run("structured output for a token profile", func(t *testing.T) {
		h := newHarness(t, authServer(""))
		savePAT(t, h, "work", testOrgID)
		require.NoError(t, h.run("", "status", "--output-format", "json"))
		var got map[string]any
		require.NoError(t, json.Unmarshal(h.stdout.Bytes(), &got))
		assert.Equal(t, "active_profile", got["source"])
		assert.Equal(t, "work", got["profile"])
		assert.Equal(t, "personal_access_token", got["kind"])
		assert.Equal(t, "per_command", got["scope"])
		assert.Equal(t, testOrgID, got["organization_id"])
		assert.NotContains(t, h.stdout.String(), "tok-work")
	})

	t.Run("environment credentials are named as the source", func(t *testing.T) {
		h := newHarness(t, authServer(""))
		savePAT(t, h, "work", "")
		h.env[credential.EnvAPIToken] = "env-tok"
		require.NoError(t, h.run("", "status"))
		assert.Contains(t, h.stdout.String(), "from environment variables")
	})

	t.Run("an unknown --profile is an error", func(t *testing.T) {
		h := newHarness(t, authServer(""))
		require.ErrorContains(t, h.run("", "status", "--profile", "nope"), "does not exist")
	})
}

func TestListSwitchAndSetOrg(t *testing.T) {
	h := newHarness(t, authServer(""))
	saveBrowser(t, h, "browser", testOrgID)
	savePAT(t, h, "work", "")

	require.NoError(t, h.run("", "list"))
	out := h.stdout.String()
	assert.Contains(t, out, "* work")
	assert.Contains(t, out, "browser@example.com")
	assert.NotContains(t, out, "tok-work")
	assert.NotContains(t, out, "at-browser")

	require.NoError(t, h.run("", "switch", "browser"))
	assert.Equal(t, "browser", h.activeName())
	require.ErrorContains(t, h.run("", "switch", "nope"), "no profile named")

	require.ErrorContains(t, h.run("", "set-org", testOrgID), "bound to one organization")

	h.expectOrgCheck("Acme")
	require.NoError(t, h.run("", "set-org", testOrgID, "--profile", "work"))
	assert.Equal(t, "Acme", h.profile("work").OrgName)
	require.NoError(t, h.run("", "set-org", "--no-org", "--profile", "work"))
	assert.Empty(t, h.profile("work").OrgID)
	require.Error(t, h.run("", "set-org", "--profile", "work"))
}

func TestLogout(t *testing.T) {
	t.Run("removing the active profile leaves no active profile", func(t *testing.T) {
		h := newHarness(t, authServer(""))
		savePAT(t, h, "other", "")
		saveBrowser(t, h, "browser", "")
		require.NoError(t, h.run("", "logout"))
		_, err := h.store.GetProfileByName(context.Background(), "browser")
		assert.ErrorIs(t, err, store.ErrProfileNotFound)
		assert.Empty(t, h.activeName())
		assert.Contains(t, h.stdout.String(), "No profile is active now")
	})

	t.Run("a named profile keeps the active one", func(t *testing.T) {
		h := newHarness(t, authServer(""))
		savePAT(t, h, "other", "")
		savePAT(t, h, "work", "")
		require.NoError(t, h.run("", "logout", "other"))
		assert.Equal(t, "work", h.activeName())
	})

	t.Run("environment credentials cannot be logged out", func(t *testing.T) {
		h := newHarness(t, authServer(""))
		h.env[credential.EnvAPIToken] = "env-tok"
		require.ErrorContains(t, h.run("", "logout"), "Unset CENSYS_API_TOKEN")
	})
}

func TestToken(t *testing.T) {
	h := newHarness(t, authServer(""))
	savePAT(t, h, "work", "")
	require.NoError(t, h.run("", "token"))
	assert.Equal(t, "tok-work\n", h.stdout.String())

	h.env[credential.EnvAPIToken] = "env-tok"
	require.NoError(t, h.run("", "token"))
	assert.Equal(t, "env-tok\n", h.stdout.String())
}

func TestSecretsAreNotEchoed(t *testing.T) {
	h := newHarness(t, authServer(""))
	err := h.run("", "login", "--with-token=sekrit-value")
	require.ErrorContains(t, err, "--with-token takes no value")
	assert.NotContains(t, err.Error(), "sekrit-value")
}

func TestEmptyProfileFlagIsRejected(t *testing.T) {
	h := newHarness(t, authServer(""))
	savePAT(t, h, "work", "")
	require.ErrorContains(t, h.run("", "status", "--profile="), "needs a profile name")
}

func TestTokenForBrowserProfile(t *testing.T) {
	h := newHarness(t, authServer(""))
	saveBrowser(t, h, "browser", "")
	require.NoError(t, h.run("", "token"))
	assert.Equal(t, "at-browser\n", h.stdout.String())
}
