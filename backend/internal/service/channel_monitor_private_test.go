//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

type privateMonitorRepoStub struct {
	ChannelMonitorRepository
	monitors []*ChannelMonitor
	queried []int64
}

func (r *privateMonitorRepoStub) ListEnabled(context.Context) ([]*ChannelMonitor, error) {
	return r.monitors, nil
}

func (r *privateMonitorRepoStub) GetByID(_ context.Context, id int64) (*ChannelMonitor, error) {
	for _, m := range r.monitors {
		if m.ID == id { return m, nil }
	}
	return nil, ErrChannelMonitorNotFound
}

func (r *privateMonitorRepoStub) ListLatestForMonitorIDs(_ context.Context, ids []int64) (map[int64][]*ChannelMonitorLatest, error) {
	r.queried = append(r.queried, ids...)
	return map[int64][]*ChannelMonitorLatest{}, nil
}

func (r *privateMonitorRepoStub) ComputeAvailabilityForMonitors(_ context.Context, ids []int64, _ int) (map[int64][]*ChannelMonitorAvailability, error) {
	r.queried = append(r.queried, ids...)
	return map[int64][]*ChannelMonitorAvailability{}, nil
}

func (r *privateMonitorRepoStub) ListRecentHistoryForMonitors(_ context.Context, ids []int64, _ map[int64]string, _ int) (map[int64][]*ChannelMonitorHistoryEntry, error) {
	r.queried = append(r.queried, ids...)
	return map[int64][]*ChannelMonitorHistoryEntry{}, nil
}

func TestChannelMonitorPrivateVisibility(t *testing.T) {
	repo := &privateMonitorRepoStub{monitors: []*ChannelMonitor{
		{ID: 1, Enabled: true, AdminOnly: true},
		{ID: 2, Enabled: true, Name: "public", PrimaryModel: "test"},
	}}
	svc := &ChannelMonitorService{repo: repo}
	views, err := svc.ListUserView(context.Background())
	require.NoError(t, err)
	require.Len(t, views, 1)
	require.Equal(t, int64(2), views[0].ID)
	require.NotContains(t, repo.queried, int64(1))
	_, err = svc.GetUserDetail(context.Background(), 1)
	require.ErrorIs(t, err, ErrChannelMonitorNotFound)
	repo.monitors = repo.monitors[:1]
	views, err = svc.ListUserView(context.Background())
	require.NoError(t, err)
	require.Empty(t, views)
}
