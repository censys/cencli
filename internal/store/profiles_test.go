package store

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProfilesStore(t *testing.T) {
	ctx := context.Background()
	newStore := func(t *testing.T) Store {
		t.Helper()
		s, err := New(t.TempDir())
		require.NoError(t, err)
		return s
	}
	pat := func(name, token string) Profile {
		return Profile{Name: name, Kind: ProfileKindPersonalAccessToken, Credential: `{"token":"` + token + `"}`}
	}

	t.Run("save creates a profile and makes it active", func(t *testing.T) {
		s := newStore(t)
		saved, err := s.SaveProfile(ctx, pat("default", "one"), 0)
		require.NoError(t, err)
		active, err := s.GetActiveProfile(ctx)
		require.NoError(t, err)
		assert.Equal(t, saved.ID, active.ID)
	})

	t.Run("save replaces a profile only when allowed, and gives it a new ID", func(t *testing.T) {
		s := newStore(t)
		first, err := s.SaveProfile(ctx, pat("default", "one"), 0)
		require.NoError(t, err)
		_, err = s.SaveProfile(ctx, pat("other", "two"), 0)
		require.NoError(t, err)

		_, err = s.SaveProfile(ctx, pat("default", "three"), 0)
		require.ErrorIs(t, err, ErrProfileExists)

		_, err = s.SaveProfile(ctx, pat("default", "three"), first.ID+100)
		require.ErrorIs(t, err, ErrProfileExists, "replacing needs the ID the caller confirmed")

		second, err := s.SaveProfile(ctx, Profile{Name: "default", Kind: ProfileKindBrowser, Credential: `{}`, OrgID: "org"}, first.ID)
		require.NoError(t, err)
		assert.NotEqual(t, first.ID, second.ID)
		assert.Equal(t, ProfileKindBrowser, second.Kind)
		active, err := s.GetActiveProfile(ctx)
		require.NoError(t, err)
		assert.Equal(t, "default", active.Name)
		ok, err := s.UpdateProfileCredential(ctx, first.ID, `{"token":"one"}`, `{"token":"stale"}`)
		require.NoError(t, err)
		assert.False(t, ok, "a write to the replaced profile must miss")
	})

	t.Run("save rejects an invalid name", func(t *testing.T) {
		_, err := newStore(t).SaveProfile(ctx, pat("Bad Name", "x"), 0)
		require.Error(t, err)
	})

	t.Run("switching and listing", func(t *testing.T) {
		s := newStore(t)
		a, err := s.SaveProfile(ctx, pat("b-profile", "1"), 0)
		require.NoError(t, err)
		_, err = s.SaveProfile(ctx, pat("a-profile", "2"), 0)
		require.NoError(t, err)
		require.NoError(t, s.SetActiveProfile(ctx, a.ID))
		active, err := s.GetActiveProfile(ctx)
		require.NoError(t, err)
		assert.Equal(t, "b-profile", active.Name)

		all, err := s.ListProfiles(ctx)
		require.NoError(t, err)
		require.Len(t, all, 2)
		assert.Equal(t, "a-profile", all[0].Name)
		assert.ErrorIs(t, s.SetActiveProfile(ctx, 999), ErrProfileNotFound)
	})

	t.Run("deleting the active profile leaves no active profile", func(t *testing.T) {
		s := newStore(t)
		keep, err := s.SaveProfile(ctx, pat("keep", "1"), 0)
		require.NoError(t, err)
		gone, err := s.SaveProfile(ctx, pat("gone", "2"), 0)
		require.NoError(t, err)
		require.NoError(t, s.DeleteProfile(ctx, gone.ID))
		_, err = s.GetActiveProfile(ctx)
		assert.ErrorIs(t, err, ErrProfileNotFound)
		_, err = s.GetProfileByID(ctx, keep.ID)
		require.NoError(t, err)
		assert.ErrorIs(t, s.DeleteProfile(ctx, gone.ID), ErrProfileNotFound)
	})

	t.Run("deleting another profile keeps the active one", func(t *testing.T) {
		s := newStore(t)
		other, err := s.SaveProfile(ctx, pat("other", "1"), 0)
		require.NoError(t, err)
		_, err = s.SaveProfile(ctx, pat("active", "2"), 0)
		require.NoError(t, err)
		require.NoError(t, s.DeleteProfile(ctx, other.ID))
		active, err := s.GetActiveProfile(ctx)
		require.NoError(t, err)
		assert.Equal(t, "active", active.Name)
	})

	t.Run("credential and organization updates", func(t *testing.T) {
		s := newStore(t)
		p, err := s.SaveProfile(ctx, pat("default", "1"), 0)
		require.NoError(t, err)
		ok, err := s.UpdateProfileCredential(ctx, p.ID, `{"token":"1"}`, `{"token":"2"}`)
		require.NoError(t, err)
		assert.True(t, ok)
		ok, err = s.UpdateProfileCredential(ctx, p.ID, `{"token":"1"}`, `{"token":"3"}`)
		require.NoError(t, err)
		assert.False(t, ok, "a write based on an old credential must miss")
		require.NoError(t, s.UpdateProfileOrg(ctx, p.ID, "org-id", "Org"))
		got, err := s.GetProfileByName(ctx, "default")
		require.NoError(t, err)
		assert.JSONEq(t, `{"token":"2"}`, got.Credential)
		assert.Equal(t, "org-id", got.OrgID)
		require.NoError(t, s.UpdateProfileOrg(ctx, p.ID, "", ""))
		got, err = s.GetProfileByName(ctx, "default")
		require.NoError(t, err)
		assert.Empty(t, got.OrgID)
	})

	t.Run("updating a removed profile's organization fails", func(t *testing.T) {
		s := newStore(t)
		p, err := s.SaveProfile(ctx, pat("default", "1"), 0)
		require.NoError(t, err)
		require.NoError(t, s.DeleteProfile(ctx, p.ID))
		assert.ErrorIs(t, s.UpdateProfileOrg(ctx, p.ID, "org", ""), ErrProfileNotFound)
	})

	t.Run("unknown names are not found", func(t *testing.T) {
		_, err := newStore(t).GetProfileByName(ctx, "nope")
		assert.ErrorIs(t, err, ErrProfileNotFound)
	})
}

