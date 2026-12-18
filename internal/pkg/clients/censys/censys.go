package censys

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"runtime"
	"time"

	censys "github.com/censys/censys-sdk-go"
	"github.com/censys/censys-sdk-go/models/components"

	"github.com/censys/cencli/internal/config"
	"github.com/censys/cencli/internal/pkg/cenclierrors"
	clienthttp "github.com/censys/cencli/internal/pkg/clients/http"
	"github.com/censys/cencli/internal/pkg/credential"
	applog "github.com/censys/cencli/internal/pkg/log"
	"github.com/censys/cencli/internal/pkg/oauth"
	"github.com/censys/cencli/internal/store"
	"github.com/censys/cencli/internal/version"
)

//go:generate mockgen -destination=../../../../gen/client/mocks/censys_client_mock.go -package=mocks -imports components=github.com/censys/censys-sdk-go/models/components github.com/censys/cencli/internal/pkg/clients/censys Client
type Client interface {
	GlobalDataClient
	CollectionsClient
	ThreatHuntingClient
	AccountManagementClient
	TagsClient
	// CredentialInfo describes the credential authenticating requests.
	CredentialInfo() credential.Info
	// AccessToken returns the bearer token the client sends, refreshing or
	// requesting it first if needed.
	AccessToken(ctx context.Context) (string, error)
	// BoundOrgID returns the organization a browser login or Service Account is
	// bound to. For a Service Account from the environment, it asks the
	// authorization server's userinfo endpoint once.
	BoundOrgID(ctx context.Context) (string, error)
}

type censysSDK struct {
	client        *censys.SDK
	retryStrategy config.RetryStrategy
	cred          credential.Info
	tokens        tokenSource
	oauth         *oauth.Client
	logger        *slog.Logger
}

func (c *censysSDK) AccessToken(ctx context.Context) (string, error) {
	return c.tokens.Token(ctx)
}

func (c *censysSDK) BoundOrgID(ctx context.Context) (string, error) {
	if c.cred.OrgID != "" || c.cred.Kind != credential.KindServiceAccount {
		return c.cred.OrgID, nil
	}
	token, err := c.tokens.Token(ctx)
	if err != nil {
		return "", err
	}
	orgID, err := c.oauth.UserInfoOrgID(ctx, token)
	if err != nil {
		return "", err
	}
	c.cred.OrgID = orgID
	return orgID, nil
}

// CredentialInfo describes the credential authenticating requests (kind and, for
// OAuth logins, the consent scope).
func (c *censysSDK) CredentialInfo() credential.Info {
	return c.cred
}

type censysSDKImpl struct {
	*censysSDK
	GlobalDataClient
	CollectionsClient
	ThreatHuntingClient
	AccountManagementClient
	TagsClient
}

var _ Client = &censysSDKImpl{}

// NewCensysSDK builds the API client for the chosen credential.
func NewCensysSDK(
	ds store.Store,
	cfg *config.Config,
	sel credential.Selection,
) (Client, error) {
	// Create logger for HTTP and retry debugging (only logs when debug=true)
	var logger *slog.Logger
	if cfg.Debug {
		logger = applog.New(cfg.Debug, nil)
	}

	httpClient := clienthttp.New(cfg.Timeouts.HTTP, buildUserAgent(), logger)
	oauthClient := oauth.NewClient(oauth.Config{}, &httpClient.Client)

	tokens, err := newTokenSource(ds, oauthClient, sel)
	if err != nil {
		return nil, err
	}

	censysSDK := &censysSDK{
		client: censys.New(
			censys.WithClient(httpClient),
			censys.WithSecuritySource(func(ctx context.Context) (components.Security, error) {
				token, err := tokens.Token(ctx)
				if err != nil {
					return components.Security{}, err
				}
				return components.Security{PersonalAccessToken: censys.Pointer(token)}, nil
			}),
		),
		retryStrategy: cfg.RetryStrategy,
		cred:          sel.Info,
		tokens:        tokens,
		oauth:         oauthClient,
		logger:        logger,
	}

	return &censysSDKImpl{
		censysSDK:               censysSDK,
		GlobalDataClient:        newGlobalDataSDK(censysSDK),
		CollectionsClient:       newCollectionsSDK(censysSDK),
		ThreatHuntingClient:     newThreatHuntingSDK(censysSDK),
		AccountManagementClient: newAccountManagementSDK(censysSDK),
		TagsClient:              newTagsSDK(censysSDK),
	}, nil
}

