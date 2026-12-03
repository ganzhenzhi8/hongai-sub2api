package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	_ "time/tzdata"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	accountDispatchPrefix = "hongai_account_dispatch_v1_"
	groupDispatchPrefix   = "hongai_group_dispatch_v1_"
	dispatchTargetAccount = "account"
	dispatchTargetGroup   = "group"
)

type AccountDispatchWindow struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

type AccountDispatchSchedule struct {
	Enabled  bool                    `json:"enabled"`
	Timezone string                  `json:"timezone"`
	Start    string                  `json:"start"`
	End      string                  `json:"end"`
	Windows  []AccountDispatchWindow `json:"windows,omitempty"`
	Weekdays []int                   `json:"weekdays,omitempty"` // 0=Sunday .. 6=Saturday; empty = every day
}
type AccountDispatchHealth struct {
	Mode                  string   `json:"mode"` // off / observe / active
	Models                []string `json:"models"`
	WindowMinutes         int      `json:"window_minutes"`
	MinSamples            int      `json:"min_samples"`
	MinSuccessRate        float64  `json:"min_success_rate"`
	RecoverMinSuccessRate float64  `json:"recover_min_success_rate"`
	BadSeconds            int      `json:"bad_seconds"`
	CooldownSeconds        int      `json:"cooldown_seconds"`
	RecoveryProbes        int      `json:"recovery_probes"`
	RecoveryAPIMode       string   `json:"recovery_api_mode"`
}
type AccountDispatchPolicy struct {
	AccountID        int64                   `json:"account_id"`
	GroupID          int64                   `json:"group_id,omitempty"`
	UserID           int64                   `json:"user_id,omitempty"`
	TargetType       string                  `json:"target_type,omitempty"` // account (default) | group
	TargetGroupID    int64                   `json:"target_group_id,omitempty"`
	IncludeDedicated bool                    `json:"include_dedicated,omitempty"`
	Revision         int64                   `json:"revision"`
	Schedule         AccountDispatchSchedule `json:"schedule"`
	Health           AccountDispatchHealth   `json:"health"`
	UpdatedAt        time.Time               `json:"updated_at"`
}
type AccountDispatchState struct {
	Phase          string `json:"phase"`
	Reason         string `json:"reason"`
	Samples        int64  `json:"samples"`
	Success        int64  `json:"success"`
	BadSince       int64  `json:"bad_since"`
	PausedAt       int64  `json:"paused_at"`
	NextProbeAt    int64  `json:"next_probe_at"`
	ProbeSuccesses int    `json:"probe_successes"`
	UpdatedAt      int64  `json:"updated_at"`
}
type AccountDispatchView struct {
	Policy           AccountDispatchPolicy           `json:"policy"`
	States           map[string]AccountDispatchState `json:"states"`
	ScheduleAllowed  bool                            `json:"schedule_allowed"`
	Events           []AccountDispatchEvent          `json:"events"`
	RuntimeAvailable bool                            `json:"runtime_available"`
}
type AccountDispatchEvent struct {
	Model string `json:"model"`
	AccountDispatchState
}

// Implemented by the existing shared gateway cache. No credentials are stored.
type AccountDispatchRuntime interface {
	DispatchState(context.Context, AccountDispatchPolicy, string) (AccountDispatchState, error)
	ObserveDispatchAttempt(context.Context, AccountDispatchPolicy, string, bool) error
	ObserveDispatchProbe(context.Context, AccountDispatchPolicy, string, bool) error
	ClaimDispatchProbe(context.Context, AccountDispatchPolicy, string) (bool, error)
	DispatchEvents(context.Context, AccountDispatchPolicy) ([]AccountDispatchEvent, error)
}
type dispatchPolicyCache struct {
	policy  AccountDispatchPolicy
	expires time.Time
}

