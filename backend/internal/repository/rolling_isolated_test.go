package repository

import (
	"context"
	"database/sql"
	"io/fs"
	"os"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

// Fixed private-network aliases and database name deliberately prevent passing
// production connection strings to this destructive, opt-in fixture.
func TestRollingIsolatedDatabaseRedisAndSettlement(t *testing.T) {
	if os.Getenv("HONGAI_ROLLING_ISOLATED_TEST") != "1" {
		t.Skip("requires the dedicated, unpublished Docker test network")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	db, err := sql.Open("postgres", "host=testpostgres port=5432 user=smooth_test password=isolated-fixture-only dbname=hongai_smooth_test sslmode=disable connect_timeout=3")
	require.NoError(t, err)
	defer db.Close()
	db.SetMaxOpenConns(6)
	var database, user string
	require.NoError(t, db.QueryRowContext(ctx, "SELECT current_database(), current_user").Scan(&database, &user))
	require.Equal(t, "hongai_smooth_test", database)
	require.Equal(t, "smooth_test", user)
	var tables int
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM information_schema.tables WHERE table_schema='public'").Scan(&tables))
	require.Zero(t, tables, "fixture must be a fresh, isolated database")
	require.NoError(t, applyMigrationsFS(ctx, db, migrations.FS))
	t.Run("public cache excludes whole dedicated account without altering usage", func(t *testing.T) {
		testRollingIsolatedPublicCache(t, ctx, db)
	})

	t.Run("migration verification leaves schema history intact", func(t *testing.T) {
		snapshot := func() string {
			var value string
			require.NoError(t, db.QueryRowContext(ctx, "SELECT md5(string_agg(filename || ':' || checksum, ',' ORDER BY filename)) FROM schema_migrations").Scan(&value))
			return value
		}
		before := snapshot()
		require.NoError(t, verifyRollingMigrations(ctx, db, migrations.FS))
		require.Equal(t, before, snapshot())
		files := fstest.MapFS{}
		names, err := fs.Glob(migrations.FS, "*.sql")
		require.NoError(t, err)
		for _, name := range names {
			body, err := fs.ReadFile(migrations.FS, name)
			require.NoError(t, err)
			files[name] = &fstest.MapFile{Data: body}
		}
		files["9999_unreviewed.sql"] = &fstest.MapFile{Data: []byte("CREATE TABLE must_not_exist (id int);")}
		require.ErrorContains(t, verifyRollingMigrations(ctx, db, files), "unapplied")
		require.Equal(t, before, snapshot())
		var exists bool
		require.NoError(t, db.QueryRowContext(ctx, "SELECT to_regclass('public.must_not_exist') IS NOT NULL").Scan(&exists))
		require.False(t, exists)
	})

	t.Run("two usage queues drain and bill a shared request exactly once", func(t *testing.T) {
		var uid, kid int64
		require.NoError(t, db.QueryRowContext(ctx, "INSERT INTO users(email,password_hash,balance) VALUES('rolling@example.invalid','fixture',100) RETURNING id").Scan(&uid))
		require.NoError(t, db.QueryRowContext(ctx, "INSERT INTO api_keys(user_id,key,name,quota) VALUES($1,'sk-isolated-fixture','fixture',100) RETURNING id", uid).Scan(&kid))
		lock, err := db.BeginTx(ctx, nil)
		require.NoError(t, err)
		defer lock.Rollback()
		_, err = lock.ExecContext(ctx, "SELECT id FROM users WHERE id=$1 FOR UPDATE", uid)
		require.NoError(t, err)
		repo := NewUsageBillingRepository(nil, db)
		results := make(chan *service.UsageBillingApplyResult, 2)
		errors := make(chan error, 2)
		started := make(chan struct{}, 2)
		stopped := make(chan struct{}, 2)
		for i := 0; i < 2; i++ {
			pool := service.NewUsageRecordWorkerPoolWithOptions(service.UsageRecordWorkerPoolOptions{WorkerCount: 1, QueueSize: 8, TaskTimeout: 10 * time.Second})
			defer pool.Stop()
			require.False(t, pool.Submit(func(taskCtx context.Context) {
				started <- struct{}{}
				result, err := repo.Apply(taskCtx, &service.UsageBillingCommand{RequestID: "rolling-shared-request", APIKeyID: kid, UserID: uid, BalanceCost: 1.25, APIKeyQuotaCost: 1.25, APIKeyRateLimitCost: 1.25})
				results <- result
				errors <- err
			}).Dropped())
			go func() { pool.Stop(); stopped <- struct{}{} }()
		}
		for i := 0; i < 2; i++ {
			select {
			case <-started:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
		select {
		case <-stopped:
			t.Fatal("queue stopped before database settlement")
		case <-time.After(30 * time.Millisecond):
		}
		require.NoError(t, lock.Rollback())
		applied := 0
		for i := 0; i < 2; i++ {
			select {
			case <-stopped:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			require.NoError(t, <-errors)
			result := <-results
			require.NotNil(t, result)
			if result.Applied {
				applied++
			}
		}
		require.Equal(t, 1, applied)
		var balance, quota, rate float64
		require.NoError(t, db.QueryRowContext(ctx, "SELECT balance FROM users WHERE id=$1", uid).Scan(&balance))
		require.NoError(t, db.QueryRowContext(ctx, "SELECT quota_used,usage_5h FROM api_keys WHERE id=$1", kid).Scan(&quota, &rate))
		require.InDelta(t, 98.75, balance, 0.000001)
		require.InDelta(t, 1.25, quota, 0.000001)
		require.InDelta(t, 1.25, rate, 0.000001)
		var count int
		require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM usage_billing_dedup WHERE request_id='rolling-shared-request'").Scan(&count))
		require.Equal(t, 1, count)
	})

	t.Run("real Redis retains predecessor concurrency", func(t *testing.T) {
		enableRollingOverlapForTest(t)
		old := redis.NewClient(&redis.Options{Addr: "testredis:6379"})
		next := redis.NewClient(&redis.Options{Addr: "testredis:6379"})
		defer old.Close()
		defer next.Close()
		oldCache, nextCache := NewConcurrencyCache(old, 15, 900), NewConcurrencyCache(next, 15, 900)
		ok, err := oldCache.AcquireAccountSlot(ctx, 10, 1, "blue-slot")
		require.NoError(t, err)
		require.True(t, ok)
		ok, err = oldCache.IncrementWaitCount(ctx, 20, 10)
		require.NoError(t, err)
		require.True(t, ok)
		keys, err := old.Keys(ctx, "*").Result()
		require.NoError(t, err)
		before := map[string]string{}
		for _, key := range keys {
			data, err := old.Dump(ctx, key).Result()
			require.NoError(t, err)
			before[key] = data
		}
		require.NoError(t, nextCache.CleanupStaleProcessSlots(ctx, "green-"))
		for key, want := range before {
			data, err := next.Dump(ctx, key).Result()
			require.NoError(t, err)
			require.Equal(t, want, data)
		}
		ok, err = nextCache.AcquireAccountSlot(ctx, 10, 1, "green-slot")
		require.NoError(t, err)
		require.False(t, ok)
		require.NoError(t, oldCache.ReleaseAccountSlot(ctx, 10, "blue-slot"))
		ok, err = nextCache.AcquireAccountSlot(ctx, 10, 1, "green-slot")
		require.NoError(t, err)
		require.True(t, ok)
	})
}
