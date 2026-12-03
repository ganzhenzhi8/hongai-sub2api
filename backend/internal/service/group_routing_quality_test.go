package service

import (
	"context"
	"errors"
	"fmt"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
	"sync"
	"testing"
	"time"
)

func TestGroupRoutingQualityWindowModelIsolationAndBound(t *testing.T) {
	q := &groupRoutingQualityStore{}
	now := time.Now()
	ms := 200
	q.report(1, " Model-A ", true, &ms, now)
	q.report(1, "model-b", false, nil, now)
	a := q.snapshot(1, "model-a", now)
	require.Equal(t, 1, a.Samples)
	require.Zero(t, a.FailureRate)
	require.Equal(t, 200.0, a.MeanTTFT)
	require.Equal(t, 1.0, q.snapshot(1, "model-b", now).FailureRate)
	require.Zero(t, q.snapshot(2, "model-a", now).Samples)
	require.Zero(t, q.snapshot(1, "model-a", now.Add(121*time.Second)).Samples)
	for i := int64(2); i < 4105; i++ {
		q.report(i, "model-a", true, nil, now.Add(time.Duration(i)*time.Nanosecond))
	}
	require.Len(t, q.entries, 4096)
}
func TestGroupRoutingQualityExcludesRequestErrors(t *testing.T) {
	for _, e := range []error{nil, context.Canceled, fmt.Errorf("wrapped: %w", context.DeadlineExceeded), errors.New("unclassified"), &UpstreamFailoverError{StatusCode: 400}, &UpstreamFailoverError{StatusCode: 503, Scope: GatewayFailureScopeRequest}, &UpstreamFailoverError{StatusCode: 502, RequestScopedTransient: true}} {
		require.False(t, shouldRecordGroupRoutingFailure(e))
	}
	for _, code := range []int{429, 500, 502, 503, 524} {
		require.True(t, shouldRecordGroupRoutingFailure(fmt.Errorf("wrapped: %w", &UpstreamFailoverError{StatusCode: code})))
	}
}
func routingTestPlan() openAIAccountLoadPlan {
	a := openAIAccountCandidateScore{account: &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey}, loadInfo: &AccountLoadInfo{}}
	b := openAIAccountCandidateScore{account: &Account{ID: 2, Platform: PlatformOpenAI, Type: AccountTypeAPIKey}, loadInfo: &AccountLoadInfo{}}
	return openAIAccountLoadPlan{candidates: []openAIAccountCandidateScore{a, b}, selectionOrder: []openAIAccountCandidateScore{b, a}, topK: 2}
}
func TestGroupRoutingQualityStrategiesAndObservation(t *testing.T) {
	s := &defaultOpenAIAccountScheduler{service: &OpenAIGatewayService{}, stats: &openAIAccountRuntimeStats{}}
	now := time.Now()
	slow, fast := 20000, 1000
	for i := 0; i < 100; i++ {
		s.stats.routingQuality.report(1, "model-a", true, &slow, now)
		s.stats.routingQuality.report(2, "model-a", i%5 != 0, &fast, now)
	}
	p := routingTestPlan()
	req := OpenAIAccountScheduleRequest{RequestedModel: "model-a", routingPolicy: &GroupRoutingPolicy{GroupID: 24, Mode: "active", Strategy: "reliability"}}
	s.applyGroupRoutingOrder(req, &p)
	require.EqualValues(t, 1, p.selectionOrder[0].account.ID)
	req.routingPolicy = &GroupRoutingPolicy{GroupID: 50, Mode: "active", Strategy: "latency"}
	p = routingTestPlan()
	s.applyGroupRoutingOrder(req, &p)
	require.EqualValues(t, 2, p.selectionOrder[0].account.ID)
	req.routingPolicy = &GroupRoutingPolicy{GroupID: 24, Mode: "observe", Strategy: "reliability"}
	p = routingTestPlan()
	s.applyGroupRoutingOrder(req, &p)
	require.EqualValues(t, 2, p.selectionOrder[0].account.ID)
	req.routingPolicy = nil
	p = routingTestPlan()
	s.applyGroupRoutingOrder(req, &p)
	require.EqualValues(t, 2, p.selectionOrder[0].account.ID)
}
func TestGroupRoutingQualityDegradesStickyWithoutExpandingPool(t *testing.T) {
	s := &defaultOpenAIAccountScheduler{service: &OpenAIGatewayService{}, stats: &openAIAccountRuntimeStats{}}
	for i := 0; i < 3; i++ {
		s.stats.routingQuality.report(1, "model-a", false, nil, time.Now())
	}
	req := OpenAIAccountScheduleRequest{RequestedModel: "model-a", StickyAccountID: 1, routingPolicy: &GroupRoutingPolicy{Mode: "active", Strategy: "latency"}}
	p := routingTestPlan()
	s.applyGroupRoutingOrder(req, &p)
	require.EqualValues(t, 2, p.selectionOrder[0].account.ID)
	// A restricted pool stays restricted, and an only upstream remains available.
	p.candidates = p.candidates[:1]
	s.applyGroupRoutingOrder(req, &p)
	require.Len(t, p.selectionOrder, 1)
	require.EqualValues(t, 1, p.selectionOrder[0].account.ID)
	// Another model has no inherited error evidence.
	require.Zero(t, s.stats.routingQuality.snapshot(1, "model-b", time.Now()).Samples)
}
func TestGroupRoutingQualityScopeAndHardBindings(t *testing.T) {
	settings, _ := newRoutingPolicyTestService()
	_, err := settings.SaveGroupRoutingPolicy(context.Background(), GroupRoutingPolicy{GroupID: 24, Mode: "active", Strategy: "latency"})
	require.NoError(t, err)
	gateway := &OpenAIGatewayService{rateLimitService: &RateLimitService{settingService: settings}}
	id := int64(24)
	req := OpenAIAccountScheduleRequest{GroupID: &id, Platform: PlatformOpenAI, RequiredCapability: OpenAIEndpointCapabilityResponses}
	p, err := gateway.groupRoutingPolicyForRequest(context.Background(), req)
	require.NoError(t, err)
	require.NotNil(t, p)
	cases := []OpenAIAccountScheduleRequest{req, req, req, req, req}
	cases[0].RequiredImageCapability = "image"
	cases[1].RequiredCapability = OpenAIEndpointCapabilityGrokMediaGeneration
	cases[2].GuardianParentAccountID = 7
	cases[3].DisableStickyEscape = true
	cases[4].Platform = PlatformAnthropic
	for _, r := range cases {
		p, err = gateway.groupRoutingPolicyForRequest(context.Background(), r)
		require.NoError(t, err)
		require.Nil(t, p)
	}
}
func TestGroupRoutingQualityConcurrentReports(t *testing.T) {
	q := &groupRoutingQualityStore{}
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				q.report(1, "a", true, nil, time.Now())
				q.snapshot(1, "a", time.Now())
			}
		}()
	}
	wg.Wait()
	require.Equal(t, 2000, q.snapshot(1, "a", time.Now()).Samples)
}

