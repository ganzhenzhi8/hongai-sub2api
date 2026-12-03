package service

import (
	"context"
	"errors"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
	"sync"
	"testing"
	"time"
)

type routingPolicyTestRepo struct {
	SettingRepository
	mu                sync.Mutex
	values            map[string]string
	readErr, errorCAS error
	rejectCAS         bool
	writes            int
}

func (r *routingPolicyTestRepo) GetValue(_ context.Context, k string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.readErr != nil {
		return "", r.readErr
	}
	v, ok := r.values[k]
	if !ok {
		return "", ErrSettingNotFound
	}
	return v, nil
}
func (r *routingPolicyTestRepo) GetMultiple(_ context.Context, keys []string) (map[string]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.readErr != nil {
		return nil, r.readErr
	}
	result := map[string]string{}
	for _, k := range keys {
		if v, ok := r.values[k]; ok {
			result[k] = v
		}
	}
	return result, nil
}
func (r *routingPolicyTestRepo) CompareAndSwapGroupRoutingPolicy(_ context.Context, k, old, next string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.errorCAS != nil {
		return false, r.errorCAS
	}
	if r.rejectCAS || r.values[k] != old {
		return false, nil
	}
	r.values[k] = next
	r.writes++
	return true, nil
}

type routingPolicyTestGroups struct{ platform string }

func (g routingPolicyTestGroups) GetByID(_ context.Context, id int64) (*Group, error) {
	return &Group{ID: id, Platform: g.platform}, nil
}
func newRoutingPolicyTestService() (*SettingService, *routingPolicyTestRepo) {
	r := &routingPolicyTestRepo{values: map[string]string{openAIAdvancedSchedulerSettingKey: "true"}}
	s := NewSettingService(r, &config.Config{})
	s.SetDefaultSubscriptionGroupReader(routingPolicyTestGroups{PlatformOpenAI})
	return s, r
}
func TestGroupRoutingPolicyDefaultIsolationAndRevision(t *testing.T) {
	s, r := newRoutingPolicyTestService()
	ctx := context.Background()
	v, err := s.GetGroupRoutingPolicy(ctx, 24)
	require.NoError(t, err)
	require.Equal(t, "original", v.Mode)
	require.Zero(t, r.writes)
	p := GroupRoutingPolicy{GroupID: 24, Mode: "observe", Strategy: "latency"}
	saved, err := s.SaveGroupRoutingPolicy(ctx, p)
	require.NoError(t, err)
	require.EqualValues(t, 1, saved.Revision)
	_, err = s.SaveGroupRoutingPolicy(ctx, p)
	require.ErrorIs(t, err, ErrGroupRoutingPolicyConflict)
	other, err := s.GetGroupRoutingPolicy(ctx, 50)
	require.NoError(t, err)
	require.Equal(t, "original", other.Mode)
	runtime, err := s.runtimeGroupRoutingPolicy(ctx, 24)
	require.NoError(t, err)
	require.Equal(t, "observe", runtime.Mode)
	require.Len(t, r.values, 2)
	require.Equal(t, "true", r.values[openAIAdvancedSchedulerSettingKey])
}
func TestGroupRoutingPolicyRejectInvalidAndSchedulerOff(t *testing.T) {
	for _, p := range []GroupRoutingPolicy{
		{GroupID: 0, Mode: "original", Strategy: "reliability"},
		{GroupID: 1, Mode: "bogus", Strategy: "reliability"},
		{GroupID: 1, Mode: "active", Strategy: "bogus"},
		{GroupID: 1, Mode: "active", Strategy: "latency", Revision: -1},
	} {
		s, r := newRoutingPolicyTestService()
		_, err := s.SaveGroupRoutingPolicy(context.Background(), p)
		require.Error(t, err)
		require.Zero(t, r.writes)
	}
	s, r := newRoutingPolicyTestService()
	r.values[openAIAdvancedSchedulerSettingKey] = "false"
	p := GroupRoutingPolicy{GroupID: 1, Mode: "active", Strategy: "latency"}
	_, err := s.SaveGroupRoutingPolicy(context.Background(), p)
	require.Error(t, err)
	require.Zero(t, r.writes)
	p.Mode = "original"
	_, err = s.SaveGroupRoutingPolicy(context.Background(), p)
	require.NoError(t, err)
	s.SetDefaultSubscriptionGroupReader(routingPolicyTestGroups{PlatformAnthropic})
	_, err = s.SaveGroupRoutingPolicy(context.Background(), p)
	require.Error(t, err)
}
func TestGroupRoutingPolicyCASFailureAndCacheOrdering(t *testing.T) {
	s, r := newRoutingPolicyTestService()
	r.rejectCAS = true
	_, err := s.SaveGroupRoutingPolicy(context.Background(), GroupRoutingPolicy{GroupID: 24, Mode: "active", Strategy: "latency"})
	require.ErrorIs(t, err, ErrGroupRoutingPolicyConflict)
	_, ok := s.groupRoutingPolicyCache.Load(int64(24))
	require.False(t, ok)
	latest := GroupRoutingPolicy{GroupID: 24, Mode: "active", Strategy: "latency", Revision: 8}
	s.cacheGroupRoutingPolicy(latest, time.Minute)
	require.Equal(t, latest, s.cacheGroupRoutingPolicy(defaultGroupRoutingPolicy(24), time.Minute))
}
func TestGroupRoutingPolicyReadFailurePreservesAvailability(t *testing.T) {
	s, r := newRoutingPolicyTestService()
	r.readErr = errors.New("database busy")
	_, err := s.GetGroupRoutingPolicy(context.Background(), 24)
	require.Error(t, err)
	p, err := s.runtimeGroupRoutingPolicy(context.Background(), 24)
	require.NoError(t, err)
	require.Equal(t, "original", p.Mode)
	active := GroupRoutingPolicy{GroupID: 50, Mode: "active", Strategy: "latency", Revision: 3}
	s.cacheGroupRoutingPolicy(active, -time.Second)
	p, err = s.runtimeGroupRoutingPolicy(context.Background(), 50)
	require.NoError(t, err)
	require.Equal(t, active, p)
}
func TestGroupRoutingPolicyConcurrentSaves(t *testing.T) {
	s, r := newRoutingPolicyTestService()
	var wg sync.WaitGroup
	var wins int
	var mu sync.Mutex
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.SaveGroupRoutingPolicy(context.Background(), GroupRoutingPolicy{GroupID: 24, Mode: "observe", Strategy: "latency"})
			if err == nil {
				mu.Lock()
				wins++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	require.Equal(t, 1, wins)
	require.Equal(t, 1, r.writes)
}
