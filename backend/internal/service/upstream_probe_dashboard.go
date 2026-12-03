package service

import (
	"context"
	"fmt"
	"time"
)

type UpstreamProbeMetric struct {
	FirstTokenAverage *float64 `json:"first_token_avg_ms"`
	FirstTokenP50     *float64 `json:"first_token_p50_ms"`
	FirstTokenP90     *float64 `json:"first_token_p90_ms"`
	TokensPerSecond   *float64 `json:"tokens_per_second"`
	CacheRate         *float64 `json:"cache_rate"`
	Total             int64    `json:"total"`
	Success           int64    `json:"success"`
	Slow              int64    `json:"slow"`
	LatencySamples    int64    `json:"latency_samples"`
	P50               *float64 `json:"p50_ms"`
	P90               *float64 `json:"p90_ms"`
	Average           *float64 `json:"avg_ms"`
}
type UpstreamProbeBucket struct {
	Start time.Time `json:"bucket_start"`
	UpstreamProbeMetric
}
type UpstreamProbeRow struct {
	AccountID  *int64                `json:"account_id,omitempty"`
	DataSource string                `json:"data_source"`
	ID         int64                 `json:"id"`
	Name       string                `json:"name"`
	Provider   string                `json:"provider"`
	Model      string                `json:"model"`
	Enabled    bool                  `json:"enabled"`
	Metric     UpstreamProbeMetric   `json:"metric"`
	Buckets    []UpstreamProbeBucket `json:"buckets"`
}
type UpstreamProbeError struct {
	BucketStart *time.Time `json:"bucket_start,omitempty"`
	MonitorID   int64      `json:"monitor_id"`
	Model       string     `json:"model"`
	Status      string     `json:"status"`
	Message     string     `json:"message"`
	Count       int64      `json:"count"`
}
type UpstreamProbeDashboard struct {
	LocalStart      time.Time            `json:"local_start"`
	LocalItems      []UpstreamProbeRow   `json:"local_items"`
	LocalErrors     []UpstreamProbeError `json:"local_errors"`
	Start           time.Time            `json:"start"`
	End             time.Time            `json:"end"`
	BucketSeconds   int                  `json:"bucket_seconds"`
	Items           []UpstreamProbeRow   `json:"items"`
	Errors          []UpstreamProbeError `json:"errors"`
	ErrorsTruncated bool                 `json:"errors_truncated"`
}
type upstreamProbeRepository interface {
	GetUpstreamProbeDashboard(context.Context, time.Time, time.Time, int) (*UpstreamProbeDashboard, error)
}

func (s *ChannelMonitorV2Service) UpstreamProbeDashboard(ctx context.Context, start, end time.Time) (*UpstreamProbeDashboard, error) {
	if start.IsZero() || end.IsZero() || !start.Before(end) || end.Sub(start) > 30*24*time.Hour || end.After(time.Now().Add(time.Minute)) {
		return nil, ErrChannelMonitorV2InvalidRange
	}
	seconds := 180
	if end.Sub(start) > 24*time.Hour {
		seconds = 3600
	}
	if end.Sub(start) > 7*24*time.Hour {
		seconds = 21600
	}
	repo, ok := s.repo.(upstreamProbeRepository)
	if !ok {
		return nil, fmt.Errorf("upstream probe dashboard unavailable")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return repo.GetUpstreamProbeDashboard(ctx, start, end, seconds)
}
