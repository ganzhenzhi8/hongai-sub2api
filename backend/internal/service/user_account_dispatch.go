package service

import (
	"context"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// Dedicated automatic policies are separate from account-wide policies. They
// never change account membership, credentials, billing, or the manual switch.
func (s *SettingService) validateUserAccountDispatchScope(ctx context.Context, accountID, groupID, userID int64) error {
	if s == nil || s.userUpstreamRouting == nil || accountID <= 0 || groupID <= 0 || userID <= 0 {
		return infraerrors.BadRequest("USER_DISPATCH_SCOPE", "用户专属规则范围无效")
	}
	if err := s.userUpstreamRouting.validateGroup(ctx, groupID); err != nil {
		return err
	}
	if _, err := s.userUpstreamRouting.users.GetByID(ctx, userID); err != nil {
		return err
	}
	rows, err := s.userUpstreamRouting.repo.ListByGroup(ctx, groupID)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if r.UserID != userID {
			continue
		}
		for _, id := range r.AccountIDs {
			if id == accountID {
				return nil
			}
		}
	}
	return infraerrors.BadRequest("USER_DISPATCH_ACCOUNT", "请先将该账号保存到此用户的专属账号池")
}

func (s *SettingService) GetUserAccountDispatchPolicy(ctx context.Context, accountID, groupID, userID int64) (*AccountDispatchView, error) {
	if err := s.validateUserAccountDispatchScope(ctx, accountID, groupID, userID); err != nil {
		return nil, err
	}
	if s.routingGateway == nil {
		return nil, infraerrors.BadRequest("USER_DISPATCH_UNAVAILABLE", "调度服务暂不可用")
	}
	if _, err := s.routingGateway.accountRepo.GetByID(ctx, accountID); err != nil {
		return nil, err
	}
	p, _, err := s.readScopedAccountDispatchPolicy(ctx, accountID, groupID, userID)
	if err != nil {
		return nil, err
	}
	return s.accountDispatchView(ctx, p), nil
}

func (s *SettingService) userAccountDispatchScopeEnabled(ctx context.Context, p AccountDispatchPolicy) bool {
	if s == nil || s.userUpstreamRouting == nil {
		return false
	}
	r, err := s.userUpstreamRouting.Resolve(ctx, p.GroupID, p.UserID)
	if err != nil || r == nil {
		return false
	}
	for _, id := range r.AccountIDs {
		if id == p.AccountID {
			return true
		}
	}
	return false
}
