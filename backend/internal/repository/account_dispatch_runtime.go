package repository

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"github.com/Wei-Shaw/sub2api/ent/setting"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/redis/go-redis/v9"
)

func dispatchKeys(p service.AccountDispatchPolicy, model string) (string, string) {
	hash := sha256.Sum256([]byte(model))
	base := fmt.Sprintf("hongai:dispatch:v1:%d:%d:", p.AccountID, p.Revision)
	events := fmt.Sprintf("hongai:dispatch:events:%d", p.AccountID)
	if p.TargetType == "group" && p.TargetGroupID > 0 {
		base = fmt.Sprintf("hongai:dispatch:group:v1:%d:%d:%d:", p.TargetGroupID, p.AccountID, p.Revision)
		events = fmt.Sprintf("hongai:dispatch:group:events:%d:%d", p.TargetGroupID, p.AccountID)
	} else if p.GroupID > 0 && p.UserID > 0 {
		base = fmt.Sprintf("hongai:dispatch:user:v1:%d:%d:%d:%d:", p.GroupID, p.UserID, p.AccountID, p.Revision)
		events = fmt.Sprintf("hongai:dispatch:user:events:%d:%d:%d", p.GroupID, p.UserID, p.AccountID)
	}
	return base + hex.EncodeToString(hash[:12]), events
}

// Counters use a fixed 61-minute ring. State transitions and event append are
// atomic across all gateway processes; probe samples never enter real totals.
const dispatchObserveLua = `
local key=KEYS[1]
local events=KEYS[2]
local now=tonumber(ARGV[1])
local policy=cjson.decode(ARGV[2])
local model=ARGV[3]
local kind=ARGV[4]
local success=ARGV[5]=='1'
local raw=redis.call('HGET',key,'state')
local state={phase='healthy',reason='',samples=0,success=0,bad_since=0,paused_at=0,next_probe_at=0,probe_successes=0,updated_at=now}
if raw then state=cjson.decode(raw) end
local previous=state.phase
if kind=='probe' then
 if state.phase~='paused' and state.phase~='recovering' then return 0 end
 if success then
  state.probe_successes=state.probe_successes+1
  state.phase='recovering'
  state.reason='恢复检测通过，等待连续确认'
  state.next_probe_at=now+60
  if state.probe_successes>=policy.recovery_probes then
   redis.call('DEL',key)
   state={phase='healthy',reason='连续恢复检测通过',samples=0,success=0,bad_since=0,paused_at=0,next_probe_at=0,probe_successes=0,updated_at=now}
  end
 else
  state.phase='paused';state.reason='恢复检测失败';state.probe_successes=0
  state.next_probe_at=now+policy.cooldown_seconds
 end
else
 local minute=math.floor(now/60)
 local slot=minute%61
 local stamp='stamp:'..slot
 local total='total:'..slot
 local good='good:'..slot
 if tonumber(redis.call('HGET',key,stamp) or '-1')~=minute then
  redis.call('HSET',key,stamp,minute,total,0,good,0)
 end
 redis.call('HINCRBY',key,total,1)
 if success then redis.call('HINCRBY',key,good,1) end
 redis.call('HSET',key,'last_real_at',now)
 local last=tonumber(redis.call('HGET',key,'evaluated_at') or '0')
 if now-last<15 then return 0 end
 redis.call('HSET',key,'evaluated_at',now)
 local count=0;local ok=0
 for i=0,policy.window_minutes-1 do
  local m=minute-i;local n=m%61
  if tonumber(redis.call('HGET',key,'stamp:'..n) or '-1')==m then
   count=count+tonumber(redis.call('HGET',key,'total:'..n) or '0')
   ok=ok+tonumber(redis.call('HGET',key,'good:'..n) or '0')
  end
 end
 state.samples=count;state.success=ok
 local recover_rate=tonumber(policy.recover_min_success_rate or 0)
 if recover_rate==nil or recover_rate<=0 then
  recover_rate=policy.min_success_rate+5
  if recover_rate>=100 then recover_rate=99.9 end
 end
 if state.phase~='paused' and state.phase~='recovering' then
  if count<policy.min_samples then state.bad_since=0;state.phase='warming';state.reason='样本不足'
  elseif 100*ok/count<policy.min_success_rate then
   if state.bad_since==0 then state.bad_since=now end
   state.phase='warning';state.reason='成功率低于设定值'
   if now-state.bad_since>=policy.bad_seconds then
    if policy.mode=='active' then state.phase='paused';state.paused_at=now;state.next_probe_at=now+policy.cooldown_seconds;state.probe_successes=0
    else state.phase='would_pause';state.reason='仅观察：达到暂停条件，仍允许转发' end
   end
  else state.phase='healthy';state.reason='';state.bad_since=0 end
 elseif count>=policy.min_samples then
  if 100*ok/count>=recover_rate then
   state.phase='recovering'
   state.reason='真实调用成功率回升，等待连续确认'
   state.probe_successes=(state.probe_successes or 0)+1
   state.next_probe_at=now+60
   if state.probe_successes>=policy.recovery_probes then
    redis.call('DEL',key)
    state={phase='healthy',reason='真实调用连续达标恢复',samples=0,success=0,bad_since=0,paused_at=0,next_probe_at=0,probe_successes=0,updated_at=now}
   end
  else
   if 100*ok/count<policy.min_success_rate then
    state.phase='paused';state.reason='真实调用成功率回落';state.probe_successes=0
    state.next_probe_at=now+policy.cooldown_seconds
   end
  end
 end
end
state.updated_at=now
redis.call('HSET',key,'state',cjson.encode(state))
if state.phase~='paused' and state.phase~='recovering' then redis.call('EXPIRE',key,7200) else redis.call('EXPIRE',key,2592000) end
if previous~=state.phase then
 local event={model=model,phase=state.phase,reason=state.reason,samples=state.samples,success=state.success,bad_since=state.bad_since,paused_at=state.paused_at,next_probe_at=state.next_probe_at,probe_successes=state.probe_successes,updated_at=now}
 redis.call('LPUSH',events,cjson.encode(event));redis.call('LTRIM',events,0,999);redis.call('EXPIRE',events,2592000)
end
return 1
`