func defaultAccountDispatchPolicy(id int64) AccountDispatchPolicy {
	return AccountDispatchPolicy{
		AccountID:  id,
		TargetType: dispatchTargetAccount,
		Schedule:   AccountDispatchSchedule{Timezone: "Asia/Shanghai", Start: "08:00", End: "02:00"},
		Health: AccountDispatchHealth{
			Mode: "off", Models: []string{}, WindowMinutes: 5, MinSamples: 50,
			MinSuccessRate: 85, RecoverMinSuccessRate: 90, BadSeconds: 120,
			CooldownSeconds: 300, RecoveryProbes: 3, RecoveryAPIMode: MonitorAPIModeResponses,
		},
	}
}
func defaultGroupDispatchPolicy(groupID int64) AccountDispatchPolicy {
	p := defaultAccountDispatchPolicy(0)
	p.TargetType = dispatchTargetGroup
	p.TargetGroupID = groupID
	return p
}
func effectiveRecoverMinSuccessRate(h AccountDispatchHealth) float64 {
	if h.RecoverMinSuccessRate > 0 {
		return h.RecoverMinSuccessRate
	}
	v := h.MinSuccessRate + 5
	if v >= 100 {
		v = 99.9
	}
	return v
}
func normalizeDispatchTarget(p *AccountDispatchPolicy) {
	if p.TargetType == "" {
		if p.TargetGroupID > 0 && p.AccountID == 0 && p.GroupID == 0 && p.UserID == 0 {
			p.TargetType = dispatchTargetGroup
		} else {
			p.TargetType = dispatchTargetAccount
		}
	}
}
func scheduleWindows(s AccountDispatchSchedule) []AccountDispatchWindow {
	if len(s.Windows) > 0 {
		return s.Windows
	}
	if s.Start != "" || s.End != "" {
		return []AccountDispatchWindow{{Start: s.Start, End: s.End}}
	}
	return nil
}
func minuteInWindow(minute, start, end int) bool {
	if start == end {
		return false
	}
	if start < end {
		return minute >= start && minute < end
	}
	return minute >= start || minute < end
}
func weekdayAllowed(weekdays []int, weekday time.Weekday) bool {
	if len(weekdays) == 0 {
		return true
	}
	w := int(weekday)
	for _, d := range weekdays {
		if d == w {
			return true
		}
	}
	return false
}
func accountDispatchGroupIDs(account *Account) []int64 {
	if account == nil {
		return nil
	}
	seen := map[int64]bool{}
	out := make([]int64, 0, len(account.GroupIDs)+len(account.AccountGroups))
	for _, id := range account.GroupIDs {
		if id > 0 && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	for _, ag := range account.AccountGroups {
		if ag.GroupID > 0 && !seen[ag.GroupID] {
			seen[ag.GroupID] = true
			out = append(out, ag.GroupID)
		}
	}
	return out
}
func memberPolicy(p AccountDispatchPolicy, accountID int64) AccountDispatchPolicy {
	out := p
	out.AccountID = accountID
	return out
}
func clockMinutes(v string) (int, error) {
	if len(v) != 5 || v[2] != ':' {
		return 0, fmt.Errorf("时间格式应为 HH:mm")
	}
	h, e := strconv.Atoi(v[:2])
	if e != nil || h < 0 || h > 23 {
		return 0, fmt.Errorf("小时无效")
	}
	m, e := strconv.Atoi(v[3:])
	if e != nil || m < 0 || m > 59 {
		return 0, fmt.Errorf("分钟无效")
	}
	return h*60 + m, nil
}
func (p AccountDispatchPolicy) AllowsTime(now time.Time) bool {
	if !p.Schedule.Enabled {
		return true
	}
	zone, e := time.LoadLocation(p.Schedule.Timezone)
	if e != nil {
		return false
	}
	local := now.In(zone)
	if !weekdayAllowed(p.Schedule.Weekdays, local.Weekday()) {
		return false
	}
	windows := scheduleWindows(p.Schedule)
	if len(windows) == 0 {
		return false
	}
	minute := local.Hour()*60 + local.Minute()
	for _, w := range windows {
		start, e1 := clockMinutes(w.Start)
		end, e2 := clockMinutes(w.End)
		if e1 != nil || e2 != nil {
			return false
		}
		if minuteInWindow(minute, start, end) {
			return true
		}
	}
	return false
}
func validateAccountDispatchPolicy(p AccountDispatchPolicy) error {
	bad := func(msg string) error { return infraerrors.BadRequest("ACCOUNT_DISPATCH_INVALID", msg) }
	normalizeDispatchTarget(&p)
	isGroup := p.TargetType == dispatchTargetGroup
	isUserScoped := p.GroupID > 0 || p.UserID > 0
	if p.TargetType != dispatchTargetAccount && p.TargetType != dispatchTargetGroup {
		return bad("规则作用对象无效")
	}
	if isGroup {
		if p.AccountID != 0 || p.TargetGroupID <= 0 || isUserScoped {
			return bad("分组规则范围无效")
		}
	} else {
		if p.AccountID <= 0 || p.TargetGroupID != 0 {
			return bad("账号或版本无效")
		}
		if p.GroupID < 0 || p.UserID < 0 || (p.GroupID == 0) != (p.UserID == 0) {
			return bad("用户专属规则范围无效")
		}
	}
	if p.Revision < 0 {
		return bad("账号或版本无效")
	}
	if _, err := time.LoadLocation(p.Schedule.Timezone); err != nil {
		return bad("时区无效")
	}
	windows := scheduleWindows(p.Schedule)
	if p.Schedule.Enabled {
		if len(windows) == 0 || len(windows) > 8 {
			return bad("请配置1至8个开放时段")
		}
		for _, w := range windows {
			start, e := clockMinutes(w.Start)
			if e != nil {
				return bad(e.Error())
			}
			end, e := clockMinutes(w.End)
			if e != nil {
				return bad(e.Error())
			}
			if start == end {
				return bad("开始和停止时间不能相同；全天使用请关闭定时规则")
			}
		}
	} else {
		for _, w := range windows {
			if _, e := clockMinutes(w.Start); e != nil {
				return bad(e.Error())
			}
			if _, e := clockMinutes(w.End); e != nil {
				return bad(e.Error())
			}
		}
	}
	seenDay := map[int]bool{}
	for _, d := range p.Schedule.Weekdays {
		if d < 0 || d > 6 || seenDay[d] {
			return bad("星期几设置无效（0=周日到6=周六，不可重复）")
		}
		seenDay[d] = true
	}
	h := p.Health
	if h.RecoveryAPIMode != MonitorAPIModeResponses && h.RecoveryAPIMode != MonitorAPIModeChatCompletions {
		return bad("请选择恢复检测的接口协议")
	}
	if h.Mode != "off" && h.Mode != "observe" && h.Mode != "active" {
		return bad("自动规则模式无效")
	}
	recoverRate := effectiveRecoverMinSuccessRate(h)
	if h.WindowMinutes < 1 || h.WindowMinutes > 60 || h.MinSamples < 10 || h.MinSamples > 100000 || math.IsNaN(h.MinSuccessRate) || math.IsInf(h.MinSuccessRate, 0) || h.MinSuccessRate <= 0 || h.MinSuccessRate >= 100 || math.IsNaN(recoverRate) || math.IsInf(recoverRate, 0) || recoverRate <= 0 || recoverRate >= 100 || recoverRate < h.MinSuccessRate || h.BadSeconds < 30 || h.BadSeconds > 3600 || h.CooldownSeconds < 60 || h.CooldownSeconds > 86400 || h.RecoveryProbes < 2 || h.RecoveryProbes > 10 {
		return bad("成功率规则参数超出范围")
	}
	if len(h.Models) > 20 || (h.Mode != "off" && len(h.Models) == 0) {
		return bad("请选择1至20个要控制的模型")
	}
	seen := map[string]bool{}
	for _, m := range h.Models {
		if strings.TrimSpace(m) != m || m == "" || len(m) > 200 || strings.ContainsAny(m, "*?\r\n") || seen[m] {
			return bad("请填写不重复的完整模型名，不支持通配符")
		}
		seen[m] = true
	}
	return nil
}
func (s *SettingService) dispatchRuntime() AccountDispatchRuntime {
	if s == nil || s.routingGateway == nil {
		return nil
	}
	v, _ := s.routingGateway.cache.(AccountDispatchRuntime)
	return v
}
func accountDispatchStorageKey(p AccountDispatchPolicy) string {
	normalizeDispatchTarget(&p)
	if p.TargetType == dispatchTargetGroup && p.TargetGroupID > 0 {
		return groupDispatchPrefix + strconv.FormatInt(p.TargetGroupID, 10)
	}
	if p.GroupID > 0 && p.UserID > 0 {
		return fmt.Sprintf("hongai_user_account_dispatch_v1_%d_%d_%d", p.GroupID, p.UserID, p.AccountID)
	}
	return accountDispatchPrefix + strconv.FormatInt(p.AccountID, 10)
}

func (s *SettingService) readAccountDispatchPolicy(ctx context.Context, id int64) (AccountDispatchPolicy, string, error) {
	return s.readScopedAccountDispatchPolicy(ctx, id, 0, 0)
}

func (s *SettingService) readScopedAccountDispatchPolicy(ctx context.Context, id, groupID, userID int64) (AccountDispatchPolicy, string, error) {
	p := defaultAccountDispatchPolicy(id)
	p.GroupID, p.UserID = groupID, userID
	raw, e := s.settingRepo.GetValue(ctx, accountDispatchStorageKey(p))
	if errors.Is(e, ErrSettingNotFound) {
		return p, "", nil
	}
	if e != nil {
		return p, "", e
	}
	if e = json.Unmarshal([]byte(raw), &p); e != nil {
		return p, raw, e
	}
	normalizeDispatchTarget(&p)
	if p.Health.RecoverMinSuccessRate == 0 {
		p.Health.RecoverMinSuccessRate = effectiveRecoverMinSuccessRate(p.Health)
	}
	if p.AccountID != id || p.GroupID != groupID || p.UserID != userID {
		return p, raw, fmt.Errorf("account policy ID mismatch")
	}
	return p, raw, validateAccountDispatchPolicy(p)
}
func (s *SettingService) runtimeAccountDispatchPolicy(ctx context.Context, id int64) AccountDispatchPolicy {
	return s.runtimeScopedAccountDispatchPolicy(ctx, id, 0, 0)
}

func (s *SettingService) runtimeScopedAccountDispatchPolicy(ctx context.Context, id, groupID, userID int64) AccountDispatchPolicy {
	fallback := defaultAccountDispatchPolicy(id)
	fallback.GroupID, fallback.UserID = groupID, userID
	key := accountDispatchStorageKey(fallback)
	if s == nil || s.settingRepo == nil {
		return fallback
	}
	if v, ok := s.accountDispatchPolicies.Load(key); ok && time.Now().Before(v.(*dispatchPolicyCache).expires) {
		return v.(*dispatchPolicyCache).policy
	}
	v, _, _ := s.accountDispatchSF.Do(key, func() (any, error) {
		readCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 500*time.Millisecond)
		defer cancel()
		p, _, err := s.readScopedAccountDispatchPolicy(readCtx, id, groupID, userID)
		if err != nil {
			if old, ok := s.accountDispatchPolicies.Load(key); ok {
				return old.(*dispatchPolicyCache).policy, nil
			}
			return fallback, nil
		}
		s.cacheAccountDispatchPolicy(p)
		return p, nil
	})
	return v.(AccountDispatchPolicy)
}
func (s *SettingService) readGroupDispatchPolicy(ctx context.Context, groupID int64) (AccountDispatchPolicy, string, error) {
	p := defaultGroupDispatchPolicy(groupID)
	raw, e := s.settingRepo.GetValue(ctx, accountDispatchStorageKey(p))
	if errors.Is(e, ErrSettingNotFound) {
		return p, "", nil
	}
	if e != nil {
		return p, "", e
	}
	if e = json.Unmarshal([]byte(raw), &p); e != nil {
		return p, raw, e
	}
	normalizeDispatchTarget(&p)
	if p.Health.RecoverMinSuccessRate == 0 {
		p.Health.RecoverMinSuccessRate = effectiveRecoverMinSuccessRate(p.Health)
	}
	if p.TargetType != dispatchTargetGroup || p.TargetGroupID != groupID || p.AccountID != 0 {
		return p, raw, fmt.Errorf("group policy ID mismatch")
	}
	return p, raw, validateAccountDispatchPolicy(p)
}

