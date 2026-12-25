package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/AlexGalhardo/stuarty/service"

	"github.com/AlexGalhardo/vukem/database"
	"github.com/AlexGalhardo/vukem/schema"
)

// SnapshotDatabase writes a consistent copy of the database at dbPath to dest with VACUUM INTO, the
// SQLite online backup: it reads one transaction of a database that another process (the server) may
// be writing, and never copies the live file (SDD-009 section 21.4). dest must not exist. The
// copy is not migrated and no lock of the workspace is needed.
func SnapshotDatabase(ctx context.Context, dbPath, dest string) error {
	path := filepath.ToSlash(dbPath)
	if i := strings.IndexAny(path, "?#%"); i >= 0 {
		return fmt.Errorf("store: snapshot: the path holds %q", path[i])
	}

	if info, err := os.Stat(dbPath); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("store: snapshot: there is no database at %s: this is not a workspace", dbPath)
		}

		return fmt.Errorf("store: snapshot: %w", err)
	} else if info.Size() == 0 {
		return fmt.Errorf("store: snapshot: the database at %s is empty: the workspace was never started", dbPath)
	}

	if _, err := os.Stat(dest); err == nil {
		return fmt.Errorf("store: snapshot: %s already exists", dest)
	}

	db, err := database.Open(ctx, "file:"+path)
	if err != nil {
		return fmt.Errorf("store: snapshot: open the database: %w", err)
	}

	defer func() { _ = db.Close() }()

	if _, err := db.ExecContext(ctx, "VACUUM INTO ?", dest); err != nil {
		_ = os.Remove(dest)

		return fmt.Errorf("store: snapshot: %w", err)
	}

	if err := dropInstallationKeys(ctx, dest); err != nil {
		_ = os.Remove(dest)

		return fmt.Errorf("store: snapshot: %w", err)
	}

	return os.Chmod(dest, 0o600)
}

// uriPath escapes the characters that would end the path of a SQLite URI, or change it: the folder of a backup
// is the person's choice and may hold them.
var uriPath = strings.NewReplacer("%", "%25", "?", "%3f", "#", "%23")

// dropInstallationKeys leaves the keys of local mode out of a backup: their rows in api_keys and in the token
// table. When it deleted one it compacts the copy, so that the deleted rows do not stay in its free pages; with
// none, the copy is left as VACUUM INTO wrote it. A backup holds no credential, as it holds no token file and no
// master key, so a restore brings back no key and cannot bring back one that was revoked after the copy (SDD-007
// section 3.11 item 14). The keys of network mode are users' and are copied as they were. A copy made before
// the tables existed has nothing to drop.
//
// The copy is opened in place (mode=rw never creates another file), on one connection and with no write-ahead
// log: what it deletes is in the one file that the manifest of the backup lists, or the backup fails.
func dropInstallationKeys(ctx context.Context, dest string) (err error) {
	db, err := sql.Open("sqlite", "file:"+uriPath.Replace(filepath.ToSlash(dest))+
		"?mode=rw&_pragma=journal_mode(DELETE)&_pragma=temp_store(MEMORY)")
	if err != nil {
		return fmt.Errorf("open the copy: %w", err)
	}

	db.SetMaxOpenConns(1)

	defer func() { err = errors.Join(err, db.Close()) }()

	var dropped int64

	for _, t := range []struct{ name, drop string }{
		{"api_keys", `DELETE FROM api_keys WHERE user_id = ?`},
		{"access_tokens", `DELETE FROM access_tokens WHERE user_id = ?`},
	} {
		var one int

		switch err := db.QueryRowContext(ctx,
			`SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = ?`, t.name).Scan(&one); {
		case errors.Is(err, sql.ErrNoRows):
			continue
		case err != nil:
			return err
		}

		res, err := db.ExecContext(ctx, t.drop, service.InstallationKeyOwner)
		if err != nil {
			return fmt.Errorf("drop the keys of the installation: %w", err)
		}

		n, err := res.RowsAffected()
		if err != nil {
			return err
		}

		dropped += n
	}

	if dropped == 0 {
		return nil
	}

	if _, err := db.ExecContext(ctx, `VACUUM`); err != nil {
		return fmt.Errorf("compact the copy: %w", err)
	}

	return nil
}