func (c *gatewayCache) DispatchState(ctx context.Context, p service.AccountDispatchPolicy, model string) (service.AccountDispatchState, error) {
	key, _ := dispatchKeys(p, model)
	raw, err := c.rdb.HGet(ctx, key, "state").Result()
	if err == redis.Nil {
		return service.AccountDispatchState{Phase: "warming", Reason: "等待有效样本"}, nil
	}
	if err != nil {
		return service.AccountDispatchState{}, err
	}
	var state service.AccountDispatchState
	err = json.Unmarshal([]byte(raw), &state)
	return state, err
}
func (c *gatewayCache) observeDispatch(ctx context.Context, p service.AccountDispatchPolicy, model, kind string, success bool) error {
	key, events := dispatchKeys(p, model)
	raw, err := json.Marshal(p.Health)
	if err != nil {
		return err
	}
	good := "0"
	if success {
		good = "1"
	}
	return c.rdb.Eval(ctx, dispatchObserveLua, []string{key, events}, time.Now().Unix(), string(raw), model, kind, good).Err()
}
func (c *gatewayCache) ObserveDispatchAttempt(ctx context.Context, p service.AccountDispatchPolicy, model string, success bool) error {
	return c.observeDispatch(ctx, p, model, "real", success)
}
func (c *gatewayCache) ObserveDispatchProbe(ctx context.Context, p service.AccountDispatchPolicy, model string, success bool) error {
	return c.observeDispatch(ctx, p, model, "probe", success)
}
func (c *gatewayCache) ClaimDispatchProbe(ctx context.Context, p service.AccountDispatchPolicy, model string) (bool, error) {
	key, _ := dispatchKeys(p, model)
	return c.rdb.SetNX(ctx, key+":probe", time.Now().UnixNano(), 60*time.Second).Result()
}
func (c *gatewayCache) DispatchEvents(ctx context.Context, p service.AccountDispatchPolicy) ([]service.AccountDispatchEvent, error) {
	_, key := dispatchKeys(p, "")
	rows, err := c.rdb.LRange(ctx, key, 0, 99).Result()
	if err != nil {
		return nil, err
	}
	out := make([]service.AccountDispatchEvent, 0, len(rows))
	for _, raw := range rows {
		var v service.AccountDispatchEvent
		if err = json.Unmarshal([]byte(raw), &v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

func (r *settingRepository) ListAccountDispatchPolicies(ctx context.Context) ([]service.AccountDispatchPolicy, error) {
	rows, err := r.client.Setting.Query().Where(setting.Or(setting.KeyHasPrefix("hongai_account_dispatch_v1_"), setting.KeyHasPrefix("hongai_user_account_dispatch_v1_"), setting.KeyHasPrefix("hongai_group_dispatch_v1_"))).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]service.AccountDispatchPolicy, 0, len(rows))
	for _, row := range rows {
		var p service.AccountDispatchPolicy
		if err = json.Unmarshal([]byte(row.Value), &p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}
