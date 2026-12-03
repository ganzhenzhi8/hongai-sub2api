package service

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type userRouteTestRepo struct {
	mu    sync.Mutex
	rules []UserUpstreamRoute
	err   error
	reads int
}

func (r *userRouteTestRepo) ListByGroup(_ context.Context, g int64) ([]UserUpstreamRoute, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reads++
	result := []UserUpstreamRoute{}
	for _, rule := range r.rules {
		if rule.GroupID == g {
			result = append(result, cloneUserUpstreamRoute(rule))
		}
	}
	return result, r.err
}
func (r *userRouteTestRepo) Put(_ context.Context, rule *UserUpstreamRoute, revision int64) (*UserUpstreamRoute, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, old := range r.rules {
		if old.GroupID == rule.GroupID && old.UserID == rule.UserID {
			if old.Revision != revision {
				return nil, ErrUserUpstreamRouteConflict
			}
			copy := cloneUserUpstreamRoute(*rule)
			copy.ID = old.ID
			copy.Revision = revision + 1
			r.rules[i] = copy
			return &copy, nil
		}
	}
	if revision != 0 {
		return nil, ErrUserUpstreamRouteConflict
	}
	copy := cloneUserUpstreamRoute(*rule)
	copy.ID = 1
	copy.Revision = 1
	r.rules = append(r.rules, copy)
	return &copy, nil
}
func (r *userRouteTestRepo) Delete(_ context.Context, g, u, revision int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, rule := range r.rules {
		if rule.GroupID == g && rule.UserID == u && rule.Revision == revision {
			r.rules = append(r.rules[:i], r.rules[i+1:]...)
			return nil
		}
	}
	return ErrUserUpstreamRouteConflict
}

type userRouteTestGroupReader struct{ group *Group }

func (r userRouteTestGroupReader) GetByID(context.Context, int64) (*Group, error) {
	return r.group, nil
}

type userRouteTestUserReader struct{}

func (userRouteTestUserReader) GetByID(_ context.Context, id int64) (*User, error) {
	return &User{ID: id, Email: "test@example.invalid"}, nil
}

type userRouteTestAccounts struct {
	schedulerGroupAwareOpenAIAccountRepo
}

func (r userRouteTestAccounts) GetByIDs(_ context.Context, ids []int64) ([]*Account, error) {
	result := []*Account{}
	for _, id := range ids {
		for i := range r.accounts {
			if r.accounts[i].ID == id {
				result = append(result, &r.accounts[i])
				break
			}
		}
	}
	return result, nil
}
func newUserRouteTestAccounts() userRouteTestAccounts {
	return userRouteTestAccounts{schedulerGroupAwareOpenAIAccountRepo{schedulerTestOpenAIAccountRepo{accounts: []Account{
		{ID: 1, Name: "normal", Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, Concurrency: 10, GroupIDs: []int64{24}},
		{ID: 9, Name: "private", Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, Concurrency: 10, GroupIDs: []int64{99}},
		{ID: 10, Name: "private-backup", Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, Concurrency: 10, GroupIDs: []int64{99}},
	}}}}
}
func newUserRouteTestService(repo *userRouteTestRepo) *UserUpstreamRoutingService {
	return &UserUpstreamRoutingService{repo: repo, groups: userRouteTestGroupReader{&Group{ID: 24, Platform: PlatformOpenAI}}, users: userRouteTestUserReader{}, accounts: newUserRouteTestAccounts()}
}
func userRouteTestContext(ids ...int64) context.Context {
	return withUserUpstreamRoute(context.Background(), &UserUpstreamRoute{ID: 4, GroupID: 24, UserID: 7, Enabled: true, Revision: 1, AccountIDs: ids})
}

func TestUserUpstreamRoutingCacheAndIsolation(t *testing.T) {
	repo := &userRouteTestRepo{rules: []UserUpstreamRoute{{ID: 4, GroupID: 24, UserID: 7, Enabled: true, Revision: 1, AccountIDs: []int64{9}}}}
	s := newUserRouteTestService(repo)
	ctx := context.Background()
	a, err := s.Resolve(ctx, 24, 7)
	require.NoError(t, err)
	require.Equal(t, []int64{9}, a.AccountIDs)
	a.AccountIDs[0] = 1
	b, err := s.Resolve(ctx, 24, 7)
	require.NoError(t, err)
	require.Equal(t, []int64{9}, b.AccountIDs)
	other, err := s.Resolve(ctx, 24, 8)
	require.NoError(t, err)
	require.Nil(t, other)
	require.Equal(t, 1, repo.reads)
	other, err = s.Resolve(ctx, 99, 7)
	require.NoError(t, err)
	require.Nil(t, other)
	require.Equal(t, 2, repo.reads)
}

