package repository

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io/fs"
	"strings"
)

// Overlapping instances may verify the existing schema, never change it.
// A new migration needs its own compatibility review before a rolling rollout.
func verifyRollingMigrations(ctx context.Context, db *sql.DB, fsys fs.FS) error {
	files, err := fs.Glob(fsys, "*.sql")
	if err != nil {
		return err
	}
	expected := make(map[string]string, len(files))
	for _, name := range files {
		data, err := fs.ReadFile(fsys, name)
		if err != nil {
			return err
		}
		content := strings.TrimSpace(string(data))
		if content == "" {
			continue
		}
		sum := sha256.Sum256([]byte(content))
		expected[name] = hex.EncodeToString(sum[:])
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, "SELECT filename, checksum FROM schema_migrations")
	if err != nil {
		return fmt.Errorf("read rolling migration state: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var name, applied string
		if err := rows.Scan(&name, &applied); err != nil {
			return err
		}
		want, ok := expected[name]
		// Reviewed historical aliases of the same idempotent scheduled-test
		// migration. Production retained both names after a prior renumbering.
		// They add only_when_abnormal and its partial unique index; require the
		// exact reviewed content checksum, never accept arbitrary extra DDL.
		if !ok && reviewedLegacyMigration(name, applied) {
			continue
		}
		if !ok {
			return fmt.Errorf("rolling schema has an unrecognized migration %s; compatibility review required", name)
		}
		if want != applied && !isMigrationChecksumCompatible(name, applied, want) {
			return fmt.Errorf("rolling migration %s checksum mismatch", name)
		}
		delete(expected, name)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(expected) != 0 {
		return fmt.Errorf("rolling mode refuses %d unapplied migrations; no schema changes were made", len(expected))
	}
	return tx.Commit()
}

func reviewedLegacyMigration(name, checksum string) bool {
	return (name == "190_scheduled_test_only_when_abnormal.sql" ||
		name == "221_scheduled_test_only_when_abnormal.sql") &&
		checksum == "cf40b562a4d3ecbf5cda64b525b21289461940ed22e575910ba32b1c144adeaf"
}
