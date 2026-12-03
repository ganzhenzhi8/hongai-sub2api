package repository

import (
	"context"
	"testing"
	"testing/fstest"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

func TestRollingMigrationsReadOnlyAndFailClosed(t *testing.T) {
	const name = "001_test.sql"
	const body = "SELECT 1;"
	for _, tc := range []struct {
		name, file, checksum string
		ok                   bool
	}{
		{"matching", name, migrationChecksum(body), true},
		{"unapplied", "", "", false},
		{"changed", name, "wrong", false},
		{"newer_database", "002_unknown.sql", "other", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer db.Close()
			mock.ExpectBegin()
			rows := sqlmock.NewRows([]string{"filename", "checksum"})
			if tc.file != "" {
				rows.AddRow(tc.file, tc.checksum)
			}
			mock.ExpectQuery("SELECT filename, checksum FROM schema_migrations").WillReturnRows(rows)
			if tc.ok {
				mock.ExpectCommit()
			} else {
				mock.ExpectRollback()
			}
			err = verifyRollingMigrations(context.Background(), db, fstest.MapFS{name: &fstest.MapFile{Data: []byte(body)}})
			if tc.ok {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}
			require.NoError(t, mock.ExpectationsWereMet(), "rolling startup must not execute DDL or migration writes")
		})
	}
}

func TestRollingReviewedLegacyMigrationIsExactAndReadOnly(t *testing.T) {
	for _, checksum := range []string{"cf40b562a4d3ecbf5cda64b525b21289461940ed22e575910ba32b1c144adeaf", "wrong"} {
		db, mock, err := sqlmock.New()
		require.NoError(t, err)
		mock.ExpectBegin()
		mock.ExpectQuery("SELECT filename, checksum FROM schema_migrations").WillReturnRows(
			sqlmock.NewRows([]string{"filename", "checksum"}).
				AddRow("001_test.sql", migrationChecksum("SELECT 1;")).
				AddRow("190_scheduled_test_only_when_abnormal.sql", checksum).
				AddRow("221_scheduled_test_only_when_abnormal.sql", checksum))
		if checksum == "wrong" {
			mock.ExpectRollback()
		} else {
			mock.ExpectCommit()
		}
		err = verifyRollingMigrations(context.Background(), db, fstest.MapFS{"001_test.sql": &fstest.MapFile{Data: []byte("SELECT 1;")}})
		if checksum == "wrong" {
			require.Error(t, err)
		} else {
			require.NoError(t, err)
		}
		require.NoError(t, mock.ExpectationsWereMet(), "must not execute DDL or change migration records")
		db.Close()
	}
}
