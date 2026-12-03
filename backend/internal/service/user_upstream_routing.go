package service

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

var (
	ErrUserUpstreamRouteChanged  = errors.New("user upstream route changed; reconnect required")
	ErrUserUpstreamRouteConflict = infraerrors.Conflict("USER_UPSTREAM_ROUTE_CONFLICT", "规则已被修改，请刷新后重试")
	ErrUserUpstreamRouteInvalid  = infraerrors.BadRequest("USER_UPSTREAM_ROUTE_INVALID", "专属上游规则无效")
)

// UserUpstreamRoute changes candidate admission only. Billing/auth always use the
// original API key and group. Account IDs are deliberately NOT group memberships.
type UserUpstreamRoute struct {
	ID           int64            `json:"id"`
	GroupID      int64            `json:"group_id"`
	UserID       int64            `json:"user_id"`
	AccountIDs   []int64          `json:"account_ids"`
	Enabled      bool             `json:"enabled"`
	AllowPausedAccounts bool     `json:"allow_paused_accounts"`
	Revision     int64            `json:"revision"`
	UpdatedAt    time.Time        `json:"updated_at"`
	UserEmail    string           `json:"user_email,omitempty"`
	AccountNames map[int64]string `json:"account_names,omitempty"`
}

type UserUpstreamRouteRepository interface {
	ListByGroup(context.Context, int64) ([]UserUpstreamRoute, error)
	Put(context.Context, *UserUpstreamRoute, int64) (*UserUpstreamRoute, error)
	Delete(context.Context, int64, int64, int64) error
}

type userUpstreamRouteGroupReader interface {
	GetByID(context.Context, int64) (*Group, error)
}
type userUpstreamRouteUserReader interface {
	GetByID(context.Context, int64) (*User, error)
}
type userUpstreamRouteAccountReader interface {
	GetByIDs(context.Context, []int64) ([]*Account, error)
}

type userUpstreamRouteCache struct {
	mu      sync.Mutex
	expires time.Time
	rules   map[int64]UserUpstreamRoute
}

type UserUpstreamRoutingService struct {
	repo     UserUpstreamRouteRepository
	groups   userUpstreamRouteGroupReader
	users    userUpstreamRouteUserReader
	accounts userUpstreamRouteAccountReader
	caches   sync.Map // group ID -> *userUpstreamRouteCache; one bounded read per group/3s
}

func NewUserUpstreamRoutingService(repo UserUpstreamRouteRepository, groups GroupRepository, users UserRepository, accounts AccountRepository) *UserUpstreamRoutingService {
	return &UserUpstreamRoutingService{repo: repo, groups: groups, users: users, accounts: accounts}
}

func (s *UserUpstreamRoutingService) cache(groupID int64) *userUpstreamRouteCache {
	entry, _ := s.caches.LoadOrStore(groupID, &userUpstreamRouteCache{})
	return entry.(*userUpstreamRouteCache)
}

func cloneUserUpstreamRoute(r UserUpstreamRoute) UserUpstreamRoute {
	r.AccountIDs = append([]int64(nil), r.AccountIDs...)
	r.AccountNames = nil
	return r
}

// Resolve returns an immutable request snapshot. Storage failures never become
// "no rule": doing so could silently send a dedicated user's traffic elsewhere.
func (s *UserUpstreamRoutingService) Resolve(ctx context.Context, groupID, userID int64) (*UserUpstreamRoute, error) {
	if s == nil || groupID <= 0 || userID <= 0 {
		return nil, nil
	}
	c := s.cache(groupID)
	c.mu.Lock()
	defer c.mu.Unlock()
	if !time.Now().Before(c.expires) {
		readCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		rows, err := s.repo.ListByGroup(readCtx, groupID)
		if err != nil {
			return nil, fmt.Errorf("load user upstream routing: %w", err)
		}
		rules := make(map[int64]UserUpstreamRoute, len(rows))
		for _, r := range rows {
			if r.Enabled {
				rules[r.UserID] = cloneUserUpstreamRoute(r)
			}
		}
		c.rules = rules
		c.expires = time.Now().Add(3 * time.Second)
	}
	r, ok := c.rules[userID]
	if !ok {
		return nil, nil
	}
	r = cloneUserUpstreamRoute(r)
	return &r, nil
}