func (s *SettingService) runtimeGroupDispatchPolicy(ctx context.Context, groupID int64) AccountDispatchPolicy {
	fallback := defaultGroupDispatchPolicy(groupID)
	key := accountDispatchStorageKey(fallback)
	if s == nil || s.settingRepo == nil || groupID <= 0 {
		return fallback
	}
	if v, ok := s.accountDispatchPolicies.Load(key); ok && time.Now().Before(v.(*dispatchPolicyCache).expires) {
		return v.(*dispatchPolicyCache).policy
	}
	v, _, _ := s.accountDispatchSF.Do(key, func() (any, error) {
		readCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 500*time.Millisecond)
		defer cancel()
		p, _, err := s.readGroupDispatchPolicy(readCtx, groupID)
		if err != nil {
			if old, ok := s.accountDispatchPolicies.Load(key); ok {
				return old.(*dispatchPolicyCache).policy, nil
			}
			return fallback, nil
		}
		s.cacheAccountDispatchPolicy(p)
		return p, nil
	})
	return v.(AccountDispatchPolicy)
}

func (s *SettingService) cacheAccountDispatchPolicy(p AccountDispatchPolicy) {
	key := accountDispatchStorageKey(p)
	for {
		old, exists := s.accountDispatchPolicies.Load(key)
		next := &dispatchPolicyCache{p, time.Now().Add(30 * time.Second)}
		if !exists {
			if _, loaded := s.accountDispatchPolicies.LoadOrStore(key, next); !loaded {
				return
			}
			continue
		}
		if old.(*dispatchPolicyCache).policy.Revision > p.Revision {
			return
		}
		if s.accountDispatchPolicies.CompareAndSwap(key, old, next) {
			return
		}
	}
}
func (s *SettingService) GetAccountDispatchPolicy(ctx context.Context, id int64) (*AccountDispatchView, error) {
	if s.routingGateway == nil {
		return nil, fmt.Errorf("gateway unavailable")
	}
	if _, err := s.routingGateway.accountRepo.GetByID(ctx, id); err != nil {
		return nil, err
	}
	p, _, err := s.readAccountDispatchPolicy(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.accountDispatchView(ctx, p), nil
}

func (s *SettingService) GetGroupDispatchPolicy(ctx context.Context, groupID int64) (*AccountDispatchView, error) {
	if groupID <= 0 {
		return nil, infraerrors.BadRequest("ACCOUNT_DISPATCH_GROUP", "分组无效")
	}
	if s.routingGateway == nil {
		return nil, fmt.Errorf("gateway unavailable")
	}
	if s.userUpstreamRouting != nil {
		if err := s.userUpstreamRouting.validateGroup(ctx, groupID); err != nil {
			return nil, err
		}
	}
	p, _, err := s.readGroupDispatchPolicy(ctx, groupID)
	if err != nil {
		return nil, err
	}
	return s.accountDispatchView(ctx, p), nil
}

func (s *SettingService) accountDispatchView(ctx context.Context, p AccountDispatchPolicy) *AccountDispatchView {
	view := &AccountDispatchView{Policy: p, States: map[string]AccountDispatchState{}, Events: []AccountDispatchEvent{}, ScheduleAllowed: p.AllowsTime(time.Now())}
	rt := s.dispatchRuntime()
	if rt == nil {
		return view
	}
	view.RuntimeAvailable = true
	normalizeDispatchTarget(&p)
	if p.TargetType == dispatchTargetGroup && p.AccountID == 0 {
		// Group rule status is schedule-level here; per-member counters live under member AccountID.
		view.Events, _ = rt.DispatchEvents(ctx, p)
		return view
	}
	for _, model := range p.Health.Models {
		state, err := rt.DispatchState(ctx, p, model)
		if err != nil {
			view.RuntimeAvailable = false
			return view
		}
		view.States[model] = state
	}
	var err error
	view.Events, err = rt.DispatchEvents(ctx, p)
	if err != nil {
		view.RuntimeAvailable = false
		view.Events = []AccountDispatchEvent{}
	}
	return view
}
func (s *SettingService) SaveAccountDispatchPolicy(ctx context.Context, p AccountDispatchPolicy) (*AccountDispatchView, error) {
	normalizeDispatchTarget(&p)
	if p.Health.RecoverMinSuccessRate == 0 {
		p.Health.RecoverMinSuccessRate = effectiveRecoverMinSuccessRate(p.Health)
	}
	if err := validateAccountDispatchPolicy(p); err != nil {
		return nil, err
	}
	if p.TargetType == dispatchTargetGroup {
		return s.saveGroupDispatchPolicy(ctx, p)
	}
	if p.GroupID > 0 {
		if err := s.validateUserAccountDispatchScope(ctx, p.AccountID, p.GroupID, p.UserID); err != nil {
			return nil, err
		}
	}
	if s.routingGateway == nil {
		return nil, fmt.Errorf("gateway unavailable")
	}
	account, err := s.routingGateway.accountRepo.GetByID(ctx, p.AccountID)
	if err != nil {
		return nil, err
	}
	if account.Platform != PlatformOpenAI || account.Type != AccountTypeAPIKey || account.IsShadow() {
		return nil, infraerrors.BadRequest("ACCOUNT_DISPATCH_PLATFORM", "当前规则适用于 OpenAI API Key 文本上游账号")
	}
	if p.Health.Mode == "active" && account.ProxyID != nil {
		return nil, infraerrors.BadRequest("ACCOUNT_DISPATCH_PROXY", "带代理的账号目前支持定时和仅观察，不支持自动暂停与直连恢复检测")
	}
	if p.Health.Mode != "off" && s.dispatchRuntime() == nil {
		return nil, fmt.Errorf("shared dispatch runtime unavailable")
	}
	mappedModels := map[string]bool{}
	for _, model := range p.Health.Models {
		if !account.IsModelSupported(model) {
			return nil, infraerrors.BadRequest("ACCOUNT_DISPATCH_MODEL", "账号不支持所选模型")
		}
		mapped := account.GetMappedModel(model)
		if mappedModels[mapped] {
			return nil, infraerrors.BadRequest("ACCOUNT_DISPATCH_MODEL", "多个模型映射到同一上游模型，请只配置其中一个")
		}
		mappedModels[mapped] = true
	}
	before, raw, err := s.readScopedAccountDispatchPolicy(ctx, p.AccountID, p.GroupID, p.UserID)
	if err != nil {
		return nil, err
	}
	if before.Revision != p.Revision {
		return nil, ErrGroupRoutingPolicyConflict
	}
	cas, ok := s.settingRepo.(groupRoutingPolicyCAS)
	if !ok {
		return nil, fmt.Errorf("atomic policy storage unavailable")
	}
	p.Revision++
	p.UpdatedAt = time.Now().UTC()
	next, _ := json.Marshal(p)
	ok, err = cas.CompareAndSwapGroupRoutingPolicy(ctx, accountDispatchStorageKey(p), raw, string(next))
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrGroupRoutingPolicyConflict
	}
	s.cacheAccountDispatchPolicy(p)
	return s.accountDispatchView(ctx, p), nil
}
func (s *SettingService) saveGroupDispatchPolicy(ctx context.Context, p AccountDispatchPolicy) (*AccountDispatchView, error) {
	if s.userUpstreamRouting != nil {
		if err := s.userUpstreamRouting.validateGroup(ctx, p.TargetGroupID); err != nil {
			return nil, err
		}
	}
	if p.Health.Mode != "off" && s.dispatchRuntime() == nil {
		return nil, fmt.Errorf("shared dispatch runtime unavailable")
	}
	before, raw, err := s.readGroupDispatchPolicy(ctx, p.TargetGroupID)
	if err != nil {
		return nil, err
	}
	if before.Revision != p.Revision {
		return nil, ErrGroupRoutingPolicyConflict
	}
	cas, ok := s.settingRepo.(groupRoutingPolicyCAS)
	if !ok {
		return nil, fmt.Errorf("atomic policy storage unavailable")
	}
	p.AccountID = 0
	p.GroupID = 0
	p.UserID = 0
	p.TargetType = dispatchTargetGroup
	p.Revision++
	p.UpdatedAt = time.Now().UTC()
	next, _ := json.Marshal(p)
	ok, err = cas.CompareAndSwapGroupRoutingPolicy(ctx, accountDispatchStorageKey(p), raw, string(next))
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrGroupRoutingPolicyConflict
	}
	s.cacheAccountDispatchPolicy(p)
	return s.accountDispatchView(ctx, p), nil
}

