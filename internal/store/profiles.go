package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"time"

	db "github.com/censys/cencli/gen/db"
)

// ProfileKind is the kind of credential a profile holds.
type ProfileKind string

const (
	ProfileKindBrowser             ProfileKind = "browser"
	ProfileKindPersonalAccessToken ProfileKind = "personal_access_token"
	ProfileKindServiceAccount      ProfileKind = "service_account"
)

// ErrProfileNotFound is returned when no profile matches, including when no
// profile is active.
var ErrProfileNotFound = errors.New("profile not found")

// ErrProfileExists is returned when SaveProfile would replace a profile it was
// not allowed to replace.
var ErrProfileExists = errors.New("profile already exists")

// Profile is one saved credential and its organization.
type Profile struct {
	ID   int64
	Name string
	Kind ProfileKind
	// Credential holds the kind's fields as JSON.
	Credential string
	// OrgID is the organization a browser or service account profile is bound
	// to, or a personal access token's default organization. Empty means none.
	OrgID     string
	OrgName   string
	CreatedAt time.Time
	UpdatedAt time.Time
}

//go:generate mockgen -destination=../../gen/store/mocks/store_mock.go -package=mocks github.com/censys/cencli/internal/store Store

// Store saves profiles and tracks the active one.
type Store interface {
	// SaveProfile creates the profile and makes it active, in one transaction.
	// replaceID is the ID of the profile with the same name that the caller
	// agreed to replace, or 0. If the name is taken by any other profile, it
	// returns ErrProfileExists. A replacement gets a new ID.
	SaveProfile(ctx context.Context, p Profile, replaceID int64) (*Profile, error)
	GetProfileByName(ctx context.Context, name string) (*Profile, error)
	GetProfileByID(ctx context.Context, id int64) (*Profile, error)
	// ListProfiles returns every profile, ordered by name.
	ListProfiles(ctx context.Context) ([]*Profile, error)
	// GetActiveProfile returns the active profile, or ErrProfileNotFound.
	GetActiveProfile(ctx context.Context) (*Profile, error)
	SetActiveProfile(ctx context.Context, id int64) error
	// UpdateProfileCredential replaces the credential only if it still equals
	// previous. It reports false when another process changed or removed it.
	UpdateProfileCredential(ctx context.Context, id int64, previous, credential string) (bool, error)
	// UpdateProfileOrg returns ErrProfileNotFound if the profile was removed or
	// replaced.
	UpdateProfileOrg(ctx context.Context, id int64, orgID, orgName string) error
	// DeleteProfile removes the profile. If it was active, no profile is active
	// afterwards.
	DeleteProfile(ctx context.Context, id int64) error
}

var profileNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)

// ValidProfileName reports whether name can name a profile: lower-case letters,
// digits, '-' and '_', starting with a letter or digit, at most 63 characters.
func ValidProfileName(name string) bool { return profileNameRe.MatchString(name) }

type profilesStore struct {
	db *sql.DB
}

var _ Store = (*profilesStore)(nil)