func TestUserUpstreamRoutingReadFailureDoesNotFallOpen(t *testing.T) {
	repo := &userRouteTestRepo{err: errors.New("database unavailable")}
	s := newUserRouteTestService(repo)
	r, err := s.Resolve(context.Background(), 24, 7)
	require.Error(t, err)
	require.Nil(t, r)
	require.True(t, s.cache(24).expires.IsZero())
}

func TestUserUpstreamRoutingSaveDisableDeleteAndConflict(t *testing.T) {
	repo := &userRouteTestRepo{}
	s := newUserRouteTestService(repo)
	ctx := context.Background()
	empty, err := s.Resolve(ctx, 24, 7)
	require.NoError(t, err)
	require.Nil(t, empty)
	saved, err := s.Save(ctx, 24, 7, []int64{9, 10}, true, 0)
	require.NoError(t, err)
	active, err := s.Resolve(ctx, 24, 7)
	require.NoError(t, err)
	require.Equal(t, []int64{9, 10}, active.AccountIDs)
	_, err = s.Save(ctx, 24, 7, []int64{9}, true, 0)
	require.ErrorIs(t, err, ErrUserUpstreamRouteConflict)
	saved, err = s.Save(ctx, 24, 7, []int64{9, 10}, false, saved.Revision)
	require.NoError(t, err)
	active, err = s.Resolve(ctx, 24, 7)
	require.NoError(t, err)
	require.Nil(t, active)
	require.NoError(t, s.Delete(ctx, 24, 7, saved.Revision))
	rows, err := s.List(ctx, 24)
	require.NoError(t, err)
	require.Empty(t, rows)
}

func TestUserUpstreamRoutingRejectInvalidTargets(t *testing.T) {
	for _, tc := range []struct {
		name string
		ids  []int64
	}{
		{"empty", nil}, {"duplicate", []int64{9, 9}}, {"negative", []int64{-1}}, {"missing", []int64{999}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := newUserRouteTestService(&userRouteTestRepo{}).Save(context.Background(), 24, 7, tc.ids, true, 0)
			require.Error(t, err)
		})
	}
	s := newUserRouteTestService(&userRouteTestRepo{})
	s.groups = userRouteTestGroupReader{&Group{ID: 24, Platform: PlatformAnthropic}}
	_, err := s.Save(context.Background(), 24, 7, []int64{9}, true, 0)
	require.Error(t, err)
}

func TestUserUpstreamRoutingAcceptsExistingGroupAccountsWithoutChangingMembership(t *testing.T) {
	s := newUserRouteTestService(&userRouteTestRepo{})
	ctx := context.Background()
	accountsBefore, err := s.accounts.GetByIDs(ctx, []int64{1, 9})
	require.NoError(t, err)
	saved, err := s.Save(ctx, 24, 7, []int64{1, 9}, true, 0)
	require.NoError(t, err)
	require.Equal(t, []int64{1, 9}, saved.AccountIDs)
	route, err := s.Resolve(ctx, 24, 7)
	require.NoError(t, err)
	require.Equal(t, []int64{1, 9}, route.AccountIDs)
	other, err := s.Resolve(ctx, 24, 8)
	require.NoError(t, err)
	require.Nil(t, other)
	accountsAfter, err := s.accounts.GetByIDs(ctx, []int64{1, 9})
	require.NoError(t, err)
	require.Equal(t, accountsBefore, accountsAfter)
	require.Equal(t, []int64{24}, accountsAfter[0].GroupIDs)
	require.Equal(t, []int64{99}, accountsAfter[1].GroupIDs)
}

func TestUserUpstreamRoutingImmutableContextAndStickyNamespace(t *testing.T) {
	rule := &UserUpstreamRoute{ID: 4, GroupID: 24, UserID: 7, Enabled: true, Revision: 1, AccountIDs: []int64{9}}
	ctx := withUserUpstreamRoute(context.Background(), rule)
	rule.AccountIDs[0] = 1
	require.True(t, userUpstreamAccountAllowed(ctx, 9))
	require.False(t, userUpstreamAccountAllowed(ctx, 1))
	require.Equal(t, "openai:same", userUpstreamSessionCacheKey(context.Background(), "openai:same"))
	require.NotEqual(t, "openai:same", userUpstreamSessionCacheKey(ctx, "openai:same"))
	old := userUpstreamSessionCacheKey(ctx, "openai:same")
	rule.UserID = 8
	require.NotEqual(t, old, userUpstreamSessionCacheKey(withUserUpstreamRoute(context.Background(), rule), "openai:same"))
	require.Empty(t, (&OpenAIGatewayService{}).openAILegacySessionCacheKey(ctx, "same"))
}