func assertNotOnDisk(t *testing.T, dir, secret string) {
	t.Helper()
	for _, name := range []string{dbName, dbName + "-wal"} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		require.NoError(t, err)
		assert.False(t, bytes.Contains(b, []byte(secret)), "%s holds %s", name, secret)
	}
}

func TestRemovedCredentialsLeaveNoTrace(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, err := New(dir)
	require.NoError(t, err)

	pat := func(token string) Profile {
		return Profile{Name: "default", Kind: ProfileKindPersonalAccessToken, Credential: `{"token":"` + token + `"}`}
	}
	p, err := s.SaveProfile(ctx, pat("secret-first"), 0)
	require.NoError(t, err)
	p, err = s.SaveProfile(ctx, pat("secret-replaced"), p.ID)
	require.NoError(t, err)
	assertNotOnDisk(t, dir, "secret-first")
	ok, err := s.UpdateProfileCredential(ctx, p.ID, p.Credential, `{"token":"secret-refreshed"}`)
	require.NoError(t, err)
	require.True(t, ok)
	assertNotOnDisk(t, dir, "secret-replaced")
	require.NoError(t, s.DeleteProfile(ctx, p.ID))
	assertNotOnDisk(t, dir, "secret-refreshed")
}

func TestNewRestrictsFileModes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no Unix file modes")
	}
	dir := t.TempDir()
	require.NoError(t, os.Chmod(dir, 0o755))
	_, err := New(dir)
	require.NoError(t, err)

	// The directory may be one the user chose with CENCLI_DATA_DIR, so the
	// store leaves its mode alone and restricts only its own files.
	info, err := os.Stat(dir)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o755), info.Mode().Perm())
	info, err = os.Stat(filepath.Join(dir, dbName))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
}

func TestValidProfileName(t *testing.T) {
	for _, ok := range []string{"default", "ci", "acme-prod", "a_b", "0"} {
		assert.True(t, ValidProfileName(ok), ok)
	}
	for _, bad := range []string{"", "Default", "-x", "has space", "a/b"} {
		assert.False(t, ValidProfileName(bad), bad)
	}
}
