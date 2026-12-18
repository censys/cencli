package censys

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"golang.org/x/oauth2"

	"github.com/censys/cencli/internal/pkg/credential"
	"github.com/censys/cencli/internal/pkg/oauth"
	"github.com/censys/cencli/internal/store"
)

// tokenLeeway is how long before expiry a saved access token stops being used.
const tokenLeeway = time.Minute

// saveTimeout bounds a save that must finish even if the command is
// interrupted, because Hydra has already rotated the refresh token.
const saveTimeout = 5 * time.Second

// tokenSource returns the bearer token sent with each request. The SDK asks for
// it more than once per request, so implementations keep the token in memory.
type tokenSource interface {
	Token(ctx context.Context) (string, error)
	// Invalidate drops an access token that the API rejected, so the next
	// command gets a new one.
	Invalidate(ctx context.Context)
}

// staticToken is a personal access token.
type staticToken string

func (t staticToken) Token(context.Context) (string, error) { return string(t), nil }
func (staticToken) Invalidate(context.Context)              {}

type sessionRefresher func(ctx context.Context, refreshToken string) (*oauth.Session, error)

// browserTokens refreshes a browser profile's access token and saves it to that
// profile's row only, found by its ID.
type browserTokens struct {
	ds        store.Store
	profileID int64
	name      string
	refresh   sessionRefresher

	mu   sync.Mutex
	sess *oauth.Session
	// stored is the credential as last read or written, so saves can check
	// that no other process changed it in between.
	stored string
}

func (b *browserTokens) Token(ctx context.Context) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.sess == nil {
		if err := b.load(ctx); err != nil {
			return "", err
		}
	}
	if b.sess.AccessToken != "" && !b.sess.Expired(time.Now()) {
		return b.sess.AccessToken, nil
	}
	if b.sess.RefreshToken == "" {
		return "", fmt.Errorf("your login has expired. Run `censys auth login --profile %s` to log in again", b.name)
	}

	newSess, err := b.refresh(ctx, b.sess.RefreshToken)
	if err != nil {
		// Hydra rotates refresh tokens, so another cencli process may have
		// refreshed this profile first. Use its token if it is still valid.
		if rerr := b.load(ctx); rerr == nil && b.sess.AccessToken != "" && !b.sess.Expired(time.Now()) {
			return b.sess.AccessToken, nil
		}
		return "", fmt.Errorf("failed to refresh your login (run `censys auth login --profile %s` to log in again): %w", b.name, err)
	}
	carryOverSessionClaims(newSess, b.sess)
	used := b.sess.RefreshToken
	b.sess = newSess
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), saveTimeout)
	defer cancel()
	if err := b.saveRefreshed(saveCtx, used); err != nil {
		return "", err
	}
	return newSess.AccessToken, nil
}

// saveRefreshed saves a refreshed session. Hydra has already retired the
// refresh token that was used, so when another process only dropped the access
// token in the meantime, the save is retried on top of that change. When the
// profile was replaced, or another process rotated the refresh token, their
// credential wins.
func (b *browserTokens) saveRefreshed(ctx context.Context, usedRefreshToken string) error {
	for range 3 {
		saved, err := b.save(ctx)
		if err != nil || saved {
			return err
		}
		p, err := b.ds.GetProfileByID(ctx, b.profileID)
		if errors.Is(err, store.ErrProfileNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		current, err := oauth.ParseSession(p.Credential)
		if err != nil {
			return err
		}
		if current.RefreshToken != usedRefreshToken {
			return nil
		}
		b.stored = p.Credential
	}
	return nil
}

func (b *browserTokens) Invalidate(ctx context.Context) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.sess == nil {
		return
	}
	b.sess.AccessToken = ""
	_, _ = b.save(ctx)
}

func (b *browserTokens) load(ctx context.Context) error {
	p, err := b.ds.GetProfileByID(ctx, b.profileID)
	if err != nil {
		return fmt.Errorf("failed to load profile %q: %w", b.name, err)
	}
	sess, err := oauth.ParseSession(p.Credential)
	if err != nil {
		return fmt.Errorf("%w (run `censys auth login --profile %s`)", err, b.name)
	}
	b.sess, b.stored = sess, p.Credential
	return nil
}

// save writes the in-memory session if the stored credential is still the one
// this source last saw, and reports whether it did.
func (b *browserTokens) save(ctx context.Context) (bool, error) {
	value, err := b.sess.Marshal()
	if err != nil {
		return false, err
	}
	ok, err := b.ds.UpdateProfileCredential(ctx, b.profileID, b.stored, value)
	if err != nil {
		return false, fmt.Errorf("failed to save the refreshed login: %w", err)
	}
	if ok {
		b.stored = value
	}
	return ok, nil
}

// carryOverSessionClaims copies identity/binding fields a refresh response may
// omit from the previous session, since they are stable for the grant's life.
func carryOverSessionClaims(newSess, prev *oauth.Session) {
	if newSess.Email == "" {
		newSess.Email = prev.Email
	}
	if newSess.Subject == "" {
		newSess.Subject = prev.Subject
	}
	if newSess.OrgID == "" {
		newSess.OrgID = prev.OrgID
	}
	if newSess.OrgName == "" {
		newSess.OrgName = prev.OrgName
	}
}

type clientCredentialsGrant func(ctx context.Context, clientID, clientSecret string) (*oauth2.Token, error)

// serviceAccountTokens requests access tokens with the client credentials
// grant. A saved profile keeps its token between commands; an environment
// Service Account (ds is nil) keeps it only for one command.
type serviceAccountTokens struct {
	ds        store.Store
	profileID int64
	grant     clientCredentialsGrant

	mu sync.Mutex
	sa credential.ServiceAccount
	// stored is the credential as last read or written; see browserTokens.
	stored string
}

func (s *serviceAccountTokens) Token(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.sa.AccessToken != "" && (s.sa.ExpiresAt.IsZero() || time.Now().Before(s.sa.ExpiresAt.Add(-tokenLeeway))) {
		return s.sa.AccessToken, nil
	}
	tok, err := s.grant(ctx, s.sa.ClientID, s.sa.ClientSecret)
	if err != nil {
		return "", fmt.Errorf("failed to get a Service Account token: %w", err)
	}
	if tok.AccessToken == "" {
		return "", errors.New("the authorization server returned an empty Service Account token")
	}
	s.sa.AccessToken, s.sa.ExpiresAt = tok.AccessToken, tok.Expiry
	if err := s.save(ctx); err != nil {
		return "", err
	}
	return s.sa.AccessToken, nil
}

func (s *serviceAccountTokens) Invalidate(ctx context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sa.AccessToken, s.sa.ExpiresAt = "", time.Time{}
	_ = s.save(ctx)
}

func (s *serviceAccountTokens) save(ctx context.Context) error {
	if s.ds == nil {
		return nil
	}
	value, err := s.sa.Marshal()
	if err != nil {
		return err
	}
	ok, err := s.ds.UpdateProfileCredential(ctx, s.profileID, s.stored, value)
	if err != nil {
		return fmt.Errorf("failed to save the Service Account token: %w", err)
	}
	if ok {
		s.stored = value
	}
	return nil
}
