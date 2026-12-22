package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// legacySchema is the v1.2 schema.
const legacySchema = `
CREATE TABLE globals (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL, description TEXT NOT NULL, value TEXT NOT NULL, created_at TEXT NOT NULL, last_used_at TEXT NOT NULL);
CREATE TABLE auths (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL, description TEXT NOT NULL, value TEXT NOT NULL, created_at TEXT NOT NULL, last_used_at TEXT NOT NULL);
`

type legacySeed struct {
	table, name, description, value, lastUsedAt string
}

// seedLegacyDB writes a v1.2 database into dir.
func seedLegacyDB(t *testing.T, dir string, rows ...legacySeed) {
	t.Helper()
	conn, err := sql.Open("sqlite", filepath.Join(dir, dbName))
	require.NoError(t, err)
	defer func() { _ = conn.Close() }()
	_, err = conn.Exec(legacySchema)
	require.NoError(t, err)
	for _, r := range rows {
		_, err := conn.Exec(`INSERT INTO `+r.table+` (name, description, value, created_at, last_used_at) VALUES (?, ?, ?, ?, ?)`,
			r.name, r.description, r.value, r.lastUsedAt, r.lastUsedAt)
		require.NoError(t, err)
	}
}

func token(description, value, at string) legacySeed {
	return legacySeed{"auths", legacyTokenName, description, value, at}
}

func session(value, at string) legacySeed {
	return legacySeed{"auths", legacySessionName, "you@example.com", value, at}
}

func orgID(value, at string) legacySeed {
	return legacySeed{"globals", legacyOrgIDName, "ci", value, at}
}

func profileNames(t *testing.T, s Store) map[string]*Profile {
	t.Helper()
	all, err := s.ListProfiles(context.Background())
	require.NoError(t, err)
	out := map[string]*Profile{}
	for _, p := range all {
		out[p.Name] = p
	}
	return out
}