func TestGroupRoutingQualitySelectModesAndImmutableContinuation(t *testing.T) {
	for _, tc := range []struct {
		mode         string
		continuation bool
		want         int64
	}{
		{"original", false, 1}, {"observe", false, 1}, {"active", false, 2}, {"active", true, 1},
	} {
		t.Run(fmt.Sprintf("%s/continuation=%t", tc.mode, tc.continuation), func(t *testing.T) {
			resetOpenAIAdvancedSchedulerSettingCacheForTest()
			defer resetOpenAIAdvancedSchedulerSettingCacheForTest()
			settings, _ := newRoutingPolicyTestService()
			_, err := settings.SaveGroupRoutingPolicy(context.Background(), GroupRoutingPolicy{GroupID: 24, Mode: tc.mode, Strategy: "reliability"})
			require.NoError(t, err)
			g := int64(24)
			accounts := []Account{}
			for _, id := range []int64{1, 2} {
				accounts = append(accounts, Account{ID: id, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, Concurrency: 10, GroupIDs: []int64{g}})
			}
			gateway := &OpenAIGatewayService{accountRepo: schedulerGroupAwareOpenAIAccountRepo{schedulerTestOpenAIAccountRepo{accounts: accounts}}, cache: &schedulerTestGatewayCache{}, cfg: &config.Config{}, rateLimitService: &RateLimitService{settingService: settings}, concurrencyService: NewConcurrencyService(schedulerTestConcurrencyCache{acquireResults: map[int64]bool{1: true, 2: true}})}
			stats := &openAIAccountRuntimeStats{}
			for i := 0; i < 3; i++ {
				stats.routingQuality.report(1, "gpt-4o", false, nil, time.Now())
			}
			scheduler := newDefaultOpenAIAccountScheduler(gateway, stats)
			req := OpenAIAccountScheduleRequest{GroupID: &g, Platform: PlatformOpenAI, SessionHash: "test-session", StickyAccountID: 1, RequestedModel: "gpt-4o"}
			if tc.continuation {
				req.PreviousResponseID = "resp_immutable"
				require.NoError(t, gateway.getOpenAIWSStateStore().BindResponseAccount(context.Background(), g, req.PreviousResponseID, 1, time.Hour))
			}
			selection, _, err := scheduler.Select(context.Background(), req)
			require.NoError(t, err)
			require.NotNil(t, selection)
			require.Equal(t, tc.want, selection.Account.ID)
			if selection.ReleaseFunc != nil {
				selection.ReleaseFunc()
			}
		})
	}
}

func TestGroupRoutingQualityActiveRespectsDedicatedPool(t *testing.T) {
	resetOpenAIAdvancedSchedulerSettingCacheForTest()
	defer resetOpenAIAdvancedSchedulerSettingCacheForTest()
	settings, _ := newRoutingPolicyTestService()
	_, err := settings.SaveGroupRoutingPolicy(context.Background(), GroupRoutingPolicy{GroupID: 24, Mode: "active", Strategy: "latency"})
	require.NoError(t, err)
	gateway := &OpenAIGatewayService{accountRepo: newUserRouteTestAccounts(), cache: &schedulerTestGatewayCache{}, cfg: &config.Config{}, rateLimitService: &RateLimitService{settingService: settings}, concurrencyService: NewConcurrencyService(schedulerTestConcurrencyCache{acquireResults: map[int64]bool{1: true, 9: true, 10: true}})}
	stats := &openAIAccountRuntimeStats{}
	for i := 0; i < 3; i++ {
		stats.routingQuality.report(9, "gpt-4o", false, nil, time.Now())
	}
	g := int64(24)
	req := OpenAIAccountScheduleRequest{GroupID: &g, Platform: PlatformOpenAI, RequestedModel: "gpt-4o"}
	selection, _, err := newDefaultOpenAIAccountScheduler(gateway, stats).Select(userRouteTestContext(9), req)
	require.NoError(t, err)
	require.NotNil(t, selection)
	require.EqualValues(t, 9, selection.Account.ID)
	if selection.ReleaseFunc != nil {
		selection.ReleaseFunc()
	}
}