func (s *SettingService) accountDispatchBlocked(account *Account, model string) bool {
	if s == nil || account == nil || account.Platform != PlatformOpenAI || account.Type != AccountTypeAPIKey {
		return false
	}
	p := s.runtimeAccountDispatchPolicy(context.Background(), account.ID)
	if s.dispatchPolicyBlocked(p, account, model) {
		return true
	}
	for _, gid := range accountDispatchGroupIDs(account) {
		gp := s.runtimeGroupDispatchPolicy(context.Background(), gid)
		if s.dispatchPolicyBlocked(memberPolicy(gp, account.ID), account, model) {
			return true
		}
	}
	return false
}

func (s *SettingService) accountDispatchBlockedForRequest(ctx context.Context, account *Account, model string) bool {
	if s.accountDispatchBlocked(account, model) {
		return true
	}
	r := userUpstreamRouteFromContext(ctx)
	if s == nil || r == nil || account == nil || !r.allowed[account.ID] {
		return false
	}
	p := s.runtimeScopedAccountDispatchPolicy(ctx, account.ID, r.route.GroupID, r.route.UserID)
	if s.dispatchPolicyBlocked(p, account, model) {
		return true
	}
	gp := s.runtimeGroupDispatchPolicy(ctx, r.route.GroupID)
	if gp.Health.Mode == "off" && !gp.Schedule.Enabled {
		return false
	}
	if gp.IncludeDedicated || containsInt64(accountDispatchGroupIDs(account), r.route.GroupID) {
		return s.dispatchPolicyBlocked(memberPolicy(gp, account.ID), account, model)
	}
	return false
}