func TestUserUpstreamRoutingAuthKeepsBillingIdentity(t *testing.T) {
	repo := &userRouteTestRepo{rules: []UserUpstreamRoute{{ID: 4, GroupID: 24, UserID: 7, Enabled: true, AccountIDs: []int64{9}}}}
	svc := &APIKeyService{userUpstreamRouting: newUserRouteTestService(repo)}
	groupID := int64(24)
	key := &APIKey{ID: 99, UserID: 7, GroupID: &groupID, Group: &Group{ID: 24, Platform: PlatformOpenAI, RateMultiplier: 0.18}}
	group := key.Group
	ctx, err := svc.WithUserUpstreamRouting(context.Background(), key)
	require.NoError(t, err)
	require.NotNil(t, userUpstreamRouteFromContext(ctx))
	require.Same(t, group, key.Group)
	require.Equal(t, int64(24), *key.GroupID)
	require.Equal(t, 0.18, key.Group.RateMultiplier)
	require.Equal(t, int64(99), key.ID)
}

func TestUserUpstreamRoutingLegacyAndAdvancedSelection(t *testing.T) {
	for _, advanced := range []bool{false, true} {
		t.Run(map[bool]string{false: "legacy", true: "advanced"}[advanced], func(t *testing.T) {
			repo := newUserRouteTestAccounts()
			svc := &OpenAIGatewayService{accountRepo: repo, cache: &schedulerTestGatewayCache{}, cfg: newSchedulerTestOpenAIWSV2Config(), concurrencyService: NewConcurrencyService(schedulerTestConcurrencyCache{})}
			groupID := int64(24)
			choose := func(ctx context.Context, excluded map[int64]struct{}) (*Account, error) {
				if !advanced {
					return svc.SelectAccountForModelWithExclusions(ctx, &groupID, "", "", excluded)
				}
				scheduler := newDefaultOpenAIAccountScheduler(svc, newOpenAIAccountRuntimeStats())
				sel, _, err := scheduler.Select(ctx, OpenAIAccountScheduleRequest{GroupID: &groupID, Platform: PlatformOpenAI, ExcludedIDs: excluded, RequiredTransport: OpenAIUpstreamTransportAny})
				if sel != nil {
					if sel.ReleaseFunc != nil {
						sel.ReleaseFunc()
					}
					return sel.Account, err
				}
				return nil, err
			}
			normal, err := choose(context.Background(), nil)
			require.NoError(t, err)
			require.Equal(t, int64(1), normal.ID)
			ctx := userRouteTestContext(9, 10)
			selected, err := choose(ctx, nil)
			require.NoError(t, err)
			require.Contains(t, []int64{9, 10}, selected.ID)
			next, err := choose(ctx, map[int64]struct{}{selected.ID: {}})
			require.NoError(t, err)
			require.NotEqual(t, selected.ID, next.ID)
			require.NotEqual(t, int64(1), next.ID)
			noAccount, err := choose(ctx, map[int64]struct{}{9: {}, 10: {}})
			require.Error(t, err)
			require.Nil(t, noAccount)
			original, err := choose(context.Background(), nil)
			require.NoError(t, err)
			require.Equal(t, int64(1), original.ID)
			// A rule may also narrow the ordinary pool to a specific member.
			sameGroup, err := choose(userRouteTestContext(1), nil)
			require.NoError(t, err)
			require.Equal(t, int64(1), sameGroup.ID)
			blocked, err := choose(userRouteTestContext(1), map[int64]struct{}{1: {}})
			require.Error(t, err)
			require.Nil(t, blocked)
		})
	}
}

func TestUserUpstreamRoutingMembershipHealthAndModelGates(t *testing.T) {
	svc := &OpenAIGatewayService{accountRepo: newUserRouteTestAccounts()}
	g := int64(24)
	other := int64(99)
	ctx := userRouteTestContext(9)
	account, _ := svc.accountRepo.GetByID(ctx, 9)
	require.True(t, svc.openAIAccountMatchesSchedulingGroup(ctx, account, &g))
	require.False(t, svc.openAIAccountMatchesSchedulingGroup(ctx, account, &other))
	require.False(t, svc.openAIAccountMatchesSchedulingGroup(context.Background(), account, &g))
	require.True(t, isOpenAICompatibleAccountEligibleForRequestBeforeProfit(ctx, account, PlatformOpenAI, "", false, ""))
	copy := *account
	copy.Schedulable = false
	require.False(t, isOpenAICompatibleAccountEligibleForRequestBeforeProfit(ctx, &copy, PlatformOpenAI, "", false, ""))
	copy = *account
	copy.Status = StatusDisabled
	require.False(t, isOpenAICompatibleAccountEligibleForRequestBeforeProfit(ctx, &copy, PlatformOpenAI, "", false, ""))
	copy = *account
	future := time.Now().Add(time.Hour)
	copy.RateLimitResetAt = &future
	require.False(t, isOpenAICompatibleAccountEligibleForRequestBeforeProfit(ctx, &copy, PlatformOpenAI, "", false, ""))
	original, _ := svc.accountRepo.GetByID(ctx, 1)
	require.False(t, isOpenAICompatibleAccountEligibleForRequestBeforeProfit(ctx, original, PlatformOpenAI, "", false, ""))
	accounts, handled, err := svc.listUserUpstreamAccounts(ctx, &other, PlatformOpenAI)
	require.NoError(t, err)
	require.True(t, handled)
	require.Empty(t, accounts)
}

