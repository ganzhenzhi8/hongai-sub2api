package service

import (
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

func TestAccountDispatchTimeWindows(t *testing.T) {
	p := defaultAccountDispatchPolicy(10)
	p.Schedule.Enabled = true
	for _, tc := range []struct {
		clock   string
		allowed bool
	}{
		{"2026-10-22T07:59:59+08:00", false}, {"2026-10-22T08:00:00+08:00", true},
		{"2026-10-22T23:59:00+08:00", true}, {"2026-10-23T01:59:59+08:00", true}, {"2026-10-23T02:00:00+08:00", false},
	} {
		now, err := time.Parse(time.RFC3339, tc.clock)
		require.NoError(t, err)
		require.Equal(t, tc.allowed, p.AllowsTime(now), tc.clock)
	}
	p.Schedule.Start = "09:00"
	p.Schedule.End = "17:00"
	require.True(t, p.AllowsTime(time.Date(2026, 10, 22, 1, 0, 0, 0, time.UTC)))
	require.False(t, p.AllowsTime(time.Date(2026, 10, 22, 9, 0, 0, 0, time.UTC)))
	p.Schedule.Enabled = false
	require.True(t, p.AllowsTime(time.Now()))
}

func TestAccountDispatchValidation(t *testing.T) {
	require.NoError(t, validateAccountDispatchPolicy(defaultAccountDispatchPolicy(1)))
	for _, mutate := range []func(*AccountDispatchPolicy){
		func(p *AccountDispatchPolicy) { p.Schedule.Enabled = true; p.Schedule.Start = p.Schedule.End },
		func(p *AccountDispatchPolicy) { p.Schedule.Timezone = "bad-zone" },
		func(p *AccountDispatchPolicy) { p.Health.Mode = "active" },
		func(p *AccountDispatchPolicy) { p.Health.MinSamples = 1 },
		func(p *AccountDispatchPolicy) { p.Health.Models = []string{"gpt-*"} },
		func(p *AccountDispatchPolicy) { p.Health.Models = []string{"gpt-5", "gpt-5"} },
		func(p *AccountDispatchPolicy) { p.Health.RecoveryAPIMode = "invalid" },
	} {
		p := defaultAccountDispatchPolicy(1)
		mutate(&p)
		require.Error(t, validateAccountDispatchPolicy(p))
	}
}

func TestAccountDispatchMappedModelMatchesResult(t *testing.T) {
	p := defaultAccountDispatchPolicy(1)
	p.Health.Models = []string{"public"}
	a := &Account{Credentials: map[string]any{"model_mapping": map[string]any{"public": "actual", "alias": "actual"}}}
	require.Equal(t, "public", dispatchPolicyModel(p, a, "actual"))
	require.Equal(t, "public", dispatchPolicyModel(p, a, "alias"))
	require.Empty(t, dispatchPolicyModel(p, a, "unrelated"))
}

func TestAccountDispatchMultiWindowAndWeekdays(t *testing.T) {
	p := defaultAccountDispatchPolicy(10)
	p.Schedule.Enabled = true
	p.Schedule.Start = ""
	p.Schedule.End = ""
	p.Schedule.Windows = []AccountDispatchWindow{{Start: "09:00", End: "12:00"}, {Start: "14:00", End: "18:00"}}
	p.Schedule.Weekdays = []int{1, 2, 3, 4, 5} // Mon-Fri
	// 2026-10-22 is Thursday
	require.True(t, p.AllowsTime(mustParse("2026-10-22T10:00:00+08:00")))
	require.False(t, p.AllowsTime(mustParse("2026-10-22T13:00:00+08:00")))
	require.True(t, p.AllowsTime(mustParse("2026-10-22T15:00:00+08:00")))
	// Saturday blocked
	require.False(t, p.AllowsTime(mustParse("2026-10-24T10:00:00+08:00")))
	// Backward compatible single window still works
	p.Schedule.Windows = nil
	p.Schedule.Start = "08:00"
	p.Schedule.End = "02:00"
	p.Schedule.Weekdays = nil
	require.True(t, p.AllowsTime(mustParse("2026-10-22T08:00:00+08:00")))
	require.False(t, p.AllowsTime(mustParse("2026-10-22T03:00:00+08:00")))
}

func TestAccountDispatchRecoverRateDefaults(t *testing.T) {
	p := defaultAccountDispatchPolicy(1)
	require.Equal(t, 90.0, p.Health.RecoverMinSuccessRate)
	p.Health.RecoverMinSuccessRate = 0
	p.Health.MinSuccessRate = 85
	require.Equal(t, 90.0, effectiveRecoverMinSuccessRate(p.Health))
	p.Health.MinSuccessRate = 97
	require.Equal(t, 99.9, effectiveRecoverMinSuccessRate(p.Health))
	p.Health.RecoverMinSuccessRate = 88
	p.Health.MinSuccessRate = 85
	require.NoError(t, validateAccountDispatchPolicy(p))
	p.Health.RecoverMinSuccessRate = 80
	require.Error(t, validateAccountDispatchPolicy(p))
}

func TestAccountDispatchGroupValidation(t *testing.T) {
	p := defaultGroupDispatchPolicy(24)
	p.Health.Mode = "observe"
	p.Health.Models = []string{"gpt-5.1"}
	require.NoError(t, validateAccountDispatchPolicy(p))
	p.AccountID = 9
	require.Error(t, validateAccountDispatchPolicy(p))
	p = defaultGroupDispatchPolicy(24)
	p.TargetType = "nope"
	require.Error(t, validateAccountDispatchPolicy(p))
	p = defaultAccountDispatchPolicy(9)
	p.TargetGroupID = 1
	require.Error(t, validateAccountDispatchPolicy(p))
}

func TestScheduleWindowsFallback(t *testing.T) {
	s := AccountDispatchSchedule{Start: "08:00", End: "02:00"}
	require.Equal(t, []AccountDispatchWindow{{Start: "08:00", End: "02:00"}}, scheduleWindows(s))
	s.Windows = []AccountDispatchWindow{{Start: "09:00", End: "17:00"}}
	require.Equal(t, []AccountDispatchWindow{{Start: "09:00", End: "17:00"}}, scheduleWindows(s))
}

func mustParse(v string) time.Time {
	t, err := time.Parse(time.RFC3339, v)
	if err != nil {
		panic(err)
	}
	return t
}