// DatabaseHasAccount reports whether the database file at dbPath holds a local account (ADR-0052). It only reads:
// the file may be in a backup folder, whose manifest lists every file, so it leaves no log or shared memory beside
// it. A missing file or a database from before the accounts table has none.
func DatabaseHasAccount(ctx context.Context, dbPath string) (bool, error) {
	path := filepath.ToSlash(dbPath)
	if i := strings.IndexAny(path, "?#%"); i >= 0 {
		return false, fmt.Errorf("store: account check: the path holds %q", path[i])
	}

	if info, err := os.Stat(dbPath); err != nil || info.Size() == 0 {
		if err == nil || errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}

		return false, fmt.Errorf("store: account check: %w", err)
	}

	// Immutable leaves nothing beside the file, but it ignores a write-ahead log, which a live workspace may hold.
	dsn := "file:" + path + "?mode=ro&immutable=1"
	if info, err := os.Stat(dbPath + "-wal"); err == nil && info.Size() > 0 {
		dsn = "file:" + path + "?mode=ro"
	}

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return false, fmt.Errorf("store: account check: %w", err)
	}

	defer func() { _ = db.Close() }()

	var tables int
	if err := db.QueryRowContext(ctx,
		`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'accounts'`).Scan(&tables); err != nil {
		return false, fmt.Errorf("store: account check: %w", err)
	}

	if tables == 0 {
		return false, nil
	}

	var rows int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM accounts`).Scan(&rows); err != nil {
		return false, fmt.Errorf("store: account check: %w", err)
	}

	return rows > 0, nil
}

// CheckBackupDatabase opens a backup's db.sqlite strictly read-only (leaving no -wal or -shm files behind)
// and verifies that SQLite integrity passes, every recorded migration is known to this binary, and no stored
// document exceeds o.SchemaVersion. Callers run this before swapping a staged restore into the live workspace
// so a corrupt or newer-version backup never bricks startup.
func CheckBackupDatabase(ctx context.Context, dbPath string, o Options) error {
	info, err := os.Stat(dbPath)
	if err != nil {
		return fmt.Errorf("store: check backup database: %w", err)
	}

	if info.Size() == 0 {
		return errors.New("store: check backup database: database file is empty")
	}

	dsn := "file:" + uriPath.Replace(filepath.ToSlash(dbPath)) + "?mode=ro&immutable=1"

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return fmt.Errorf("store: check backup database: %w", err)
	}

	defer func() { _ = db.Close() }()

	var integrity string
	if err := db.QueryRowContext(ctx, "PRAGMA integrity_check(1)").Scan(&integrity); err != nil {
		return fmt.Errorf("store: check backup database integrity: %w", err)
	}

	if integrity != "ok" {
		return fmt.Errorf("store: backup database failed integrity check: %s", integrity)
	}

	migs := o.Migrations
	if migs == nil {
		migs = Migrations()
	}

	if err := checkReadOnlyMigrations(ctx, db, migs); err != nil {
		return err
	}

	return checkReadOnlySchemaVersions(ctx, db, o.SchemaVersion)
}

func checkReadOnlyMigrations(ctx context.Context, db *sql.DB, migs []schema.Migration) error {
	var hasTable int
	if err := db.QueryRowContext(ctx,
		`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'migrations'`).Scan(&hasTable); err != nil {
		return fmt.Errorf("store: check backup migrations: %w", err)
	}

	if hasTable == 0 {
		return nil
	}

	known := make(map[string]bool, len(migs))
	for _, m := range migs {
		known[m.ID] = true
	}

	rows, err := db.QueryContext(ctx, `SELECT id FROM migrations ORDER BY id`)
	if err != nil {
		return fmt.Errorf("store: check backup migrations: %w", err)
	}

	defer func() { _ = rows.Close() }()

	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return fmt.Errorf("store: check backup migrations: %w", err)
		}

		if !known[id] {
			return &NewerWorkspaceError{Detail: "migration " + id + " is unknown"}
		}
	}

	return rows.Err()
}

func checkReadOnlySchemaVersions(ctx context.Context, db *sql.DB, known int) error {
	if known <= 0 {
		return nil
	}

	for _, table := range []string{"timelines", "projects", "templates"} {
		var exists int
		err := db.QueryRowContext(
			ctx,
			"SELECT count(*) FROM pragma_table_info(?) WHERE name = 'schema_version'",
			table,
		).Scan(&exists)
		if err != nil {
			return fmt.Errorf("store: check backup schema version: %w", err)
		}

		if exists == 0 {
			continue
		}

		var highest sql.NullInt64
		if err := db.QueryRowContext(ctx, "SELECT max(schema_version) FROM "+table).Scan(&highest); err != nil {
			return fmt.Errorf("store: check backup schema version: %w", err)
		}

		if highest.Valid && highest.Int64 > int64(known) {
			return &NewerWorkspaceError{
				Detail: fmt.Sprintf("%s hold schema version %d and this binary knows %d", table, highest.Int64, known),
			}
		}
	}

	return nil
}
