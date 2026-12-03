package repository

import (
	"context"
	"database/sql"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/Wei-Shaw/sub2api/ent"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
	"testing"
)

func TestGroupRoutingPolicyRepositoryCAS(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(`CREATE TABLE settings (id INTEGER PRIMARY KEY AUTOINCREMENT, key TEXT UNIQUE NOT NULL, value TEXT NOT NULL, updated_at DATETIME NOT NULL)`)
	require.NoError(t, err)
	client := ent.NewClient(ent.Driver(entsql.OpenDB(dialect.SQLite, db)))
	r := NewSettingRepository(client).(*settingRepository)
	ctx := context.Background()
	ok, err := r.CompareAndSwapGroupRoutingPolicy(ctx, "p", "", "revision1")
	require.NoError(t, err)
	require.True(t, ok)
	ok, err = r.CompareAndSwapGroupRoutingPolicy(ctx, "p", "", "duplicate")
	require.NoError(t, err)
	require.False(t, ok)
	ok, err = r.CompareAndSwapGroupRoutingPolicy(ctx, "p", "stale", "overwrite")
	require.NoError(t, err)
	require.False(t, ok)
	ok, err = r.CompareAndSwapGroupRoutingPolicy(ctx, "p", "revision1", "revision2")
	require.NoError(t, err)
	require.True(t, ok)
	v, err := r.GetValue(ctx, "p")
	require.NoError(t, err)
	require.Equal(t, "revision2", v)
}
