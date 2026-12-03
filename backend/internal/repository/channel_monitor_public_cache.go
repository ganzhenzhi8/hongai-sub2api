package repository

import "context"

// Only the site's channel-status cache ratio excludes dedicated users' tokens
// within the group where their dedicated rule is active.
// Traffic counts, token totals, billing and the independent administrator monitor
// keep their original inputs. Nullable fields allow old and new writers to run
// together during a graceful rollout; historical fields are populated separately.
func channelMonitorV2CacheExclusionsSQL(ctx context.Context) string {
	if useAdminMonitorConfig(ctx) {
		return `0::bigint,0::bigint`
	}
	return `SUM(m.cache_read_tokens - COALESCE(m.public_cache_read_tokens,m.cache_read_tokens)),
 SUM(m.input_tokens + m.cache_creation_tokens + m.cache_read_tokens - COALESCE(m.public_cache_input_tokens,m.input_tokens + m.cache_creation_tokens + m.cache_read_tokens))`
}