func TestUserUpstreamRoutingWebSocketRechecksBetweenTurns(t *testing.T) {
	repo := &userRouteTestRepo{}
	s := newUserRouteTestService(repo)
	auth := &APIKeyService{userUpstreamRouting: s}
	groupID := int64(24)
	key := &APIKey{UserID: 7, GroupID: &groupID, Group: &Group{ID: 24, Platform: PlatformOpenAI}}
	normal, _ := newUserRouteTestAccounts().GetByID(context.Background(), 1)
	private, _ := newUserRouteTestAccounts().GetByID(context.Background(), 9)
	original := context.Background()
	require.NoError(t, auth.CheckUserUpstreamRoutingAccount(original, key, normal))
	saved, err := s.Save(original, 24, 7, []int64{9}, true, 0)
	require.NoError(t, err)
	require.ErrorIs(t, auth.CheckUserUpstreamRoutingAccount(original, key, normal), ErrUserUpstreamRouteChanged)
	dedicated, err := auth.WithUserUpstreamRouting(original, key)
	require.NoError(t, err)
	require.NoError(t, auth.CheckUserUpstreamRoutingAccount(dedicated, key, private))
	_, err = s.Save(original, 24, 7, []int64{9}, false, saved.Revision)
	require.NoError(t, err)
	require.ErrorIs(t, auth.CheckUserUpstreamRoutingAccount(dedicated, key, private), ErrUserUpstreamRouteChanged)
	require.NoError(t, auth.CheckUserUpstreamRoutingAccount(original, key, normal))
}

func TestUserUpstreamRoutingStickyAndResponseBindingsCannotEscape(t *testing.T) {
	g := int64(24)
	ctx := userRouteTestContext(9)
	cache := &schedulerTestGatewayCache{sessionBindings: map[string]int64{"openai:same": 1}}
	svc := &OpenAIGatewayService{accountRepo: newUserRouteTestAccounts(), cache: cache, cfg: newSchedulerTestOpenAIWSV2Config(), concurrencyService: NewConcurrencyService(schedulerTestConcurrencyCache{})}
	ordinary, err := svc.getStickySessionAccountID(context.Background(), &g, "same")
	require.NoError(t, err)
	require.Equal(t, int64(1), ordinary)
	dedicated, err := svc.getStickySessionAccountID(ctx, &g, "same")
	require.ErrorIs(t, err, ErrStickySessionNotFound)
	require.Zero(t, dedicated)
	require.NoError(t, svc.setStickySessionAccountID(ctx, &g, "same", 9, time.Minute))
	ordinary, err = svc.getStickySessionAccountID(context.Background(), &g, "same")
	require.NoError(t, err)
	require.Equal(t, int64(1), ordinary)
	dedicated, err = svc.getStickySessionAccountID(ctx, &g, "same")
	require.NoError(t, err)
	require.Equal(t, int64(9), dedicated)
	// Deliberately corrupt the exclusive binding to a normal-pool account.
	require.NoError(t, svc.setStickySessionAccountID(ctx, &g, "same", 1, time.Minute))
	chosen, err := svc.SelectAccountForModelWithExclusions(ctx, &g, "same", "", nil)
	require.NoError(t, err)
	require.Equal(t, int64(9), chosen.ID)
	store := svc.getOpenAIWSStateStore()
	require.NoError(t, store.BindResponseAccount(context.Background(), g, "resp_normal", 1, time.Hour))
	id, account, _, _ := svc.resolveAccountByPreviousResponseIDForCapability(ctx, &g, "resp_normal", "", nil, "", false)
	require.Zero(t, id)
	require.Nil(t, account)
	// Rejecting another pool must not delete that pool's provider continuation.
	stillBound, err := store.GetResponseAccount(context.Background(), g, "resp_normal")
	require.NoError(t, err)
	require.Equal(t, int64(1), stillBound)
}