func (s *SettingService) dispatchPolicyBlocked(p AccountDispatchPolicy, account *Account, model string) bool {
	normalizeDispatchTarget(&p)
	if p.TargetType == dispatchTargetGroup {
		if p.TargetGroupID <= 0 || account == nil {
			return false
		}
		if p.Health.Mode == "off" && !p.Schedule.Enabled {
			return false
		}
	}
	if !p.AllowsTime(time.Now()) {
		return true
	}
	model = dispatchPolicyModel(p, account, model)
	if p.Health.Mode != "active" || model == "" {
		return false
	}
	// Keep existing proxy restriction: active pause does not apply to proxied accounts.
	if account != nil && account.ProxyID != nil {
		return false
	}
	rt := s.dispatchRuntime()
	if rt == nil {
		return false
	}
	key := fmt.Sprintf("%s:%d:%s", accountDispatchStorageKey(p), p.Revision, model)
	if p.TargetType == dispatchTargetGroup {
		key = fmt.Sprintf("%s:%d:%d:%s", accountDispatchStorageKey(p), p.AccountID, p.Revision, model)
	}
	if v, ok := s.accountDispatchStates.Load(key); ok && time.Now().Before(v.(dispatchRuntimeCache).expires) {
		return v.(dispatchRuntimeCache).blocked
	}
	ctx, cancel := context.WithTimeout(context.Background(), 75*time.Millisecond)
	defer cancel()
	state, err := rt.DispatchState(ctx, p, model)
	if err != nil {
		if v, ok := s.accountDispatchStates.Load(key); ok {
			return v.(dispatchRuntimeCache).blocked
		}
		return false
	}
	blocked := state.Phase == "paused" || state.Phase == "recovering"
	s.accountDispatchStates.Store(key, dispatchRuntimeCache{blocked, time.Now().Add(time.Second)})
	if state.UpdatedAt%60 == 0 {
		s.accountDispatchStates.Range(func(k, v any) bool {
			if time.Since(v.(dispatchRuntimeCache).expires) > time.Minute {
				s.accountDispatchStates.Delete(k)
			}
			return true
		})
	}
	return blocked
}

