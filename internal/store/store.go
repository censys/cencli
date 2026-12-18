package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	"github.com/gofrs/flock"
	_ "modernc.org/sqlite"

	storedb "github.com/censys/cencli/internal/store/db"
)

const (
	// the name of the database file
	dbName = "cencli.db"
)

// Option configures New.
type Option func(*options)

type options struct {
	onMigrated func(MigrationReport)
}

// OnMigrated registers a function that New calls once, after it moves
// credentials from the v1.2 tables into profiles.
func OnMigrated(f func(MigrationReport)) Option {
	return func(o *options) { o.onMigrated = f }
}

func New(dataDir string, opts ...Option) (Store, error) {
	o := options{}
	for _, opt := range opts {
		opt(&o)
	}

	_, err := os.Stat(dataDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("directory %s does not exist", dataDir)
		}
		return nil, fmt.Errorf("failed to check if data directory exists: %w", err)
	}

	dbPath := filepath.Join(dataDir, dbName)
	fileLock := flock.New(dbPath + ".lock")
	if err := fileLock.Lock(); err != nil {
		return nil, fmt.Errorf("failed to acquire database initialization lock: %w", err)
	}
	defer func() { _ = fileLock.Unlock() }()

	// Create the database owner-only before SQLite opens it, so it is never
	// readable by others, even briefly. SQLite gives the -wal and -shm files
	// the mode of the database file.
	f, err := os.OpenFile(dbPath, os.O_RDONLY|os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("failed to create database: %w", err)
	}
	_ = f.Close()

	// secure_delete overwrites removed credentials with zeros.
	conn, err := sql.Open("sqlite", dbPath+"?_pragma=secure_delete(1)")
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}
	// Apply the busy timeout before any pragma or schema statement that may
	// contend with another cencli process initializing the same database.
	if _, err := conn.Exec(`PRAGMA busy_timeout = 5000;`); err != nil {
		return nil, fmt.Errorf("failed to set busy_timeout: %w", err)
	}
	if _, err := conn.Exec(`PRAGMA journal_mode=WAL;`); err != nil {
		return nil, fmt.Errorf("failed to set journal_mode WAL: %w", err)
	}
	if _, err := conn.Exec(`PRAGMA synchronous = NORMAL;`); err != nil {
		return nil, fmt.Errorf("failed to set synchronous NORMAL: %w", err)
	}
	if _, err := conn.Exec(string(storedb.Schema)); err != nil {
		return nil, fmt.Errorf("failed to execute schema: %w", err)
	}
	for _, path := range []string{dbPath, dbPath + "-wal", dbPath + "-shm"} {
		if err := os.Chmod(path, 0o600); err != nil && !os.IsNotExist(err) {
			return nil, fmt.Errorf("failed to restrict %s: %w", filepath.Base(path), err)
		}
	}

	report, err := migrate(context.Background(), conn)
	if err != nil {
		return nil, err
	}
	if report != nil {
		clearWAL(context.Background(), conn)
		if o.onMigrated != nil {
			o.onMigrated(*report)
		}
	}

	return &profilesStore{db: conn}, nil
}
