package repository

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/rolling"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func enableRollingOverlapForTest(t *testing.T) {
	t.Helper()
	for k, v := range map[string]string{
		"HONGAI_ROLLING_MODE": "1", "HONGAI_ROLLING_INSTANCE": "green",
		"HONGAI_ROLLING_ACTIVATION_FILE": "/tmp/rolling-repo-unused-activate",
		"HONGAI_ROLLING_CONTROL_SOCKET":  "/tmp/rolling-repo-unused-status",
		"HONGAI_ROLLING_MAX_OPEN":        "20", "HONGAI_ROLLING_PEER_MAX_OPEN": "150",
		"HONGAI_ROLLING_OTHER_CONNECTIONS": "20",
	} {
		t.Setenv(k, v)
	}
	require.NoError(t, rolling.Configure())
	t.Cleanup(func() { t.Setenv("HONGAI_ROLLING_MODE", "0"); require.NoError(t, rolling.Configure()) })
}

func TestRollingStartupPreservesOtherInstanceSlotsAndWaitCounts(t *testing.T) {
	enableRollingOverlapForTest(t)
	srv := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: srv.Addr()})
	t.Cleanup(func() { rdb.Close() })
	cache := NewConcurrencyCache(rdb, 15, 900)
	ctx := context.Background()
	ok, err := cache.AcquireAccountSlot(ctx, 10, 1, "blue-account")
	require.NoError(t, err)
	require.True(t, ok)
	ok, err = cache.AcquireUserSlot(ctx, 20, 1, "blue-user")
	require.NoError(t, err)
	require.True(t, ok)
	ok, err = cache.IncrementAccountWaitCount(ctx, 10, 10)
	require.NoError(t, err)
	require.True(t, ok)
	ok, err = cache.IncrementWaitCount(ctx, 20, 10)
	require.NoError(t, err)
	require.True(t, ok)
	before := srv.Dump()
	require.NoError(t, cache.CleanupStaleProcessSlots(ctx, "green-"))
	require.Equal(t, before, srv.Dump(), "candidate startup must not mutate shared concurrency state")
	ok, err = cache.AcquireAccountSlot(ctx, 10, 1, "green-account")
	require.NoError(t, err)
	require.False(t, ok, "live predecessor must still count against limits")
	require.NoError(t, cache.ReleaseAccountSlot(ctx, 10, "blue-account"))
	ok, err = cache.AcquireAccountSlot(ctx, 10, 1, "green-account")
	require.NoError(t, err)
	require.True(t, ok)
}

func TestRollingPoolActuallyUsesOverlapCap(t *testing.T) {
	enableRollingOverlapForTest(t)
	cfg := &config.Config{Database: config.DatabaseConfig{MaxOpenConns: 150, MaxIdleConns: 30}}
	settings := clampDBPoolSettings(cfg)
	require.Equal(t, 20, settings.MaxOpenConns)
	require.Equal(t, 20, settings.MaxIdleConns)
	require.Equal(t, 150, cfg.Database.MaxOpenConns, "persistent configuration must stay unchanged")
}