type dispatchRuntimeCache struct {
	blocked bool
	expires time.Time
}

func dispatchModelIncluded(p AccountDispatchPolicy, model string) bool {
	for _, m := range p.Health.Models {
		if m == model {
			return true
		}
	}
	return false
}

// Scheduler results use actual upstream model names; admissions use public names.
// Resolve both to the configured rule, including aliases with the same mapping.
func dispatchPolicyModel(p AccountDispatchPolicy, a *Account, model string) string {
	for _, configured := range p.Health.Models {
		if configured == model || (a != nil && a.GetMappedModel(configured) == a.GetMappedModel(model)) {
			return configured
		}
	}
	return ""
}
func (s *SettingService) observeAccountDispatch(account *Account, model string, success bool, err error, requestCtx context.Context) {
	if s == nil || account == nil || account.Platform != PlatformOpenAI || account.Type != AccountTypeAPIKey {
		return
	}
	if requestCtx != nil && requestCtx.Err() != nil {
		return
	}
	if !success && !shouldRecordGroupRoutingFailure(err) {
		return
	}
	p := s.runtimeAccountDispatchPolicy(context.Background(), account.ID)
	s.observeDispatchPolicy(p, account, model, success)
	for _, gid := range accountDispatchGroupIDs(account) {
		gp := s.runtimeGroupDispatchPolicy(context.Background(), gid)
		if gp.Health.Mode == "off" {
			continue
		}
		s.observeDispatchPolicy(memberPolicy(gp, account.ID), account, model, success)
	}
	if requestCtx != nil {
		if r := userUpstreamRouteFromContext(requestCtx); r != nil && r.allowed[account.ID] {
			p = s.runtimeScopedAccountDispatchPolicy(requestCtx, account.ID, r.route.GroupID, r.route.UserID)
			s.observeDispatchPolicy(p, account, model, success)
			gp := s.runtimeGroupDispatchPolicy(requestCtx, r.route.GroupID)
			if gp.Health.Mode != "off" && gp.IncludeDedicated && !containsInt64(accountDispatchGroupIDs(account), r.route.GroupID) {
				s.observeDispatchPolicy(memberPolicy(gp, account.ID), account, model, success)
			}
		}
	}
}

