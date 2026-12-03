package repository

import (
	"context"
	"github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/setting"
	"time"
)

// Cross-process optimistic locking using the exact stored JSON, not a
// read/overwrite pair. A stale browser cannot overwrite a newer policy.
func (r *settingRepository) CompareAndSwapGroupRoutingPolicy(ctx context.Context, key, old, next string) (bool, error) {
	if old == "" {
		_, err := r.client.Setting.Create().SetKey(key).SetValue(next).SetUpdatedAt(time.Now()).Save(ctx)
		if ent.IsConstraintError(err) {
			return false, nil
		}
		return err == nil, err
	}
	n, err := r.client.Setting.Update().Where(setting.KeyEQ(key), setting.ValueEQ(old)).SetValue(next).SetUpdatedAt(time.Now()).Save(ctx)
	return n == 1, err
}