func (s *UserUpstreamRoutingService) invalidate(groupID int64) {
	c := s.cache(groupID)
	c.mu.Lock()
	c.expires = time.Time{}
	c.mu.Unlock()
}

func (s *UserUpstreamRoutingService) validateGroup(ctx context.Context, groupID int64) error {
	g, err := s.groups.GetByID(ctx, groupID)
	if err != nil {
		return err
	}
	// V1 explicitly supports OpenAI groups only; no composite/other gateway can
	// accidentally accept a rule that it cannot enforce end to end.
	if g == nil || g.Platform != PlatformOpenAI {
		return infraerrors.BadRequest("USER_UPSTREAM_ROUTE_PLATFORM", "第一版仅支持 OpenAI 分组")
	}
	return nil
}

func (s *UserUpstreamRoutingService) List(ctx context.Context, groupID int64) ([]UserUpstreamRoute, error) {
	if err := s.validateGroup(ctx, groupID); err != nil {
		return nil, err
	}
	rows, err := s.repo.ListByGroup(ctx, groupID)
	if err != nil {
		return nil, err
	}
	ids := []int64{}
	for _, r := range rows {
		ids = append(ids, r.AccountIDs...)
	}
	names := map[int64]string{}
	if len(ids) > 0 {
		accounts, err := s.accounts.GetByIDs(ctx, ids)
		if err != nil {
			return nil, err
		}
		for _, a := range accounts {
			if a != nil {
				names[a.ID] = a.Name
			}
		}
	}
	for i := range rows {
		rows[i].AccountNames = map[int64]string{}
		for _, id := range rows[i].AccountIDs {
			if n, ok := names[id]; ok {
				rows[i].AccountNames[id] = n
			}
		}
		// User labels arrive in the repository's single joined read; missing
		// users remain auditable by ID without an N+1 lookup on this page.
	}
	return rows, nil
}

func (s *UserUpstreamRoutingService) Save(ctx context.Context, groupID, userID int64, ids []int64, enabled bool, expectedRevision int64, allowPaused ...bool) (*UserUpstreamRoute, error) {
	allowPausedAccounts := len(allowPaused) > 0 && allowPaused[0]
	if groupID <= 0 || userID <= 0 || expectedRevision < 0 || len(ids) == 0 || len(ids) > 20 {
		return nil, ErrUserUpstreamRouteInvalid
	}
	if err := s.validateGroup(ctx, groupID); err != nil {
		return nil, err
	}
	if _, err := s.users.GetByID(ctx, userID); err != nil {
		return nil, err
	}
	seen := map[int64]bool{}
	for _, id := range ids {
		if id <= 0 || seen[id] {
			return nil, ErrUserUpstreamRouteInvalid
		}
		seen[id] = true
	}
	// Always allow turning off an existing rule, even after an account was
	// deleted or moved. Re-enabling still runs the complete validation below.
	if !enabled && expectedRevision > 0 {
		result, err := s.repo.Put(ctx, &UserUpstreamRoute{GroupID: groupID, UserID: userID, AccountIDs: append([]int64(nil), ids...), Enabled: false, AllowPausedAccounts: allowPausedAccounts}, expectedRevision)
		if err == nil {
			s.invalidate(groupID)
		}
		return result, err
	}
	accounts, err := s.accounts.GetByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	if len(accounts) != len(ids) {
		return nil, infraerrors.BadRequest("USER_UPSTREAM_ROUTE_ACCOUNT", "部分上游账户不存在或已删除")
	}
	g, err := s.groups.GetByID(ctx, groupID)
	if err != nil {
		return nil, err
	}
	for _, a := range accounts {
		if a == nil || a.Platform != PlatformOpenAI {
			return nil, infraerrors.BadRequest("USER_UPSTREAM_ROUTE_ACCOUNT", "只能选择 OpenAI 账户")
		}
		if g.RequireOAuthOnly && a.Type == AccountTypeAPIKey {
			return nil, infraerrors.BadRequest("USER_UPSTREAM_ROUTE_ACCOUNT", "此分组仅允许 OAuth 账户")
		}
		// Membership does not determine admission for this user's requests. A
		// rule can narrow the existing group pool or select outside accounts;
		// other users and account memberships are left unchanged in both cases.
	}
	result, err := s.repo.Put(ctx, &UserUpstreamRoute{GroupID: groupID, UserID: userID, AccountIDs: append([]int64(nil), ids...), Enabled: enabled, AllowPausedAccounts: allowPausedAccounts}, expectedRevision)
	if err == nil {
		s.invalidate(groupID)
	}
	return result, err
}

