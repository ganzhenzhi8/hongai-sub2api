package repository

import (
	"context"
	"encoding/json"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

func TestAccountDispatchDistributedTransitions(t *testing.T) {
	for _, mode := range []string{"observe", "active"} {
		t.Run(mode, func(t *testing.T) {
			server := miniredis.RunT(t)
			client := redis.NewClient(&redis.Options{Addr: server.Addr()})
			defer client.Close()
			cache := &gatewayCache{rdb: client}
			other := &gatewayCache{rdb: client}
			ctx := context.Background()
			p := service.AccountDispatchPolicy{AccountID: 7, Revision: 1, Health: service.AccountDispatchHealth{Mode: mode, Models: []string{"gpt"}, WindowMinutes: 5, MinSamples: 10, MinSuccessRate: 85, BadSeconds: 30, CooldownSeconds: 60, RecoveryProbes: 2}}
			key, events := dispatchKeys(p, "gpt")
			raw, err := json.Marshal(p.Health)
			require.NoError(t, err)
			now := time.Now().Unix()
			record := func(at int64, kind string, good bool) {
				v := "0"
				if good {
					v = "1"
				}
				require.NoError(t, client.Eval(ctx, dispatchObserveLua, []string{key, events}, at, string(raw), "gpt", kind, v).Err())
			}
			for i := 0; i < 9; i++ {
				record(now, "real", false)
			}
			state, err := cache.DispatchState(ctx, p, "gpt")
			require.NoError(t, err)
			require.Equal(t, "warming", state.Phase)
			record(now+16, "real", false)
			state, err = other.DispatchState(ctx, p, "gpt")
			require.NoError(t, err)
			require.Equal(t, "warning", state.Phase)
			record(now+47, "real", false)
			state, err = cache.DispatchState(ctx, p, "gpt")
			require.NoError(t, err)
			if mode == "observe" {
				require.Equal(t, "would_pause", state.Phase)
				return
			}
			require.Equal(t, "paused", state.Phase)
			// Late completion from an already admitted request cannot reopen the account.
			record(now+63, "real", true)
			state, _ = cache.DispatchState(ctx, p, "gpt")
			require.Equal(t, "paused", state.Phase)
			won, err := cache.ClaimDispatchProbe(ctx, p, "gpt")
			require.NoError(t, err)
			require.True(t, won)
			won, err = other.ClaimDispatchProbe(ctx, p, "gpt")
			require.NoError(t, err)
			require.False(t, won)
			record(now+110, "probe", true)
			state, _ = cache.DispatchState(ctx, p, "gpt")
			require.Equal(t, "recovering", state.Phase)
			require.EqualValues(t, 12, state.Samples)
			record(now+171, "probe", false)
			state, _ = cache.DispatchState(ctx, p, "gpt")
			require.Equal(t, "paused", state.Phase)
			require.Zero(t, state.ProbeSuccesses)
			record(now+240, "probe", true)
			record(now+301, "probe", true)
			state, _ = cache.DispatchState(ctx, p, "gpt")
			require.Equal(t, "healthy", state.Phase)
			require.Zero(t, state.Samples)
			history, err := cache.DispatchEvents(ctx, p)
			require.NoError(t, err)
			require.GreaterOrEqual(t, len(history), 5)
			changed := p
			changed.Revision++
			fresh, _ := cache.DispatchState(ctx, changed, "gpt")
			require.Equal(t, "warming", fresh.Phase)
			require.Greater(t, server.TTL(key), time.Duration(0))
		})
	}
}

func TestAccountDispatchUserScopedCountersAndClaims(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	defer client.Close()
	cache := &gatewayCache{rdb: client}
	ctx := context.Background()
	p := service.AccountDispatchPolicy{AccountID: 7, GroupID: 24, UserID: 8, Revision: 1, Health: service.AccountDispatchHealth{Mode: "active", WindowMinutes: 5, MinSamples: 10, MinSuccessRate: 85, BadSeconds: 30, CooldownSeconds: 60, RecoveryProbes: 2}}
	global := p
	global.GroupID = 0
	global.UserID = 0
	other := p
	other.UserID++
	k, e := dispatchKeys(p, "gpt")
	gk, ge := dispatchKeys(global, "gpt")
	ok, oe := dispatchKeys(other, "gpt")
	require.NotEqual(t, k, gk)
	require.NotEqual(t, e, ge)
	require.NotEqual(t, k, ok)
	require.NotEqual(t, e, oe)
	raw, _ := json.Marshal(p.Health)
	now := time.Now().Unix()
	for i := 0; i < 13; i++ {
		require.NoError(t, client.Eval(ctx, dispatchObserveLua, []string{k, e}, now+int64(i*16), string(raw), "gpt", "real", "0").Err())
	}
	state, err := cache.DispatchState(ctx, p, "gpt")
	require.NoError(t, err)
	require.Equal(t, "paused", state.Phase)
	for _, q := range []service.AccountDispatchPolicy{global, other} {
		st, err := cache.DispatchState(ctx, q, "gpt")
		require.NoError(t, err)
		require.Equal(t, "warming", st.Phase)
		history, err := cache.DispatchEvents(ctx, q)
		require.NoError(t, err)
		require.Empty(t, history)
	}
	won, err := cache.ClaimDispatchProbe(ctx, p, "gpt")
	require.NoError(t, err)
	require.True(t, won)
	won, err = cache.ClaimDispatchProbe(ctx, other, "gpt")
	require.NoError(t, err)
	require.True(t, won)
}

func TestAccountDispatchRealTrafficRecovery(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	defer client.Close()
	cache := &gatewayCache{rdb: client}
	ctx := context.Background()
	p := service.AccountDispatchPolicy{AccountID: 11, Revision: 1, Health: service.AccountDispatchHealth{
		Mode: "active", Models: []string{"gpt"}, WindowMinutes: 1, MinSamples: 10,
		MinSuccessRate: 85, RecoverMinSuccessRate: 90, BadSeconds: 30, CooldownSeconds: 60, RecoveryProbes: 2,
	}}
	key, events := dispatchKeys(p, "gpt")
	raw, err := json.Marshal(p.Health)
	require.NoError(t, err)
	now := time.Now().Unix()
	// Align to start of a minute so later advances cleanly leave the failure window.
	now = now - (now % 60)
	record := func(at int64, kind string, good bool) {
		v := "0"
		if good {
			v = "1"
		}
		require.NoError(t, client.Eval(ctx, dispatchObserveLua, []string{key, events}, at, string(raw), "gpt", kind, v).Err())
	}
	for i := 0; i < 10; i++ {
		record(now, "real", false)
	}
	record(now+16, "real", false)
	record(now+47, "real", false)
	state, err := cache.DispatchState(ctx, p, "gpt")
	require.NoError(t, err)
	require.Equal(t, "paused", state.Phase)

	// Next minute: only successful real traffic in the 1-minute window.
	base := now + 60
	for i := 0; i < 12; i++ {
		record(base, "real", true)
	}
	record(base+16, "real", true)
	state, _ = cache.DispatchState(ctx, p, "gpt")
	require.Equal(t, "recovering", state.Phase)
	require.Contains(t, state.Reason, "真实")
	record(base+32, "real", true)
	state, _ = cache.DispatchState(ctx, p, "gpt")
	require.Equal(t, "healthy", state.Phase)
	require.Zero(t, state.Samples)
}