func TestMigrateV12(t *testing.T) {
	ctx := context.Background()

	t.Run("tokens, a session and organizations become profiles", func(t *testing.T) {
		dir := t.TempDir()
		seedLegacyDB(t, dir,
			token("ci", "pat-ci", "2026-01-01T00:00:00Z"),
			token("My Laptop!", "pat-laptop", "2026-01-03T00:00:00Z"),
			session(`{"access_token":"old"}`, "2026-01-01T00:00:00Z"),
			session(`{"access_token":"new","org_id":"11111111-1111-1111-1111-111111111111","org_name":"Acme"}`, "2026-01-02T00:00:00Z"),
			orgID("aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", "2026-01-01T00:00:00Z"),
			orgID("bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb", "2026-01-02T00:00:00Z"),
		)

		var report MigrationReport
		s, err := New(dir, OnMigrated(func(r MigrationReport) { report = r }))
		require.NoError(t, err)

		assert.Equal(t, 3, report.Profiles)
		assert.Equal(t, []string{"aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"}, report.DroppedOrgIDs)

		got := profileNames(t, s)
		require.Len(t, got, 3)
		assert.Equal(t, ProfileKindPersonalAccessToken, got["ci"].Kind)
		assert.JSONEq(t, `{"token":"pat-ci"}`, got["ci"].Credential)
		assert.Equal(t, "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb", got["ci"].OrgID)
		assert.Equal(t, "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb", got["my-laptop"].OrgID)
		assert.Equal(t, ProfileKindBrowser, got["default"].Kind)
		assert.Contains(t, got["default"].Credential, `"new"`)
		assert.Equal(t, "11111111-1111-1111-1111-111111111111", got["default"].OrgID)
		assert.Equal(t, "Acme", got["default"].OrgName)

		// The newest token (2026-01-03) is newer than the session (2026-01-02).
		active, err := s.GetActiveProfile(ctx)
		require.NoError(t, err)
		assert.Equal(t, "my-laptop", active.Name)
	})

	t.Run("the session wins when its time equals the newest token", func(t *testing.T) {
		dir := t.TempDir()
		seedLegacyDB(t, dir,
			token("ci", "pat", "2026-01-01T00:00:00Z"),
			session(`{"access_token":"at"}`, "2026-01-01T00:00:00Z"),
		)
		s, err := New(dir)
		require.NoError(t, err)
		active, err := s.GetActiveProfile(ctx)
		require.NoError(t, err)
		assert.Equal(t, "default", active.Name)
	})

	t.Run("names are cleaned and made unique", func(t *testing.T) {
		dir := t.TempDir()
		seedLegacyDB(t, dir,
			token("", "a", "2026-01-01T00:00:00Z"),
			token("!!!", "b", "2026-01-01T00:00:00Z"),
			token("default", "c", "2026-01-01T00:00:00Z"),
			session(`{"access_token":"at"}`, "2026-01-01T00:00:00Z"),
		)
		s, err := New(dir)
		require.NoError(t, err)
		got := profileNames(t, s)
		assert.Contains(t, got, "token")
		assert.Contains(t, got, "token-2")
		assert.Equal(t, ProfileKindPersonalAccessToken, got["default"].Kind)
		assert.Equal(t, ProfileKindBrowser, got["browser"].Kind)
	})

	t.Run("an organization ID with no token to keep it is reported", func(t *testing.T) {
		dir := t.TempDir()
		seedLegacyDB(t, dir,
			session(`{"access_token":"at"}`, "2026-01-01T00:00:00Z"),
			orgID("aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", "2026-01-01T00:00:00Z"),
		)
		var report MigrationReport
		_, err := New(dir, OnMigrated(func(r MigrationReport) { report = r }))
		require.NoError(t, err)
		assert.Equal(t, []string{"aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"}, report.DroppedOrgIDs)
	})

	t.Run("rows the migration does not recognize are kept", func(t *testing.T) {
		dir := t.TempDir()
		seedLegacyDB(t, dir,
			token("ci", "pat", "2026-01-01T00:00:00Z"),
			legacySeed{"globals", "something-else", "x", "keep-me", "2026-01-01T00:00:00Z"},
		)
		_, err := New(dir)
		require.NoError(t, err)
		conn, err := sql.Open("sqlite", filepath.Join(dir, dbName))
		require.NoError(t, err)
		defer func() { _ = conn.Close() }()
		var value string
		require.NoError(t, conn.QueryRow(`SELECT value FROM globals`).Scan(&value))
		assert.Equal(t, "keep-me", value)
		var auths int
		require.NoError(t, conn.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name = 'auths'`).Scan(&auths))
		assert.Zero(t, auths, "the emptied auths table is dropped")
	})

	t.Run("only a session, and no active organization", func(t *testing.T) {
		dir := t.TempDir()
		seedLegacyDB(t, dir, session(`{"access_token":"at"}`, "2026-01-01T00:00:00Z"))
		s, err := New(dir)
		require.NoError(t, err)
		active, err := s.GetActiveProfile(ctx)
		require.NoError(t, err)
		assert.Equal(t, "default", active.Name)
		assert.Empty(t, active.OrgID)
	})

	t.Run("the v1.2 tables are dropped and the migration runs once", func(t *testing.T) {
		dir := t.TempDir()
		seedLegacyDB(t, dir, token("ci", "pat", "2026-01-01T00:00:00Z"))
		calls := 0
		_, err := New(dir, OnMigrated(func(MigrationReport) { calls++ }))
		require.NoError(t, err)
		_, err = New(dir, OnMigrated(func(MigrationReport) { calls++ }))
		require.NoError(t, err)
		assert.Equal(t, 1, calls)

		conn, err := sql.Open("sqlite", filepath.Join(dir, dbName))
		require.NoError(t, err)
		defer func() { _ = conn.Close() }()
		var n int
		require.NoError(t, conn.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name IN ('auths', 'globals')`).Scan(&n))
		assert.Zero(t, n)
	})

	t.Run("a failed migration changes nothing", func(t *testing.T) {
		dir := t.TempDir()
		seedLegacyDB(t, dir, token("ci", "pat", "2026-01-01T00:00:00Z"))
		conn, err := sql.Open("sqlite", filepath.Join(dir, dbName))
		require.NoError(t, err)
		_, err = conn.Exec(`CREATE TRIGGER block_delete BEFORE DELETE ON auths BEGIN SELECT RAISE(ABORT, 'blocked'); END`)
		require.NoError(t, err)
		require.NoError(t, conn.Close())

		_, err = New(dir)
		require.ErrorContains(t, err, "blocked")

		conn, err = sql.Open("sqlite", filepath.Join(dir, dbName))
		require.NoError(t, err)
		defer func() { _ = conn.Close() }()
		var tokens, profiles, version int
		require.NoError(t, conn.QueryRow(`SELECT count(*) FROM auths`).Scan(&tokens))
		require.NoError(t, conn.QueryRow(`SELECT count(*) FROM profiles`).Scan(&profiles))
		require.NoError(t, conn.QueryRow(`PRAGMA user_version`).Scan(&version))
		assert.Equal(t, 1, tokens)
		assert.Zero(t, profiles)
		assert.Zero(t, version)
	})

	t.Run("a new database reports nothing", func(t *testing.T) {
		called := false
		_, err := New(t.TempDir(), OnMigrated(func(MigrationReport) { called = true }))
		require.NoError(t, err)
		assert.False(t, called)
	})
}

func TestMigrateWipesDiscardedSessions(t *testing.T) {
	dir := t.TempDir()
	seedLegacyDB(t, dir,
		session(`{"access_token":"discarded-session"}`, "2026-01-01T00:00:00Z"),
		session(`{"access_token":"kept-session"}`, "2026-01-02T00:00:00Z"),
	)
	s, err := New(dir)
	require.NoError(t, err)
	assert.Contains(t, profileNames(t, s)["default"].Credential, "kept-session")
	assertNotOnDisk(t, dir, "discarded-session")
}
