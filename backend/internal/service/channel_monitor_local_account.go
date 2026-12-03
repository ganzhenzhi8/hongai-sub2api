package service

import (
	"context"
	"fmt"
	"time"
)

const ChannelMonitorLocalAccountMetadataKey = "sub2api:local_account"
const ChannelMonitorBoundAtMetadataKey = "sub2api:bound_at"

type localMonitorUsageReader interface {
	HasRecentMonitorUsage(context.Context, int64, string, time.Time) (bool, error)
	ClaimLocalMonitorProbe(context.Context, int64, string) (bool, error)
}

func (s *ChannelMonitorService) loadLocalMonitorAccount(ctx context.Context, m *ChannelMonitor) (*Account, error) {
	if m.AccountID == nil || s.quotaFetcher == nil {
		return nil, ErrChannelMonitorAccountRequired
	}
	account, err := s.quotaFetcher.LoadAccount(ctx, *m.AccountID)
	if err != nil || account == nil {
		return nil, ErrChannelMonitorAccountRequired
	}
	if account.Platform != m.Provider {
		return nil, ErrChannelMonitorProviderIncompatible
	}
	if account.Type != AccountTypeAPIKey || account.IsShadow() {
		return nil, fmt.Errorf("绑定监控目前支持独立 API Key 账号，请勿绑定 OAuth 或影子账号")
	}
	if account.GetCredential("api_key") == "" {
		return nil, ErrChannelMonitorMissingAPIKey
	}
	return account, nil
}
func (s *ChannelMonitorService) decorateLocalMonitor(ctx context.Context, m *ChannelMonitor) {
	if !m.UseLocalAccount {
		return
	}
	account, err := s.loadLocalMonitorAccount(ctx, m)
	// Do not fall back to the old independently stored endpoint/key on deletion.
	m.APIKey = ""
	m.Endpoint = ""
	if err != nil {
		return
	}
	m.Name = account.Name
	m.Endpoint = localMonitorEndpoint(account)
}

// Each model independently prefers recent real traffic. Skipped probes do not
// manufacture a success record. Query errors do not produce upstream traffic.
func (s *ChannelMonitorService) runLocalMonitorChecks(ctx context.Context, m *ChannelMonitor) ([]*CheckResult, error) {
	account, err := s.loadLocalMonitorAccount(ctx, m)
	if err != nil {
		return nil, err
	}
	// Monitoring is an explicit diagnostic opt-in, not gateway admission. A
	// stopped/cooling-down account may be tested without restoring its dispatch.
	if !account.IsActive() {
		return []*CheckResult{}, nil
	}
	repo, ok := s.repo.(localMonitorUsageReader)
	if !ok {
		return nil, fmt.Errorf("local usage source unavailable")
	}
	models := append([]string{m.PrimaryModel}, m.ExtraModels...)
	results := []*CheckResult{}
	for _, model := range models {
		// The monitor's selected model is independent of the forwarding whitelist.
		// This result is recorded only as monitor history, never recovery evidence.
		since := time.Now().Add(-3 * time.Minute)
		if m.BoundAt.After(since) {
			since = m.BoundAt
		}
		used, err := repo.HasRecentMonitorUsage(ctx, account.ID, model, since)
		if err != nil {
			return nil, err
		}
		if used {
			continue
		}
		// Existing monitor transport is direct. Never bypass an account's proxy
		// and misrepresent that different network path as its actual health.
		if account.ProxyID != nil {
			continue
		}
		claimed, err := repo.ClaimLocalMonitorProbe(ctx, account.ID, model)
		if err != nil {
			return nil, err
		}
		if !claimed {
			continue
		}
		result := runCheckForModel(ctx, account.Platform, localMonitorEndpoint(account), account.GetCredential("api_key"), account.GetMappedModel(model), &CheckOptions{MeasureStream: true, APIMode: m.APIMode, ExtraHeaders: m.ExtraHeaders, BodyOverrideMode: m.BodyOverrideMode, BodyOverride: m.BodyOverride})
		result.Model = model
		results = append(results, result)
	}
	return results, nil
}

func localMonitorEndpoint(a *Account) string {
	if a.Platform == PlatformAnthropic {
		return a.GetBaseURL()
	}
	if a.Platform == PlatformGrok {
		return a.GetGrokBaseURL()
	}
	if a.Platform == PlatformGemini {
		return a.GetGeminiBaseURL("https://generativelanguage.googleapis.com")
	}
	return a.GetOpenAIFormatBaseURL()
}