func (s *SettingService) observeDispatchPolicy(p AccountDispatchPolicy, account *Account, model string, success bool) {
	model = dispatchPolicyModel(p, account, model)
	if p.Health.Mode == "off" || model == "" {
		return
	}
	if rt := s.dispatchRuntime(); rt != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 75*time.Millisecond)
		defer cancel()
		_ = rt.ObserveDispatchAttempt(ctx, p, model, success)
	}
}

// Called only by the elected/background-active monitor runner. Shared claims
// prevent duplicate probes even if another process overlaps during a rollout.
func (s *SettingService) runAccountDispatchRecovery(ctx context.Context) {
	if s == nil || s.routingGateway == nil || s.dispatchRuntime() == nil {
		return
	}
	repo, ok := s.settingRepo.(interface {
		ListAccountDispatchPolicies(context.Context) ([]AccountDispatchPolicy, error)
	})
	if !ok {
		return
	}
	policies, err := repo.ListAccountDispatchPolicies(ctx)
	if err != nil {
		return
	}
	type recoveryJob struct {
		policy AccountDispatchPolicy
		model  string
		due    int64
	}
	jobs := []recoveryJob{}
	for _, p := range policies {
		if ctx.Err() != nil {
			return
		}
		normalizeDispatchTarget(&p)
		if validateAccountDispatchPolicy(p) != nil || p.Health.Mode != "active" || !p.AllowsTime(time.Now()) {
			continue
		}
		if p.GroupID > 0 && !s.userAccountDispatchScopeEnabled(ctx, p) {
			continue
		}
		targets := []AccountDispatchPolicy{p}
		if p.TargetType == dispatchTargetGroup {
			targets = s.expandGroupDispatchMembers(ctx, p)
		}
		for _, tp := range targets {
			for _, model := range tp.Health.Models {
				rt := s.dispatchRuntime()
				state, err := rt.DispatchState(ctx, tp, model)
				if err != nil || (state.Phase != "paused" && state.Phase != "recovering") || state.NextProbeAt > time.Now().Unix() {
					continue
				}
				// Prefer real-traffic recovery: skip paid probe when the window already has samples.
				if state.Samples >= int64(tp.Health.MinSamples) {
					continue
				}
				jobs = append(jobs, recoveryJob{tp, model, state.NextProbeAt})
			}
		}
	}
	sort.SliceStable(jobs, func(i, j int) bool { return jobs[i].due < jobs[j].due })
	queue := make(chan recoveryJob)
	var workers sync.WaitGroup
	for i := 0; i < 4; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for job := range queue {
				if ctx.Err() != nil {
					continue
				}
				p, model := job.policy, job.model
				normalizeDispatchTarget(&p)
				var fresh AccountDispatchPolicy
				var readErr error
				if p.TargetType == dispatchTargetGroup {
					var base AccountDispatchPolicy
					base, _, readErr = s.readGroupDispatchPolicy(ctx, p.TargetGroupID)
					if readErr == nil {
						fresh = memberPolicy(base, p.AccountID)
					}
				} else {
					fresh, _, readErr = s.readScopedAccountDispatchPolicy(ctx, p.AccountID, p.GroupID, p.UserID)
				}
				if readErr != nil || fresh.Revision != p.Revision || (p.GroupID > 0 && !s.userAccountDispatchScopeEnabled(ctx, p)) {
					continue
				}
				account, e := s.routingGateway.accountRepo.GetByID(ctx, p.AccountID)
				if e != nil || account == nil || account.ProxyID != nil || !account.IsSchedulable() || !p.AllowsTime(time.Now()) {
					continue
				}
				if st, err := s.dispatchRuntime().DispatchState(ctx, p, model); err == nil && st.Samples >= int64(p.Health.MinSamples) {
					continue
				}
				claimed, e := s.dispatchRuntime().ClaimDispatchProbe(ctx, p, model)
				if e != nil || !claimed {
					continue
				}
				probeCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
				result := runCheckForModel(probeCtx, account.Platform, account.GetOpenAIBaseURL(), account.GetCredential("api_key"), account.GetMappedModel(model), &CheckOptions{MeasureStream: true, APIMode: p.Health.RecoveryAPIMode})
				cancel()
				if ctx.Err() == nil {
					_ = s.dispatchRuntime().ObserveDispatchProbe(ctx, p, model, result.Status == MonitorStatusOperational || result.Status == MonitorStatusDegraded)
				}
			}
		}()
	}
	for _, job := range jobs {
		select {
		case queue <- job:
		case <-ctx.Done():
		}
	}
	close(queue)
	workers.Wait()
}

func (s *SettingService) expandGroupDispatchMembers(ctx context.Context, p AccountDispatchPolicy) []AccountDispatchPolicy {
	if s == nil || s.routingGateway == nil || p.TargetGroupID <= 0 {
		return nil
	}
	seen := map[int64]bool{}
	out := []AccountDispatchPolicy{}
	add := func(id int64) {
		if id <= 0 || seen[id] {
			return
		}
		account, err := s.routingGateway.accountRepo.GetByID(ctx, id)
		if err != nil || account == nil || account.Platform != PlatformOpenAI || account.Type != AccountTypeAPIKey || account.IsShadow() {
			return
		}
		seen[id] = true
		out = append(out, memberPolicy(p, id))
	}
	if accounts, err := s.routingGateway.accountRepo.ListByGroup(ctx, p.TargetGroupID); err == nil {
		for _, a := range accounts {
			add(a.ID)
		}
	}
	if p.IncludeDedicated && s.userUpstreamRouting != nil {
		if rows, err := s.userUpstreamRouting.repo.ListByGroup(ctx, p.TargetGroupID); err == nil {
			for _, r := range rows {
				for _, id := range r.AccountIDs {
					add(id)
				}
			}
		}
	}
	return out
}

