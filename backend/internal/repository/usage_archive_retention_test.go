package repository

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/stretchr/testify/require"
)

func TestUsageArchiveRetention(t *testing.T) {
	dsn := os.Getenv("USAGE_AUTO_RETENTION_TEST_DSN")
	if dsn == "" {
		t.Skip("no isolated retention database")
	}
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer db.Close()
	var database string
	require.NoError(t, db.QueryRow("SELECT current_database()").Scan(&database))
	require.Equal(t, "hongai_auto_retention_test", database)
	require.NoError(t, timezone.Init("Asia/Shanghai"))
	columns := []string{}
	for _, column := range strings.Split(strings.ReplaceAll(usageArchiveColumns, "\n", ""), ",") {
		kind := "numeric"
		switch column {
		case "created_at":
			kind = "timestamptz NOT NULL"
		case "id", "user_id", "api_key_id", "account_id", "group_id":
			kind = "bigint"
		case "stream", "openai_ws_mode", "native_compaction_v2", "upstream_model_mismatch":
			kind = "boolean"
		case "model", "requested_model", "upstream_model", "inbound_endpoint", "upstream_endpoint", "billing_mode":
			kind = "text"
		}
		columns = append(columns, column+" "+kind)
	}
	_, err = db.Exec(`DROP SCHEMA public CASCADE; CREATE SCHEMA public;
CREATE TABLE usage_logs (` + strings.Join(columns, ",") + `,request_id text, PRIMARY KEY(id));
CREATE VIEW usage_analytics_live AS SELECT ` + usageArchiveColumns + ` FROM usage_logs;
CREATE TABLE usage_analytics_archive (LIKE usage_logs, archived_xact xid8 NOT NULL DEFAULT pg_current_xact_id()) PARTITION BY RANGE(created_at);
CREATE TABLE usage_history_state(id integer PRIMARY KEY,archived_before timestamptz);
INSERT INTO usage_history_state VALUES(1,'1970-01-01');
CREATE TABLE customer_usage_rollup_control(id boolean PRIMARY KEY,history_cursor bigint,history_max bigint,invalidated boolean);
INSERT INTO customer_usage_rollup_control VALUES(true,10,10,false);
CREATE TABLE usage_group_rollup_state(id integer PRIMARY KEY,closed_before date,building_until date,timezone_name text);
INSERT INTO usage_group_rollup_state VALUES(1,'2026-11-27',NULL,'Asia/Shanghai');
CREATE TABLE billing_usage_entries(usage_log_id bigint REFERENCES usage_logs(id));
CREATE TABLE customer_usage_rollup_pending(id bigint);
CREATE TABLE usage_billing_dedup(request_id text,api_key_id bigint);
CREATE TABLE usage_billing_dedup_archive(LIKE usage_billing_dedup);
CREATE TABLE usage_archive_request_keys(request_id text,api_key_id bigint,id bigint,created_at timestamptz,PRIMARY KEY(request_id,api_key_id));
CREATE FUNCTION verify_retention_move() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
IF current_setting('hongai.usage_archive_move',true) IS DISTINCT FROM '1' OR NOT EXISTS(
SELECT FROM usage_analytics_archive WHERE id=OLD.id AND created_at=OLD.created_at AND archived_xact=pg_current_xact_id()) THEN
RAISE EXCEPTION 'missing atomic archive'; END IF;
RETURN OLD; END $$;
CREATE TRIGGER verify_retention_move AFTER DELETE ON usage_logs FOR EACH ROW EXECUTE FUNCTION verify_retention_move();
INSERT INTO usage_logs(id,user_id,api_key_id,group_id,request_id,actual_cost,total_cost,created_at) VALUES
(1,1,1,1,'old-paid',2,20,'2026-07-22 16:00+08'),
(2,1,1,1,'recent',3,30,'2026-11-26 16:00+08');
INSERT INTO usage_billing_dedup VALUES('old-paid',1);`)
	require.NoError(t, err)
	repo := newDashboardAggregationRepositoryWithSQL(db)
	cutoff, err := time.Parse(time.RFC3339, "2026-11-20T00:00:00+08:00")
	require.NoError(t, err)
	ctx := context.Background()
	t.Run("billing reference blocks without deleting", func(t *testing.T) {
		_, err := db.Exec("INSERT INTO billing_usage_entries VALUES(1)")
		require.NoError(t, err)
		_, err = repo.archiveUsageRetentionBatch(ctx, db, cutoff)
		require.ErrorContains(t, err, "billing references")
		var count int
		require.NoError(t, db.QueryRow("SELECT count(*) FROM usage_logs").Scan(&count))
		require.Equal(t, 2, count)
		_, err = db.Exec("DELETE FROM billing_usage_entries")
		require.NoError(t, err)
	})
	t.Run("incomplete reconciliation blocks", func(t *testing.T) {
		_, err := db.Exec("UPDATE customer_usage_rollup_control SET invalidated=true")
		require.NoError(t, err)
		_, err = repo.archiveUsageRetentionBatch(ctx, db, cutoff)
		require.ErrorContains(t, err, "reconciliation")
		_, err = db.Exec("UPDATE customer_usage_rollup_control SET invalidated=false")
		require.NoError(t, err)
	})
	t.Run("expired detail moves atomically and preserves charges", func(t *testing.T) {
		moved, err := repo.archiveUsageRetentionBatch(ctx, db, cutoff)
		require.NoError(t, err)
		require.EqualValues(t, 1, moved)
		var live, archived, keys int
		var cost float64
		require.NoError(t, db.QueryRow("SELECT count(*) FROM usage_logs").Scan(&live))
		require.NoError(t, db.QueryRow("SELECT count(*) FROM usage_analytics_archive").Scan(&archived))
		require.NoError(t, db.QueryRow("SELECT count(*) FROM usage_archive_request_keys").Scan(&keys))
		require.NoError(t, db.QueryRow("SELECT sum(actual_cost) FROM (SELECT actual_cost FROM usage_logs UNION ALL SELECT actual_cost FROM usage_analytics_archive) all_usage").Scan(&cost))
		require.Equal(t, 1, live)
		require.Equal(t, 1, archived)
		require.Equal(t, 1, keys)
		require.Equal(t, 5.0, cost)
		var invalidated bool
		require.NoError(t, db.QueryRow("SELECT invalidated FROM customer_usage_rollup_control").Scan(&invalidated))
		require.False(t, invalidated)
		moved, err = repo.archiveUsageRetentionBatch(ctx, db, cutoff)
		require.NoError(t, err)
		require.Zero(t, moved)
	})
	t.Run("late month boundary creates matching local partition", func(t *testing.T) {
		_, err := db.Exec(`INSERT INTO usage_logs(id,user_id,api_key_id,group_id,request_id,actual_cost,total_cost,created_at)
VALUES(3,1,1,1,'august-edge',1,10,'2026-08-01 00:05+08');
INSERT INTO usage_billing_dedup VALUES('august-edge',1)`)
		require.NoError(t, err)
		moved, err := repo.archiveUsageRetentionBatch(ctx, db, cutoff)
		require.NoError(t, err)
		require.EqualValues(t, 1, moved)
		var partition string
		require.NoError(t, db.QueryRow("SELECT tableoid::regclass::text FROM usage_analytics_archive WHERE id=3").Scan(&partition))
		require.Equal(t, "usage_analytics_archive_202608", partition)
	})
}
