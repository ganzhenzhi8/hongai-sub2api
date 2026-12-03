package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const groupRoutingPolicyPrefix = "hongai_group_routing_policy_"

// Policies are opt-in. They never change billing, account membership or hard
// scheduling gates. Observation computes an alternative but keeps the old order.
type GroupRoutingPolicy struct {
	GroupID   int64     `json:"group_id"`
	Mode      string    `json:"mode"`     // original / observe / active
	Strategy  string    `json:"strategy"` // reliability / latency / cost_balanced
	Revision  int64     `json:"revision"`
	UpdatedAt time.Time `json:"updated_at"`
}

type GroupRoutingPolicyView struct {
	GroupRoutingPolicy
	AdvancedSchedulerEnabled bool   `json:"advanced_scheduler_enabled"`
	Scope                    string `json:"scope"`
}

var ErrGroupRoutingPolicyConflict = infraerrors.Conflict("GROUP_ROUTING_POLICY_CONFLICT", "策略已被修改，请刷新后重试")
var ErrGroupRoutingPolicyInvalid = infraerrors.BadRequest("GROUP_ROUTING_POLICY_INVALID", "调度策略参数无效")

type groupRoutingPolicyCAS interface {
	CompareAndSwapGroupRoutingPolicy(context.Context, string, string, string) (bool, error)
}

type groupRoutingPolicyCacheEntry struct {
	policy  GroupRoutingPolicy
	expires time.Time
}

func defaultGroupRoutingPolicy(groupID int64) GroupRoutingPolicy {
	return GroupRoutingPolicy{GroupID: groupID, Mode: "original", Strategy: "reliability"}
}

func validateGroupRoutingPolicy(p GroupRoutingPolicy) error {
	if p.GroupID <= 0 || p.Revision < 0 {
		return ErrGroupRoutingPolicyInvalid
	}
	if p.Mode != "original" && p.Mode != "observe" && p.Mode != "active" {
		return ErrGroupRoutingPolicyInvalid
	}
	if p.Strategy != "reliability" && p.Strategy != "latency" && p.Strategy != "cost_balanced" {
		return ErrGroupRoutingPolicyInvalid
	}
	return nil
}

func (s *SettingService) readGroupRoutingPolicy(ctx context.Context, groupID int64) (GroupRoutingPolicy, string, error) {
	p := defaultGroupRoutingPolicy(groupID)
	if s == nil || s.settingRepo == nil {
		return p, "", fmt.Errorf("routing policy repository unavailable")
	}
	raw, err := s.settingRepo.GetValue(ctx, groupRoutingPolicyPrefix+strconv.FormatInt(groupID, 10))
	if errors.Is(err, ErrSettingNotFound) {
		return p, "", nil
	}
	if err != nil {
		return p, "", err
	}
	if err = json.Unmarshal([]byte(raw), &p); err != nil {
		return p, "", err
	}
	if p.GroupID != groupID {
		return p, "", ErrGroupRoutingPolicyInvalid
	}
	return p, raw, validateGroupRoutingPolicy(p)
}

func (s *SettingService) validateRoutingGroup(ctx context.Context, id int64) error {
	if s == nil || s.defaultSubGroupReader == nil {
		return fmt.Errorf("group reader unavailable")
	}
	g, err := s.defaultSubGroupReader.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if g == nil || g.Platform != PlatformOpenAI {
		return infraerrors.BadRequest("GROUP_ROUTING_POLICY_PLATFORM", "当前仅支持 OpenAI 分组的文本调度")
	}
	return nil
}

func (s *SettingService) GetGroupRoutingPolicy(ctx context.Context, id int64) (*GroupRoutingPolicyView, error) {
	if err := s.validateRoutingGroup(ctx, id); err != nil {
		return nil, err
	}
	p, _, err := s.readGroupRoutingPolicy(ctx, id)
	if err != nil {
		return nil, err
	}
	v, err := s.settingRepo.GetValue(ctx, openAIAdvancedSchedulerSettingKey)
	if err != nil && !errors.Is(err, ErrSettingNotFound) {
		return nil, err
	}
	return &GroupRoutingPolicyView{p, v == "true", "openai_text"}, nil
}

