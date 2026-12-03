package repository

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestChannelMonitorPublicCachePreservesOtherMetrics(t *testing.T) {
	acc := newMetricAccumulator()
	acc.addFact(channelMonitorV2Fact{Success: 20, Errors: 2, Input: 500, Output: 300, CacheRead: 1500, CacheCreation: 100, CacheExcludedRead: 600, CacheExcludedInput: 1000, TTFTSum: 2000, TTFTCount: 20})
	m := acc.metric(2, false)
	require.InDelta(t, 900.0/1100, m.CacheRate, 0.000001)
	require.EqualValues(t, 900, m.CacheRateNumerator)
	require.EqualValues(t, 1100, m.CacheRateDenominator)
	require.EqualValues(t, 22, m.RequestCount)
	require.EqualValues(t, 1500, m.CacheReadTokens)
	require.EqualValues(t, 2400, m.TokenCount)
	require.Equal(t, 1200.0, m.TPM)
	require.Equal(t, 11.0, m.RPM)
	require.Equal(t, 100.0, *m.TTFT.AvgMs)

	all := newMetricAccumulator()
	all.addFact(channelMonitorV2Fact{Success: 1, Input: 10, CacheRead: 90, CacheExcludedRead: 90, CacheExcludedInput: 100})
	require.Zero(t, all.metric(1, false).CacheRateDenominator)
	require.Zero(t, all.metric(1, false).CacheRate)
}

func TestChannelMonitorPublicCacheScopeIsolation(t *testing.T) {
	require.Contains(t, channelMonitorV2CacheExclusionsSQL(context.Background()), "public_cache_read_tokens")
	require.Equal(t, `0::bigint,0::bigint`, channelMonitorV2CacheExclusionsSQL(service.WithAdminMonitorScope(context.Background())))
}

// Called only by the explicitly isolated rolling test, using its disposable DB.
func testRollingIsolatedPublicCache(t *testing.T, ctx context.Context, db *sql.DB) {
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `
INSERT INTO users(id,email,password_hash) VALUES(7001,'cache-a@example.invalid','fixture'),(7002,'cache-b@example.invalid','fixture');
INSERT INTO api_keys(id,user_id,key,name) VALUES(7001,7001,'cache-fixture-key','fixture');
INSERT INTO groups(id,name,platform) VALUES(7001,'cache-main','openai'),(7002,'cache-other','openai');
INSERT INTO accounts(id,name,platform,type,credentials) VALUES(7001,'ordinary','openai','apikey','{}'),(7002,'dedicated','openai','apikey','{}'),(7003,'disabled-rule','openai','apikey','{}');
INSERT INTO hongai_user_upstream_routes(group_id,user_id,account_ids,enabled) VALUES(7001,7001,'[7002]',true),(7002,7001,'[7003]',false);`)
	require.NoError(t, err)
	start := time.Now().UTC().Truncate(24 * time.Hour).Add(3 * time.Hour)
	for i, x := range []struct{ group, user, account, input, cached int }{
		// Dedicated user is excluded even on another account; an ordinary
		// user sharing the dedicated upstream must remain included.
		{7001, 7001, 7001, 500, 500}, {7001, 7002, 7002, 100, 900},
		// The same user in another group with only a disabled rule stays.
		{7002, 7001, 7002, 100, 900}, {7002, 7001, 7003, 100, 900},
	} {
		_, err = tx.ExecContext(ctx, `INSERT INTO usage_logs(user_id,api_key_id,account_id,request_id,model,group_id,input_tokens,cache_read_tokens,output_tokens,actual_cost,created_at) VALUES($7,7001,$1,$2,'cache-model',$3,$4,$5,10,1,$6)`, x.account, fmt.Sprintf("cache-fixture-%d", i), x.group, x.input, x.cached, start, x.user)
		require.NoError(t, err)
	}
	end := start.Add(time.Minute)
	for _, query := range []string{channelMonitorV2UsageMetricsSQL, channelMonitorV2UserMetricsSQL} {
		_, err = tx.ExecContext(ctx, fmt.Sprintf(query, channelMonitorV2PlatformSQL, channelMonitorV2ModelSQL), start, end)
		require.NoError(t, err)
	}
	check := func(table string, seconds int) {
		for _, group := range []int{7001, 7002} {
			var count, read, input, publicRead, publicInput int64
			where := fmt.Sprintf(" WHERE group_id=%d", group)
			if seconds > 0 {
				where += fmt.Sprintf(" AND bucket_seconds=%d", seconds)
			}
			err = tx.QueryRowContext(ctx, `SELECT SUM(success_requests),SUM(cache_read_tokens),SUM(input_tokens+cache_creation_tokens+cache_read_tokens),SUM(public_cache_read_tokens),SUM(public_cache_input_tokens) FROM `+table+where).Scan(&count, &read, &input, &publicRead, &publicInput)
			require.NoError(t, err)
			require.EqualValues(t, 2, count)
			require.EqualValues(t, 2000, input)
			if group == 7001 {
				require.EqualValues(t, 1400, read)
				require.EqualValues(t, 900, publicRead)
				require.EqualValues(t, 1000, publicInput)
			} else {
				require.EqualValues(t, 1800, read)
				require.Equal(t, read, publicRead)
				require.Equal(t, input, publicInput)
			}
		}
	}
	check("channel_monitor_v2_metrics_1m", 0)
	check("channel_monitor_v2_user_metrics_1m", 0)
	for _, seconds := range []int{300, 3600, 43200, 86400} {
		for _, query := range []string{channelMonitorV2MetricsRollupSQL, channelMonitorV2UserMetricsRollupSQL} {
			_, err = tx.ExecContext(ctx, query, fmt.Sprintf("%d seconds", seconds), seconds, start, end)
			require.NoError(t, err)
		}
		check("channel_monitor_v2_metrics_rollup", seconds)
		check("channel_monitor_v2_user_metrics_rollup", seconds)
	}
	for _, testCtx := range []context.Context{ctx, service.WithAdminMonitorScope(ctx)} {
		var excludedRead, excludedInput int64
		err = tx.QueryRowContext(ctx, `SELECT `+channelMonitorV2CacheExclusionsSQL(testCtx)+` FROM channel_monitor_v2_metrics_1m m WHERE group_id=7001`).Scan(&excludedRead, &excludedInput)
		require.NoError(t, err)
		if service.IsAdminMonitorScope(testCtx) {
			require.Zero(t, excludedRead)
			require.Zero(t, excludedInput)
		} else {
			require.EqualValues(t, 500, excludedRead)
			require.EqualValues(t, 1000, excludedInput)
		}
	}
}
