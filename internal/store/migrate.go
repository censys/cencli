package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	db "github.com/censys/cencli/gen/db"
)

// schemaVersion is the PRAGMA user_version this build writes after migrating.
const schemaVersion = 1

// Names the v1.2 store used for its rows.
const (
	legacyTokenName   = "personal-access-token"
	legacySessionName = "oauth-session"
	legacyOrgIDName   = "org-id"
)

// MigrationReport describes what the upgrade migration moved.
type MigrationReport struct {
	Profiles      int
	DroppedOrgIDs []string
}

// legacyRow is one row of the v1.2 auths or globals table.
type legacyRow struct {
	id          int64
	name        string
	description string
	value       string
	lastUsedAt  time.Time
}

// migrate brings the database to schemaVersion. It runs under the store's file
// lock, and each step runs in one transaction. It returns a report when it
// moved credentials from the v1.2 tables.
func migrate(ctx context.Context, conn *sql.DB) (*MigrationReport, error) {
	var version int
	if err := conn.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&version); err != nil {
		return nil, fmt.Errorf("failed to read the schema version: %w", err)
	}
	if version >= schemaVersion {
		return nil, nil
	}

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to begin migration: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	report, err := migrateLegacyCredentials(ctx, tx)
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`PRAGMA user_version = %d`, schemaVersion)); err != nil {
		return nil, fmt.Errorf("failed to write the schema version: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("failed to commit migration: %w", err)
	}
	return report, nil
}

// migrateLegacyCredentials moves the v1.2 personal access tokens, OAuth session
// and active organization into profiles. It deletes the rows it recognizes and
// drops each v1.2 table that is then empty.
func migrateLegacyCredentials(ctx context.Context, tx *sql.Tx) (*MigrationReport, error) {
	auths, err := readLegacyRows(ctx, tx, "auths")
	if err != nil {
		return nil, err
	}
	globals, err := readLegacyRows(ctx, tx, "globals")
	if err != nil {
		return nil, err
	}
	if auths == nil && globals == nil {
		return nil, nil
	}

	var tokens, sessions, orgIDs []legacyRow
	for _, r := range auths {
		switch r.name {
		case legacyTokenName:
			tokens = append(tokens, r)
		case legacySessionName:
			sessions = append(sessions, r)
		}
	}
	for _, r := range globals {
		if r.name == legacyOrgIDName {
			orgIDs = append(orgIDs, r)
		}
	}

	report := &MigrationReport{}
	activeOrg := latest(orgIDs)
	for _, r := range orgIDs {
		// Only token profiles keep the active organization, as their default.
		if len(tokens) == 0 || r.id != activeOrg.id {
			report.DroppedOrgIDs = append(report.DroppedOrgIDs, r.value)
		}
	}

	q := db.New(tx)
	now := toZulu(time.Now())
	taken := map[string]bool{}
	profileIDs := map[int64]int64{}

	for _, r := range tokens {
		credential, err := json.Marshal(struct {
			Token string `json:"token"`
		}{r.value})
		if err != nil {
			return nil, err
		}
		orgID := ""
		if activeOrg != nil {
			orgID = activeOrg.value
		}
		row, err := q.InsertProfile(ctx, db.InsertProfileParams{
			Name:       uniqueName(taken, sanitizeProfileName(r.description, "token")),
			Kind:       string(ProfileKindPersonalAccessToken),
			Credential: string(credential),
			OrgID:      nullString(orgID),
			CreatedAt:  now,
			UpdatedAt:  now,
		})
		if err != nil {
			return nil, fmt.Errorf("failed to migrate a personal access token: %w", err)
		}
		profileIDs[r.id] = row.ID
		report.Profiles++
	}

	session := latest(sessions)
	if session != nil {
		var binding struct {
			OrgID   string `json:"org_id"`
			OrgName string `json:"org_name"`
		}
		_ = json.Unmarshal([]byte(session.value), &binding)
		name := "default"
		if taken[name] {
			name = uniqueName(taken, "browser")
		}
		taken[name] = true
		row, err := q.InsertProfile(ctx, db.InsertProfileParams{
			Name:       name,
			Kind:       string(ProfileKindBrowser),
			Credential: session.value,
			OrgID:      nullString(binding.OrgID),
			OrgName:    nullString(binding.OrgName),
			CreatedAt:  now,
			UpdatedAt:  now,
		})
		if err != nil {
			return nil, fmt.Errorf("failed to migrate the browser login: %w", err)
		}
		profileIDs[session.id] = row.ID
		report.Profiles++
	}

	// The v1.2 rules: the later last_used_at of the OAuth session and the newest
	// token wins, and the OAuth session wins when the two times are equal.
	active := session
	if token := latest(tokens); token != nil && (active == nil || token.lastUsedAt.After(active.lastUsedAt)) {
		active = token
	}
	if active != nil {
		if _, err := q.SetActiveProfileID(ctx, profileIDs[active.id]); err != nil {
			return nil, fmt.Errorf("failed to set the active profile: %w", err)
		}
	}

	for table, names := range map[string][]string{
		"auths":   {legacyTokenName, legacySessionName},
		"globals": {legacyOrgIDName},
	} {
		if err := deleteLegacyRows(ctx, tx, table, names); err != nil {
			return nil, err
		}
	}
	return report, nil
}