func (s *UserUpstreamRoutingService) Delete(ctx context.Context, groupID, userID, revision int64) error {
	if groupID <= 0 || userID <= 0 || revision <= 0 {
		return ErrUserUpstreamRouteInvalid
	}
	if err := s.validateGroup(ctx, groupID); err != nil {
		return err
	}
	err := s.repo.Delete(ctx, groupID, userID, revision)
	if err == nil {
		s.invalidate(groupID)
	}
	return err
}

type userUpstreamRouteContextKey struct{}
type userUpstreamRouteRequest struct {
	route             UserUpstreamRoute
	allowed           map[int64]bool
	requireOAuthOnly  bool
	requirePrivacySet bool
}

func withUserUpstreamRoute(ctx context.Context, r *UserUpstreamRoute) context.Context {
	if r == nil || !r.Enabled {
		return ctx
	}
	snapshot := cloneUserUpstreamRoute(*r)
	allowed := make(map[int64]bool, len(snapshot.AccountIDs))
	for _, id := range snapshot.AccountIDs {
		allowed[id] = true
	}
	return context.WithValue(ctx, userUpstreamRouteContextKey{}, &userUpstreamRouteRequest{route: snapshot, allowed: allowed})
}

func userUpstreamRouteFromContext(ctx context.Context) *userUpstreamRouteRequest {
	r, _ := ctx.Value(userUpstreamRouteContextKey{}).(*userUpstreamRouteRequest)
	return r
}

func userUpstreamAccountAllowed(ctx context.Context, accountID int64) bool {
	r := userUpstreamRouteFromContext(ctx)
	return r == nil || r.allowed[accountID]
}

func userUpstreamAccountEligible(ctx context.Context, a *Account) bool {
	r := userUpstreamRouteFromContext(ctx)
	if r == nil {
		return true
	}
	return a != nil && r.allowed[a.ID] && a.Platform == PlatformOpenAI &&
		(!r.requireOAuthOnly || a.Type != AccountTypeAPIKey) && (!r.requirePrivacySet || a.IsPrivacySet())
}

// Ignore only the manual ordinary-pool switch for an explicitly opted-in
// dedicated request. Never mutate an account held in a shared snapshot/cache.
func userUpstreamAccountSchedulable(ctx context.Context, a *Account) bool {
	if a == nil { return false }
	r := userUpstreamRouteFromContext(ctx)
	if r != nil && r.route.Enabled && r.route.AllowPausedAccounts && userUpstreamAccountEligible(ctx, a) {
		copy := *a
		copy.Schedulable = true
		return copy.IsSchedulable()
	}
	return a.IsSchedulable()
}

func shouldClearUserUpstreamStickySession(ctx context.Context, a *Account, model string) bool {
	r := userUpstreamRouteFromContext(ctx)
	if r == nil || !r.route.Enabled || !r.route.AllowPausedAccounts || !userUpstreamAccountEligible(ctx, a) {
		return shouldClearStickySession(a, model)
	}
	if a == nil { return false }
	return !userUpstreamAccountSchedulable(ctx, a) || a.GetRateLimitRemainingTimeWithContext(ctx, model) > 0
}

