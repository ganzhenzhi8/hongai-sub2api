//go:build unit

package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type localMonitorRepoStub struct {
	duplicateChannelMonitorRepoStub
	used     map[string]bool
	queried  []string
	claimed  []string
	usageErr error
	claimOK bool
	history []*ChannelMonitorHistoryRow
	marked []int64
}

func (r *localMonitorRepoStub) InsertHistoryBatch(_ context.Context, rows []*ChannelMonitorHistoryRow) error {
	r.history = append(r.history, rows...)
	return nil
}
func (r *localMonitorRepoStub) MarkChecked(_ context.Context, id int64, _ time.Time) error {
	r.marked = append(r.marked, id)
	return nil
}

func TestLocalMonitorStoppedAccountProducesDiagnosticResultWithoutDispatchChanges(t *testing.T) {
	swapMonitorHTTPClient(t)
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		var body map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		require.Equal(t, "diagnostic-only-model", body["model"])
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": answerFromOpenAIRequest(body)}}}})
	}))
	defer server.Close()
	id := int64(17)
	until := time.Now().Add(time.Hour)
	account := &Account{ID: id, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: false, RateLimitResetAt: &until, Credentials: map[string]any{"api_key": "fixture", "base_url": server.URL, "model_mapping": map[string]any{"forwarding-only-model": "upstream-model"}}}
	repo := &localMonitorRepoStub{claimOK: true}
	repo.source = &ChannelMonitor{ID: 1, AdminOnly: true, Enabled: true, UseLocalAccount: true, AccountID: &id, Provider: PlatformOpenAI, PrimaryModel: "diagnostic-only-model"}
	svc := NewChannelMonitorService(repo, &duplicateChannelMonitorEncryptor{})
	svc.quotaFetcher = newQuotaModeFetcher(map[int64]*Account{id: account}, nil)
	results, err := svc.RunCheck(context.Background(), 1)
	require.NoError(t, err)
	require.Len(t, results, 1)
	require.Equal(t, MonitorStatusOperational, results[0].Status, results[0].Message)
	require.Equal(t, 1, requests)
	require.Len(t, repo.history, 1)
	require.Equal(t, "diagnostic-only-model", repo.history[0].Model)
	require.Equal(t, []int64{1}, repo.marked)
	require.False(t, account.Schedulable)
	require.Equal(t, &until, account.RateLimitResetAt)
	require.False(t, account.IsSchedulable())
	require.False(t, account.IsModelSupported("diagnostic-only-model"))
	// Monitoring off is authoritative even when the account is stopped.
	repo.source.Enabled = false
	_, err = svc.RunCheck(context.Background(), 1)
	require.ErrorIs(t, err, ErrChannelMonitorDisabled)
	require.Equal(t, 1, requests)
}

func TestLocalMonitorInactiveAccountsRemainExcluded(t *testing.T) {
	id := int64(17)
	account := &Account{ID: id, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: "disabled", Credentials: map[string]any{"api_key": "fixture"}}
	repo := &localMonitorRepoStub{}
	svc := NewChannelMonitorService(repo, &duplicateChannelMonitorEncryptor{})
	svc.quotaFetcher = newQuotaModeFetcher(map[int64]*Account{id: account}, nil)
	results, err := svc.runLocalMonitorChecks(context.Background(), &ChannelMonitor{AccountID: &id, Provider: PlatformOpenAI, PrimaryModel: "m"})
	require.NoError(t, err)
	require.Empty(t, results)
	require.Empty(t, repo.queried)
	require.Empty(t, repo.claimed)
}

func (r *localMonitorRepoStub) HasRecentMonitorUsage(_ context.Context, _ int64, model string, _ time.Time) (bool, error) {
	r.queried = append(r.queried, model)
	return r.used[model], r.usageErr
}
func (r *localMonitorRepoStub) ClaimLocalMonitorProbe(_ context.Context, _ int64, model string) (bool, error) {
	r.claimed = append(r.claimed, model)
	return r.claimOK, nil
}