// deleteLegacyRows deletes the rows with the given names from a v1.2 table, and
// drops the table if no other rows remain.
func deleteLegacyRows(ctx context.Context, tx *sql.Tx, table string, names []string) error {
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&exists); err != nil {
		return fmt.Errorf("failed to look up the %s table: %w", table, err)
	}
	if exists == 0 {
		return nil
	}
	for _, name := range names {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE name = ?`, name); err != nil {
			return fmt.Errorf("failed to clear the %s table: %w", table, err)
		}
	}
	var left int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM `+table).Scan(&left); err != nil {
		return fmt.Errorf("failed to count the %s table: %w", table, err)
	}
	if left > 0 {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `DROP TABLE `+table); err != nil {
		return fmt.Errorf("failed to drop the %s table: %w", table, err)
	}
	return nil
}

// readLegacyRows returns every row of a v1.2 table in row ID order, or nil when
// the table does not exist.
func readLegacyRows(ctx context.Context, tx *sql.Tx, table string) ([]legacyRow, error) {
	var name string
	err := tx.QueryRowContext(ctx, `SELECT name FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&name)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to look up the %s table: %w", table, err)
	}

	rows, err := tx.QueryContext(ctx, `SELECT id, name, description, value, last_used_at FROM `+table+` ORDER BY id ASC`)
	if err != nil {
		return nil, fmt.Errorf("failed to read the %s table: %w", table, err)
	}
	defer func() { _ = rows.Close() }()

	out := []legacyRow{}
	for rows.Next() {
		var r legacyRow
		var lastUsedAt string
		if err := rows.Scan(&r.id, &r.name, &r.description, &r.value, &lastUsedAt); err != nil {
			return nil, fmt.Errorf("failed to read the %s table: %w", table, err)
		}
		r.lastUsedAt = fromZulu(lastUsedAt)
		out = append(out, r)
	}
	return out, rows.Err()
}

// latest returns the row with the latest last_used_at. When two rows have the
// same time, the one with the higher row ID wins.
func latest(rows []legacyRow) *legacyRow {
	var best *legacyRow
	for i := range rows {
		r := &rows[i]
		if best == nil || r.lastUsedAt.After(best.lastUsedAt) ||
			(r.lastUsedAt.Equal(best.lastUsedAt) && r.id > best.id) {
			best = r
		}
	}
	return best
}

// sanitizeProfileName lower-cases s and keeps letters, digits, '-' and '_'.
func sanitizeProfileName(s, fallback string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		case r == ' ':
			b.WriteRune('-')
		}
	}
	name := strings.TrimLeft(b.String(), "-_")
	if len(name) > 56 {
		name = name[:56]
	}
	if name == "" {
		return fallback
	}
	return name
}

// uniqueName returns base, or base-2, base-3 and so on, and records the result
// as taken.
func uniqueName(taken map[string]bool, base string) string {
	name := base
	for i := 2; taken[name]; i++ {
		name = fmt.Sprintf("%s-%d", base, i)
	}
	taken[name] = true
	return name
}
