//go:build unit

package service

import (
	"context"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

type scopedMonitorRepo struct {
	ChannelMonitorV2Repository
	public, private ChannelMonitorV2Config
}

func (r *scopedMonitorRepo) GetConfig(ctx context.Context) (*ChannelMonitorV2Config, error) {
	cfg := r.public
	if IsAdminMonitorScope(ctx) {
		cfg = r.private
	}
	return &cfg, nil
}
func TestChannelMonitorV2AdminScopeIndependentCollection(t *testing.T) {
	ctx := context.Background()
	require.False(t, IsAdminMonitorScope(ctx))
	require.True(t, IsAdminMonitorScope(WithAdminMonitorScope(ctx)))
	repo := &scopedMonitorRepo{private: ChannelMonitorV2Config{Enabled: true, RefreshIntervalSeconds: 60}, public: ChannelMonitorV2Config{Enabled: false, RefreshIntervalSeconds: 300}}
	s := NewChannelMonitorV2Aggregator(repo, nil, channelMonitorRuntimeStub{})
	require.True(t, s.passiveAggregationAllowed(ctx))
	cadence, ok := s.collectionCadence(ctx)
	require.True(t, ok)
	require.Equal(t, time.Minute, cadence)
	repo.private.Enabled = false
	cadence, ok = s.collectionCadence(ctx)
	require.False(t, ok)
	require.Zero(t, cadence)
	repo.public.Enabled = true
	s.settings = channelMonitorRuntimeStub{rt: ChannelMonitorRuntime{Enabled: true}}
	cadence, ok = s.collectionCadence(ctx)
	require.True(t, ok)
	require.Equal(t, 5*time.Minute, cadence)
}
