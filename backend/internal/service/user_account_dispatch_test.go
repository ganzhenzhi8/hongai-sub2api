package service

import (
	"context"
	"encoding/json"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

func TestUserAccountDispatchIsolationAndTimeAdmission(t *testing.T) {
	s, repo := newRoutingPolicyTestService()
	p := defaultAccountDispatchPolicy(9)
	p.GroupID = 24
	p.UserID = 7
	p.Revision = 1
	p.Schedule.Enabled = true
	// Make a one-minute closed interval containing the current local minute.
	local := time.Now().In(time.FixedZone("CST", 8*3600))
	p.Schedule.Start = local.Add(time.Minute).Format("15:04")
	p.Schedule.End = local.Format("15:04")
	raw, err := json.Marshal(p)
	require.NoError(t, err)
	repo.values[accountDispatchStorageKey(p)] = string(raw)
	a := &Account{ID: 9, Platform: PlatformOpenAI, Type: AccountTypeAPIKey}
	ctx := userRouteTestContext(9)
	require.True(t, s.accountDispatchBlockedForRequest(ctx, a, "gpt"))
	require.False(t, s.accountDispatchBlockedForRequest(context.Background(), a, "gpt"))
	other := withUserUpstreamRoute(context.Background(), &UserUpstreamRoute{ID: 5, GroupID: 24, UserID: 8, Enabled: true, AccountIDs: []int64{9}})
	require.False(t, s.accountDispatchBlockedForRequest(other, a, "gpt"))
	otherGroup := withUserUpstreamRoute(context.Background(), &UserUpstreamRoute{ID: 6, GroupID: 25, UserID: 7, Enabled: true, AccountIDs: []int64{9}})
	require.False(t, s.accountDispatchBlockedForRequest(otherGroup, a, "gpt"))
	require.False(t, s.accountDispatchBlockedForRequest(ctx, &Account{ID: 10, Platform: PlatformOpenAI, Type: AccountTypeAPIKey}, "gpt"))
	require.Zero(t, repo.writes)
	global := p
	global.GroupID = 0
	global.UserID = 0
	require.NotEqual(t, accountDispatchStorageKey(p), accountDispatchStorageKey(global))
	require.NoError(t, validateAccountDispatchPolicy(p))
	p.UserID = 0
	require.Error(t, validateAccountDispatchPolicy(p))
}

func TestUserAccountDispatchScopeRejectsUnassignedAndDisabledRecovery(t *testing.T) {
	s, _ := newRoutingPolicyTestService()
	repo := &userRouteTestRepo{rules: []UserUpstreamRoute{{ID: 4, GroupID: 24, UserID: 7, Enabled: true, AccountIDs: []int64{9}}}}
	s.userUpstreamRouting = newUserRouteTestService(repo)
	require.NoError(t, s.validateUserAccountDispatchScope(context.Background(), 9, 24, 7))
	require.Error(t, s.validateUserAccountDispatchScope(context.Background(), 10, 24, 7))
	require.Error(t, s.validateUserAccountDispatchScope(context.Background(), 9, 24, 8))
	p := defaultAccountDispatchPolicy(9)
	p.GroupID = 24
	p.UserID = 7
	require.True(t, s.userAccountDispatchScopeEnabled(context.Background(), p))
	repo.rules[0].Enabled = false
	s.userUpstreamRouting.invalidate(24)
	require.False(t, s.userAccountDispatchScopeEnabled(context.Background(), p))
	// Editing a disabled route is permitted, but cannot start recovery requests.
	require.NoError(t, s.validateUserAccountDispatchScope(context.Background(), 9, 24, 7))
}

type userDispatchRuntimeSpy struct {
	GatewayCache
	observed []AccountDispatchPolicy
	paused   bool
}

func (r *userDispatchRuntimeSpy) DispatchState(_ context.Context, p AccountDispatchPolicy, _ string) (AccountDispatchState, error) {
	phase := "healthy"
	if r.paused && p.UserID == 7 {
		phase = "paused"
	}
	return AccountDispatchState{Phase: phase}, nil
}
func (r *userDispatchRuntimeSpy) ObserveDispatchAttempt(_ context.Context, p AccountDispatchPolicy, _ string, _ bool) error {
	r.observed = append(r.observed, p)
	return nil
}
func (r *userDispatchRuntimeSpy) ObserveDispatchProbe(context.Context, AccountDispatchPolicy, string, bool) error {
	return nil
}
func (r *userDispatchRuntimeSpy) ClaimDispatchProbe(context.Context, AccountDispatchPolicy, string) (bool, error) {
	return true, nil
}
func (r *userDispatchRuntimeSpy) DispatchEvents(context.Context, AccountDispatchPolicy) ([]AccountDispatchEvent, error) {
	return nil, nil
}

func TestUserAccountDispatchHealthOnlyCountsThisUserAndScope(t *testing.T) {
	s, repo := newRoutingPolicyTestService()
	rt := &userDispatchRuntimeSpy{paused: true}
	s.routingGateway = &OpenAIGatewayService{cache: rt}
	a := &Account{ID: 9, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Credentials: map[string]any{"model_mapping": map[string]any{"public": "actual"}}}
	p := defaultAccountDispatchPolicy(9)
	p.GroupID = 24
	p.UserID = 7
	p.Revision = 1
	p.Health.Mode = "active"
	p.Health.Models = []string{"public"}
	raw, _ := json.Marshal(p)
	repo.values[accountDispatchStorageKey(p)] = string(raw)
	ctx := userRouteTestContext(9)
	failure := &UpstreamFailoverError{StatusCode: 503}
	s.observeAccountDispatch(a, "actual", false, failure, ctx)
	require.Len(t, rt.observed, 1)
	require.EqualValues(t, 7, rt.observed[0].UserID)
	require.True(t, s.accountDispatchBlockedForRequest(ctx, a, "public"))
	require.False(t, s.accountDispatchBlockedForRequest(context.Background(), a, "public"))
	require.False(t, s.accountDispatchBlockedForRequest(ctx, a, "unrelated"))
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	s.observeAccountDispatch(a, "actual", false, failure, canceled)
	s.observeAccountDispatch(a, "actual", false, &UpstreamFailoverError{StatusCode: 400}, ctx)
	s.observeAccountDispatch(a, "actual", false, failure, context.Background())
	require.Len(t, rt.observed, 1)
}

func TestUserAccountDispatchSaveCASDoesNotChangeGlobalPolicy(t *testing.T) {
	s, repo := newRoutingPolicyTestService()
	s.userUpstreamRouting = newUserRouteTestService(&userRouteTestRepo{rules: []UserUpstreamRoute{{ID: 4, GroupID: 24, UserID: 7, Enabled: true, AccountIDs: []int64{9}}}})
	rt := &userDispatchRuntimeSpy{}
	s.routingGateway = &OpenAIGatewayService{cache: rt, accountRepo: newUserRouteTestAccounts()}
	global := defaultAccountDispatchPolicy(9)
	global.Revision = 5
	raw, _ := json.Marshal(global)
	repo.values[accountDispatchStorageKey(global)] = string(raw)
	p := defaultAccountDispatchPolicy(9)
	p.GroupID = 24
	p.UserID = 7
	p.Health.Mode = "active"
	p.Health.Models = []string{"gpt"}
	saved, err := s.SaveAccountDispatchPolicy(context.Background(), p)
	require.NoError(t, err)
	require.EqualValues(t, 1, saved.Policy.Revision)
	require.Equal(t, string(raw), repo.values[accountDispatchStorageKey(global)])
	_, err = s.SaveAccountDispatchPolicy(context.Background(), p)
	require.ErrorIs(t, err, ErrGroupRoutingPolicyConflict)
	p.UserID = 8
	_, err = s.SaveAccountDispatchPolicy(context.Background(), p)
	require.Error(t, err)
	require.Equal(t, 1, repo.writes)
}