// newTokenSource returns the token source for a credential. Each kind is
// handled explicitly so a kind added later fails here instead of being sent as
// a raw bearer token.
func newTokenSource(ds store.Store, oauthClient *oauth.Client, sel credential.Selection) (tokenSource, error) {
	switch {
	case sel.Profile == nil && sel.Info.Kind == credential.KindPersonalAccessToken:
		return staticToken(sel.Token), nil
	case sel.Profile == nil && sel.Info.Kind == credential.KindServiceAccount:
		return &serviceAccountTokens{
			grant: oauthClient.ServiceAccountToken,
			sa:    credential.ServiceAccount{ClientID: sel.ClientID, ClientSecret: sel.ClientSecret},
		}, nil
	case sel.Profile == nil:
		return nil, fmt.Errorf("unsupported credential kind: %s", sel.Info.Kind)
	}

	p := sel.Profile
	switch sel.Info.Kind {
	case credential.KindPersonalAccessToken:
		token, err := credential.ParsePersonalAccessToken(p.Credential)
		if err != nil {
			return nil, err
		}
		return staticToken(token), nil
	case credential.KindBrowser:
		return &browserTokens{ds: ds, profileID: p.ID, name: p.Name, refresh: oauthClient.Refresh}, nil
	case credential.KindServiceAccount:
		sa, err := credential.ParseServiceAccount(p.Credential)
		if err != nil {
			return nil, err
		}
		return &serviceAccountTokens{ds: ds, profileID: p.ID, grant: oauthClient.ServiceAccountToken, sa: sa, stored: p.Credential}, nil
	default:
		return nil, fmt.Errorf("unsupported credential kind: %s", sel.Info.Kind)
	}
}

func buildUserAgent() string {
	return fmt.Sprintf("cencli/%s (%s; %s %s)", version.Version, version.Date, runtime.GOOS, runtime.GOARCH)
}

func (c *censysSDK) executeWithRetry(ctx context.Context, operationFn func() ClientError) (ClientError, uint64) {
	if operationFn == nil {
		return wrapCencliError(cenclierrors.NewCencliError(errors.New("operationFn cannot be nil"))), 1
	}

	maxAttempts := c.retryStrategy.MaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = 1
	}

	baseDelay := c.retryStrategy.BaseDelay
	if baseDelay <= 0 {
		baseDelay = 500 * time.Millisecond
	}

	var lastErr ClientError
	for attempt := uint64(1); attempt <= maxAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return wrapCencliError(cenclierrors.ParseContextError(err)), attempt
		}

		err := operationFn()
		if err == nil {
			return nil, attempt
		}

		lastErr = err
		c.dropRejectedToken(ctx, err)
		if attempt == maxAttempts || !shouldRetryCensysError(err) {
			return err, attempt
		}

		delay := calculateRetryDelay(baseDelay, c.retryStrategy.MaxDelay, c.retryStrategy.Backoff, attempt)
		if c.logger != nil {
			var statusCode int64
			if lastErr.StatusCode().IsPresent() {
				statusCode = lastErr.StatusCode().MustGet()
			}
			c.logger.Debug("retrying request", "attempt", attempt, "max_attempts", maxAttempts, "status", statusCode, "delay", delay)
		}
		timer := time.NewTimer(delay)
		select {
		case <-timer.C:
		case <-ctx.Done():
			if !timer.Stop() {
				<-timer.C
			}
			return wrapCencliError(cenclierrors.ParseContextError(ctx.Err())), attempt
		}
	}

	return lastErr, maxAttempts
}

// clientError converts an SDK error from a call made without executeWithRetry,
// and drops the token if the API rejected it.
func (c *censysSDK) clientError(ctx context.Context, err error) ClientError {
	cerr := NewClientError(err)
	c.dropRejectedToken(ctx, cerr)
	return cerr
}

// dropRejectedToken clears the saved token after a 401, so the next command
// gets a new one.
func (c *censysSDK) dropRejectedToken(ctx context.Context, err ClientError) {
	if c.tokens != nil && isUnauthorized(err) {
		c.tokens.Invalidate(ctx)
	}
}

// isUnauthorized reports whether the API rejected the credential. The SDK
// returns an AuthenticationError for a JSON 401, and other error types for a
// 401 with an unexpected body.
func isUnauthorized(err ClientError) bool {
	var unauthorized *censysClientUnauthorizedError
	if errors.As(err, &unauthorized) {
		return true
	}
	code, ok := err.StatusCode().Get()
	return ok && code == http.StatusUnauthorized
}

func shouldRetryCensysError(err ClientError) bool {
	statusOpt := err.StatusCode()
	if statusOpt.IsPresent() {
		status := statusOpt.MustGet()
		return status == 429 || status >= 500
	}
	return false
}

func calculateRetryDelay(baseDelay, maxDelay time.Duration, backoff config.BackoffType, attempt uint64) time.Duration {
	if attempt <= 0 {
		attempt = 1
	}

	if baseDelay <= 0 {
		baseDelay = 500 * time.Millisecond
	}

	var delay time.Duration

	switch backoff {
	case config.BackoffLinear:
		delay = time.Duration(attempt) * baseDelay
	case config.BackoffExponential:
		delay = time.Duration(1<<(attempt-1)) * baseDelay
	default:
		delay = baseDelay
	}

	if maxDelay > 0 && delay > maxDelay {
		return maxDelay
	}

	return delay
}