func (s *SettingService) SaveGroupRoutingPolicy(ctx context.Context, p GroupRoutingPolicy) (*GroupRoutingPolicyView, error) {
	if err := validateGroupRoutingPolicy(p); err != nil {
		return nil, err
	}
	if err := s.validateRoutingGroup(ctx, p.GroupID); err != nil {
		return nil, err
	}
	before, raw, err := s.readGroupRoutingPolicy(ctx, p.GroupID)
	if err != nil {
		return nil, err
	}
	if before.Revision != p.Revision {
		return nil, ErrGroupRoutingPolicyConflict
	}
	advanced, err := s.settingRepo.GetValue(ctx, openAIAdvancedSchedulerSettingKey)
	if err != nil && !errors.Is(err, ErrSettingNotFound) {
		return nil, err
	}
	if p.Mode != "original" && advanced != "true" {
		return nil, infraerrors.BadRequest("GROUP_ROUTING_POLICY_SCHEDULER_OFF", "请先开启原版高级调度；本操作不会替你修改全局开关")
	}
	cas, ok := s.settingRepo.(groupRoutingPolicyCAS)
	if !ok {
		return nil, fmt.Errorf("atomic policy storage unavailable")
	}
	p.Revision++
	p.UpdatedAt = time.Now().UTC()
	next, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	ok, err = cas.CompareAndSwapGroupRoutingPolicy(ctx, groupRoutingPolicyPrefix+strconv.FormatInt(p.GroupID, 10), raw, string(next))
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrGroupRoutingPolicyConflict
	}
	s.cacheGroupRoutingPolicy(p, 5*time.Second)
	return &GroupRoutingPolicyView{p, advanced == "true", "openai_text"}, nil
}

// Cached once per group/5s, singleflight prevents request bursts hitting SQL.
// Keep the last known policy on a transient read failure. A new, unconfigured
// group falls back to original routing, so this feature cannot turn a settings
// read outage into a new gateway outage. Management GET/PUT still return errors.
func (s *SettingService) runtimeGroupRoutingPolicy(ctx context.Context, id int64) (GroupRoutingPolicy, error) {
	if v, ok := s.groupRoutingPolicyCache.Load(id); ok {
		e := v.(groupRoutingPolicyCacheEntry)
		if time.Now().Before(e.expires) {
			return e.policy, nil
		}
	}
	v, err, _ := s.groupRoutingPolicySF.Do(strconv.FormatInt(id, 10), func() (any, error) {
		if v, ok := s.groupRoutingPolicyCache.Load(id); ok {
			e := v.(groupRoutingPolicyCacheEntry)
			if time.Now().Before(e.expires) {
				return e.policy, nil
			}
		}
		readCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		p, _, err := s.readGroupRoutingPolicy(readCtx, id)
		if err != nil {
			p = defaultGroupRoutingPolicy(id)
			if old, ok := s.groupRoutingPolicyCache.Load(id); ok {
				p = old.(groupRoutingPolicyCacheEntry).policy
			}
			return s.cacheGroupRoutingPolicy(p, time.Second), nil
		}
		return s.cacheGroupRoutingPolicy(p, 5*time.Second), nil
	})
	if err != nil {
		return defaultGroupRoutingPolicy(id), err
	}
	return v.(GroupRoutingPolicy), nil
}

// A delayed read must never replace a newer successful save in this process.
func (s *SettingService) cacheGroupRoutingPolicy(p GroupRoutingPolicy, ttl time.Duration) GroupRoutingPolicy {
	for {
		next := groupRoutingPolicyCacheEntry{p, time.Now().Add(ttl)}
		old, exists := s.groupRoutingPolicyCache.Load(p.GroupID)
		if !exists {
			if _, loaded := s.groupRoutingPolicyCache.LoadOrStore(p.GroupID, next); !loaded {
				return p
			}
			continue
		}
		if old.(groupRoutingPolicyCacheEntry).policy.Revision > p.Revision {
			return old.(groupRoutingPolicyCacheEntry).policy
		}
		if s.groupRoutingPolicyCache.CompareAndSwap(p.GroupID, old, next) {
			return p
		}
	}
}
