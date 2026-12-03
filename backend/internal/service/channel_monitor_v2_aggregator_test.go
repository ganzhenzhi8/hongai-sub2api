//go:build unit

package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestChannelMonitorV2AdminAggregationPreservesV1Probes(t *testing.T) {
	for _, mode := range []string{ChannelMonitorModeV1, ChannelMonitorModeV2} {
		runtime := ChannelMonitorRuntime{Enabled: true, Mode: mode}
		aggregator := NewChannelMonitorV2Aggregator(nil, nil, channelMonitorRuntimeStub{rt: runtime})
		require.True(t, aggregator.passiveAggregationAllowed(context.Background()))
		require.Equal(t, mode == ChannelMonitorModeV1, runtime.ActiveProbesAllowed())
	}
	disabled := NewChannelMonitorV2Aggregator(nil, nil, channelMonitorRuntimeStub{})
	require.False(t, disabled.passiveAggregationAllowed(context.Background()))
	require.False(t, NewChannelMonitorV2Aggregator(nil, nil, nil).passiveAggregationAllowed(context.Background()))
}

func TestChannelMonitorV2MaxChunkForDepth(t *testing.T) {
	now := time.Date(2026, 8, 8, 12, 0, 0, 0, time.UTC)

	// Within last day → tightest ceiling (2h).
	require.Equal(t, channelMonitorV2MaxChunkNear1d, channelMonitorV2MaxChunkForDepth(now, now.Add(-2*time.Hour)))
	// Between 1d and 7d → 4h.
	require.Equal(t, channelMonitorV2MaxChunkNear7d, channelMonitorV2MaxChunkForDepth(now, now.Add(-2*24*time.Hour)))
	// Older than 7d → 6h (never 24h default).
	require.Equal(t, channelMonitorV2MaxChunkFar, channelMonitorV2MaxChunkForDepth(now, now.Add(-10*24*time.Hour)))
	require.Less(t, channelMonitorV2MaxChunkFar, 24*time.Hour)
	require.Equal(t, time.Hour, channelMonitorV2BackfillChunkInit)
	require.Equal(t, 15*time.Minute, channelMonitorV2MinBackfillChunk)
}

func TestChannelMonitorV2AggregatorAdaptiveChunk(t *testing.T) {
	s := NewChannelMonitorV2Aggregator(nil, nil, nil)
	now := time.Date(2026, 8, 8, 12, 0, 0, 0, time.UTC)
	cursor := now.Add(-3 * time.Hour)

	// Failure shrinks chunk and sets backoff floor.
	s.backfillChunk = 2 * time.Hour
	s.recordBackfillFailure(now, cursor)
	require.Equal(t, time.Hour, s.backfillChunk)
	require.Equal(t, now.Add(time.Minute), s.nextBackfillAt)
	require.Equal(t, 1, s.backfillFailures)

	// Repeated failure halves again and raises floor.
	s.recordBackfillFailure(now, cursor)
	require.Equal(t, 30*time.Minute, s.backfillChunk)
	require.Equal(t, now.Add(2*time.Minute), s.nextBackfillAt)

	// Fast success grows within depth ceiling and clears backoff.
	s.recordBackfillSuccess(cursor.Add(-30*time.Minute), 5*time.Second, now)
	require.Equal(t, 0, s.backfillFailures)
	require.True(t, s.nextBackfillAt.IsZero())
	require.Greater(t, s.backfillChunk, 30*time.Minute)
	require.LessOrEqual(t, s.backfillChunk, channelMonitorV2MaxChunkForDepth(now, cursor.Add(-30*time.Minute)))
}

type monitorV2WindowRepoStub struct {
	ChannelMonitorV2Repository
	calls [][2]time.Time
	failHistory bool
	cutoff time.Time
}

func (r *monitorV2WindowRepoStub) RecomputeRange(_ context.Context, start, end time.Time) error {
	r.calls = append(r.calls, [2]time.Time{start, end})
	if r.failHistory && end.Before(r.cutoff) {
		return errors.New("historical query timed out")
	}
	return nil
}

func TestChannelMonitorV2HistoryBackoffKeepsRecentUpdates(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Minute)
	cursor := now.Add(-6 * 24 * time.Hour)
	repo := &monitorV2WindowRepoStub{failHistory: true, cutoff: now.Add(-time.Hour)}
	s := NewChannelMonitorV2Aggregator(repo, nil, nil)
	s.cursorLoaded = true
	s.hasAggregated = true
	s.backfillAt = cursor
	s.aggregateWindows(context.Background(), now)
	require.Len(t, repo.calls, 2)
	require.Equal(t, [2]time.Time{now.Add(-10*time.Minute), now}, repo.calls[0])
	require.Equal(t, cursor, s.backfillAt, "failed history cannot move its cursor")
	retry := s.nextBackfillAt
	require.True(t, retry.After(now))
	repo.calls = nil
	s.aggregateWindows(context.Background(), now)
	require.Len(t, repo.calls, 1, "recent still runs while history is waiting")
	require.Equal(t, retry, s.nextBackfillAt)
	repo.calls = nil
	repo.failHistory = false
	s.aggregateWindows(context.Background(), retry.Add(time.Minute))
	require.Len(t, repo.calls, 2)
	require.True(t, s.backfillAt.Before(cursor))
	require.True(t, s.nextBackfillAt.IsZero())
}

func TestChannelMonitorV2HistoryBackoffCapsLongFailures(t *testing.T) {
	s := NewChannelMonitorV2Aggregator(nil, nil, nil)
	now := time.Now().UTC()
	for range 100 {
		s.recordBackfillFailure(now, now.Add(-time.Hour))
	}
	require.Equal(t, now.Add(10*time.Minute), s.nextBackfillAt)
	require.Equal(t, channelMonitorV2MinBackfillChunk, s.backfillChunk)
}