func (s *profilesStore) SaveProfile(ctx context.Context, p Profile, replaceID int64) (*Profile, error) {
	if !ValidProfileName(p.Name) {
		return nil, fmt.Errorf("invalid profile name %q", p.Name)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	q := db.New(tx)
	existing, err := q.GetProfileByName(ctx, p.Name)
	switch {
	case err == nil && existing.ID != replaceID:
		return nil, ErrProfileExists
	case err == nil:
		// A new ID makes any write from a process still holding the old
		// profile miss, instead of overwriting the new credential.
		if _, err := q.DeleteProfile(ctx, existing.ID); err != nil {
			return nil, fmt.Errorf("failed to replace profile %q: %w", p.Name, err)
		}
	case !errors.Is(err, sql.ErrNoRows):
		return nil, fmt.Errorf("failed to read profile %q: %w", p.Name, err)
	}
	now := toZulu(time.Now())
	row, err := q.InsertProfile(ctx, db.InsertProfileParams{
		Name:       p.Name,
		Kind:       string(p.Kind),
		Credential: p.Credential,
		OrgID:      nullString(p.OrgID),
		OrgName:    nullString(p.OrgName),
		CreatedAt:  now,
		UpdatedAt:  now,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to save profile %q: %w", p.Name, err)
	}
	if _, err := q.SetActiveProfileID(ctx, row.ID); err != nil {
		return nil, fmt.Errorf("failed to activate profile %q: %w", p.Name, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("failed to commit profile %q: %w", p.Name, err)
	}
	clearWAL(ctx, s.db)
	return profileFromRow(row), nil
}

func (s *profilesStore) GetProfileByName(ctx context.Context, name string) (*Profile, error) {
	row, err := db.New(s.db).GetProfileByName(ctx, name)
	if err != nil {
		return nil, notFound(err, "profile %q", name)
	}
	return profileFromRow(row), nil
}

func (s *profilesStore) GetProfileByID(ctx context.Context, id int64) (*Profile, error) {
	row, err := db.New(s.db).GetProfileByID(ctx, id)
	if err != nil {
		return nil, notFound(err, "profile %d", id)
	}
	return profileFromRow(row), nil
}

func (s *profilesStore) ListProfiles(ctx context.Context) ([]*Profile, error) {
	rows, err := db.New(s.db).ListProfiles(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list profiles: %w", err)
	}
	out := make([]*Profile, 0, len(rows))
	for _, row := range rows {
		out = append(out, profileFromRow(row))
	}
	return out, nil
}

func (s *profilesStore) GetActiveProfile(ctx context.Context) (*Profile, error) {
	q := db.New(s.db)
	id, err := q.GetActiveProfileID(ctx)
	if err != nil {
		return nil, notFound(err, "active profile")
	}
	if !id.Valid {
		return nil, ErrProfileNotFound
	}
	row, err := q.GetProfileByID(ctx, id.Int64)
	if err != nil {
		return nil, notFound(err, "active profile")
	}
	return profileFromRow(row), nil
}

func (s *profilesStore) SetActiveProfile(ctx context.Context, id int64) error {
	n, err := db.New(s.db).SetActiveProfileID(ctx, id)
	if err != nil {
		return fmt.Errorf("failed to set the active profile: %w", err)
	}
	if n == 0 {
		return ErrProfileNotFound
	}
	return nil
}

func (s *profilesStore) UpdateProfileCredential(ctx context.Context, id int64, previous, credential string) (bool, error) {
	n, err := db.New(s.db).UpdateProfileCredential(ctx, db.UpdateProfileCredentialParams{
		Credential: credential,
		UpdatedAt:  toZulu(time.Now()),
		ID:         id,
		Previous:   previous,
	})
	if err != nil {
		return false, fmt.Errorf("failed to update profile %d: %w", id, err)
	}
	clearWAL(ctx, s.db)
	return n == 1, nil
}

func (s *profilesStore) UpdateProfileOrg(ctx context.Context, id int64, orgID, orgName string) error {
	n, err := db.New(s.db).UpdateProfileOrg(ctx, db.UpdateProfileOrgParams{
		OrgID:     nullString(orgID),
		OrgName:   nullString(orgName),
		UpdatedAt: toZulu(time.Now()),
		ID:        id,
	})
	if err != nil {
		return fmt.Errorf("failed to update profile %d: %w", id, err)
	}
	if n == 0 {
		return ErrProfileNotFound
	}
	return nil
}

func (s *profilesStore) DeleteProfile(ctx context.Context, id int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	q := db.New(tx)
	n, err := q.DeleteProfile(ctx, id)
	if err != nil {
		return fmt.Errorf("failed to delete profile %d: %w", id, err)
	}
	if n == 0 {
		return ErrProfileNotFound
	}
	if err := q.ClearActiveProfileIfID(ctx, sql.NullInt64{Int64: id, Valid: true}); err != nil {
		return fmt.Errorf("failed to clear the active profile: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit profile deletion: %w", err)
	}
	clearWAL(ctx, s.db)
	return nil
}

// clearWAL empties the write-ahead log, which can still hold a credential that
// was just removed or replaced. It is best effort, because another process that
// is using the database can prevent it.
func clearWAL(ctx context.Context, conn *sql.DB) {
	_, _ = conn.ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`)
}

func profileFromRow(row db.Profile) *Profile {
	return &Profile{
		ID:         row.ID,
		Name:       row.Name,
		Kind:       ProfileKind(row.Kind),
		Credential: row.Credential,
		OrgID:      row.OrgID.String,
		OrgName:    row.OrgName.String,
		CreatedAt:  fromZulu(row.CreatedAt),
		UpdatedAt:  fromZulu(row.UpdatedAt),
	}
}

func nullString(s string) sql.NullString {
	return sql.NullString{String: s, Valid: s != ""}
}

func notFound(err error, format string, args ...any) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrProfileNotFound
	}
	return fmt.Errorf("failed to read "+format+": %w", append(args, err)...)
}
