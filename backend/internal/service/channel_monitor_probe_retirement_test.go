//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

type channelMonitorRuntimeStub struct {
	rt ChannelMonitorRuntime
}

func (s channelMonitorRuntimeStub) GetChannelMonitorRuntime(context.Context) ChannelMonitorRuntime {
	return s.rt
}

func TestRunCheck_ModeV2NeverProbes(t *testing.T) {
	svc := NewChannelMonitorService(&duplicateChannelMonitorRepoStub{source: &ChannelMonitor{ID: 1, Enabled: true}}, &duplicateChannelMonitorEncryptor{})
	svc.SetRuntimeReader(channelMonitorRuntimeStub{rt: ChannelMonitorRuntime{
		Enabled: true,
		Mode:    ChannelMonitorModeV2,
	}})

	results, err := svc.RunCheck(context.Background(), 1)
	require.ErrorIs(t, err, ErrChannelMonitorActiveProbesRetired)
	require.Nil(t, results)
}

func TestRunCheck_DisabledReturnsDisabled(t *testing.T) {
	svc := NewChannelMonitorService(&duplicateChannelMonitorRepoStub{source: &ChannelMonitor{ID: 1, Enabled: true}}, &duplicateChannelMonitorEncryptor{})
	svc.SetRuntimeReader(channelMonitorRuntimeStub{rt: ChannelMonitorRuntime{
		Enabled: false,
		Mode:    ChannelMonitorModeV1,
	}})

	_, err := svc.RunCheck(context.Background(), 1)
	require.ErrorIs(t, err, ErrChannelMonitorDisabled)
}

func TestRunCheck_NilRuntimeReaderFailsClosedAsV2(t *testing.T) {
	svc := NewChannelMonitorService(&duplicateChannelMonitorRepoStub{source: &ChannelMonitor{ID: 1, Enabled: true}}, &duplicateChannelMonitorEncryptor{})
	// No SetRuntimeReader → probeRuntime defaults to mode=v2 (retired).
	_, err := svc.RunCheck(context.Background(), 1)
	require.ErrorIs(t, err, ErrChannelMonitorActiveProbesRetired)
}

func TestNormalizeChannelMonitorMode(t *testing.T) {
	require.Equal(t, ChannelMonitorModeV1, normalizeChannelMonitorMode(""))
	require.Equal(t, ChannelMonitorModeV1, normalizeChannelMonitorMode("v1"))
	require.Equal(t, ChannelMonitorModeV2, normalizeChannelMonitorMode("v2"))
	require.Equal(t, ChannelMonitorModeV1, normalizeChannelMonitorMode("invalid"))
	require.Equal(t, ChannelMonitorModeV1, normalizeChannelMonitorMode(" V1 "))
}

func TestChannelMonitorRuntimeActiveProbesAllowed(t *testing.T) {
	require.False(t, (ChannelMonitorRuntime{Enabled: false, Mode: ChannelMonitorModeV1}).ActiveProbesAllowed())
	require.True(t, (ChannelMonitorRuntime{Enabled: true, Mode: ChannelMonitorModeV1}).ActiveProbesAllowed())
	require.False(t, (ChannelMonitorRuntime{Enabled: true, Mode: ChannelMonitorModeV2}).ActiveProbesAllowed())
	require.True(t, (ChannelMonitorRuntime{Enabled: true, Mode: ChannelMonitorModeV2}).PassiveAggregationAllowed())
}

func TestChannelMonitorAdminProbeIndependentOfPublicRuntime(t *testing.T) {
	for _, rt := range []ChannelMonitorRuntime{
		{Enabled: false, Mode: ChannelMonitorModeV2},
		{Enabled: true, Mode: ChannelMonitorModeV2},
		{Enabled: false, Mode: ChannelMonitorModeV1},
	} {
		require.NoError(t, channelMonitorProbeAllowed(rt, &ChannelMonitor{AdminOnly: true, Enabled: true}))
		require.ErrorIs(t, channelMonitorProbeAllowed(rt, &ChannelMonitor{AdminOnly: true}), ErrChannelMonitorDisabled)
		require.Error(t, channelMonitorProbeAllowed(rt, &ChannelMonitor{Enabled: true}))
	}
}

func TestRunCheck_AdminV2UsesLocalUsageWithoutPaidProbe(t *testing.T) {
	id := int64(17)
	repo := &localMonitorRepoStub{used: map[string]bool{"busy": true}}
	repo.source = &ChannelMonitor{ID: 1, AdminOnly: true, Enabled: true, UseLocalAccount: true, AccountID: &id, Provider: PlatformOpenAI, PrimaryModel: "busy", ExtraModels: []string{"idle"}}
	svc := NewChannelMonitorService(repo, &duplicateChannelMonitorEncryptor{})
	svc.quotaFetcher = newQuotaModeFetcher(map[int64]*Account{id: {ID: id, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, Credentials: map[string]any{"api_key": "private", "base_url": "https://example.invalid"}}}, nil)
	svc.SetRuntimeReader(channelMonitorRuntimeStub{rt: ChannelMonitorRuntime{Enabled: false, Mode: ChannelMonitorModeV2}})
	results, err := svc.RunCheck(context.Background(), 1)
	require.NoError(t, err)
	require.Empty(t, results)
	require.Equal(t, []string{"busy", "idle"}, repo.queried)
	require.Equal(t, []string{"idle"}, repo.claimed)
}