func TestLocalMonitorPrefersUsagePerModelAndNoCredentialCopy(t *testing.T) {
	repo := &localMonitorRepoStub{used: map[string]bool{"busy-model": true}}
	account := &Account{ID: 17, Name: "new upstream name", Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, Credentials: map[string]any{"api_key": "private-local-key", "base_url": "https://example.com"}}
	svc := NewChannelMonitorService(repo, &duplicateChannelMonitorEncryptor{})
	svc.quotaFetcher = newQuotaModeFetcher(map[int64]*Account{17: account}, nil)
	id := account.ID
	monitor, err := svc.Create(context.Background(), ChannelMonitorCreateParams{Name: "monitor", Provider: PlatformOpenAI, PrimaryModel: "busy-model", ExtraModels: []string{"idle-model"}, AccountID: &id, AdminOnly: true, UseLocalAccount: true, CheckMode: MonitorCheckModeProbe, IntervalSeconds: 60, Enabled: true})
	require.NoError(t, err)
	require.Len(t, repo.created, 1)
	require.NotContains(t, repo.created[0].APIKey, "private-local-key")
	require.Empty(t, repo.created[0].Endpoint)
	require.Empty(t, monitor.APIKey)
	require.Equal(t, account.Name, monitor.Name)
	require.False(t, monitor.BoundAt.IsZero())
	results, err := svc.runLocalMonitorChecks(context.Background(), monitor)
	require.NoError(t, err)
	require.Empty(t, results)
	require.Equal(t, []string{"busy-model", "idle-model"}, repo.queried)
	require.Equal(t, []string{"idle-model"}, repo.claimed)
	// A query failure must not trigger a paid fallback probe.
	repo.usageErr = errors.New("database unavailable")
	repo.claimed = nil
	_, err = svc.runLocalMonitorChecks(context.Background(), monitor)
	require.Error(t, err)
	require.Empty(t, repo.claimed)
	// Manual stop is never reversed, but diagnostic monitoring still runs.
	repo.queried = nil
	repo.claimed = nil
	repo.usageErr = nil
	account.Schedulable = false
	results, err = svc.runLocalMonitorChecks(context.Background(), monitor)
	require.NoError(t, err)
	require.Empty(t, results)
	require.Equal(t, []string{"busy-model", "idle-model"}, repo.queried)
	require.Equal(t, []string{"idle-model"}, repo.claimed)
	require.False(t, account.Schedulable)
	account.Schedulable = true
	account.ProxyID = &id
	repo.usageErr = nil
	repo.claimed = nil
	results, err = svc.runLocalMonitorChecks(context.Background(), monitor)
	require.NoError(t, err)
	require.Empty(t, results)
	require.Empty(t, repo.claimed)
	// Deletion cannot fall back to old credentials.
	svc.quotaFetcher = newQuotaModeFetcher(map[int64]*Account{}, nil)
	monitor.APIKey = "old-key"
	monitor.Endpoint = "https://old.example.com"
	svc.decorateLocalMonitor(context.Background(), monitor)
	require.Empty(t, monitor.APIKey)
	require.Empty(t, monitor.Endpoint)
}

func TestLocalMonitorCanBeDisabledAfterAccountDeletion(t *testing.T) {
	id := int64(17)
	repo := &quotaModeRepoStub{monitor: &ChannelMonitor{ID: 1, Name: "old", Provider: PlatformOpenAI, Enabled: true, AdminOnly: true, UseLocalAccount: true, AccountID: &id, CheckMode: MonitorCheckModeProbe, PrimaryModel: "gpt", IntervalSeconds: 60}}
	svc := newQuotaModeService(repo)
	svc.quotaFetcher = newQuotaModeFetcher(map[int64]*Account{}, nil)
	disabled := false
	updated, err := svc.Update(context.Background(), 1, ChannelMonitorUpdateParams{Enabled: &disabled})
	require.NoError(t, err)
	require.False(t, updated.Enabled)
	require.Len(t, repo.updated, 1)
	require.Empty(t, updated.APIKey)
}

func TestLocalMonitorBindingAndEditPersistEncryptedEmptyKey(t *testing.T) {
	id := int64(17)
	repo := &quotaModeRepoStub{monitor: &ChannelMonitor{ID: 1, Name: "existing", Provider: PlatformOpenAI, Enabled: true, AdminOnly: true, Endpoint: "https://example.com", APIKey: "OLD:standalone-secret", CheckMode: MonitorCheckModeProbe, PrimaryModel: "gpt", IntervalSeconds: 60}}
	svc := NewChannelMonitorService(repo, &duplicateChannelMonitorEncryptor{})
	svc.quotaFetcher = newQuotaModeFetcher(map[int64]*Account{17: {ID: id, Name: "local", Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, Credentials: map[string]any{"api_key": "local-private", "base_url": "https://example.com"}}}, nil)
	bind := true
	updated, err := svc.Update(context.Background(), 1, ChannelMonitorUpdateParams{UseLocalAccount: &bind, AccountID: &id})
	require.NoError(t, err)
	require.Empty(t, updated.APIKey)
	require.Equal(t, "NEW:", repo.updated[0].APIKey)
	require.NotContains(t, repo.updated[0].APIKey, "local-private")
	require.Empty(t, repo.updated[0].Endpoint)
	repo.monitor = repo.updated[0]
	disabled := false
	updated, err = svc.Update(context.Background(), 1, ChannelMonitorUpdateParams{Enabled: &disabled})
	require.NoError(t, err)
	require.Empty(t, updated.APIKey)
	require.Equal(t, "NEW:", repo.updated[1].APIKey)
	require.False(t, updated.Enabled)
}