func userUpstreamSessionCacheKey(ctx context.Context, key string) string {
	r := userUpstreamRouteFromContext(ctx)
	if r == nil || key == "" {
		return key
	}
	return fmt.Sprintf("user-route:%d:%d:%d:%s", r.route.UserID, r.route.ID, r.route.Revision, key)
}

func userUpstreamSchedulingGroup(ctx context.Context, groupID *int64, account *Account) (bool, bool) {
	r := userUpstreamRouteFromContext(ctx)
	if r == nil {
		return false, false
	}
	return account != nil && groupID != nil && *groupID == r.route.GroupID && r.allowed[account.ID], true
}

func (s *APIKeyService) WithUserUpstreamRouting(ctx context.Context, key *APIKey) (context.Context, error) {
	if s.userUpstreamRouting == nil || key == nil || key.Group == nil || key.Group.Platform != PlatformOpenAI || key.GroupID == nil {
		return ctx, nil
	}
	r, err := s.userUpstreamRouting.Resolve(ctx, *key.GroupID, key.UserID)
	if err != nil {
		return ctx, err
	}
	ctx = withUserUpstreamRoute(ctx, r)
	if snapshot := userUpstreamRouteFromContext(ctx); snapshot != nil {
		snapshot.requireOAuthOnly = key.Group.RequireOAuthOnly
		snapshot.requirePrivacySet = key.Group.RequirePrivacySet
	}
	return ctx, nil
}

// A Responses WebSocket is bound to one upstream account. Re-check admission
// BETWEEN turns so a later rule change cannot bypass the route indefinitely.
// Never interrupt an in-progress turn or pretend provider-side continuation
// state can be transferred to a different account.
func (s *APIKeyService) CheckUserUpstreamRoutingAccount(ctx context.Context, key *APIKey, account *Account) error {
	if s == nil || s.userUpstreamRouting == nil || key == nil || key.Group == nil || key.Group.Platform != PlatformOpenAI || key.GroupID == nil {
		return nil
	}
	r, err := s.userUpstreamRouting.Resolve(ctx, *key.GroupID, key.UserID)
	if err != nil {
		return fmt.Errorf("%w: refresh failed", ErrUserUpstreamRouteChanged)
	}
	if r == nil {
		if userUpstreamRouteFromContext(ctx) != nil && !openAIStickyAccountMatchesGroup(account, key.GroupID) {
			return ErrUserUpstreamRouteChanged
		}
		return nil
	}
	freshCtx := withUserUpstreamRoute(context.Background(), r)
	fresh := userUpstreamRouteFromContext(freshCtx)
	fresh.requireOAuthOnly = key.Group.RequireOAuthOnly
	fresh.requirePrivacySet = key.Group.RequirePrivacySet
	if !userUpstreamAccountEligible(freshCtx, account) || !userUpstreamAccountSchedulable(freshCtx, account) {
		return ErrUserUpstreamRouteChanged
	}
	return nil
}

// Dedicated candidates use existing account hydration and scheduler gates. No
// original-pool union/fallback is permitted, including on a resolved group change.
func (s *OpenAIGatewayService) listUserUpstreamAccounts(ctx context.Context, groupID *int64, platform string) ([]Account, bool, error) {
	r := userUpstreamRouteFromContext(ctx)
	if r == nil {
		return nil, false, nil
	}
	accounts := []Account{}
	if groupID == nil || *groupID != r.route.GroupID || platform != PlatformOpenAI {
		return accounts, true, nil
	}
	for _, id := range r.route.AccountIDs {
		a, err := s.getSchedulableAccount(ctx, id)
		if errors.Is(err, ErrAccountNotFound) {
			continue
		}
		if err != nil {
			return nil, true, err
		}
		if a != nil && userUpstreamAccountEligible(ctx, a) {
			accounts = append(accounts, *a)
		}
	}
	return accounts, true, nil
}

// The admin route and auth middleware share the same instance/cache through Wire.
func (s *SettingService) UserUpstreamRouting() *UserUpstreamRoutingService {
	if s == nil {
		return nil
	}
	return s.userUpstreamRouting
}
