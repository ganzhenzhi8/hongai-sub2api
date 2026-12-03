package admin

import (
	"context"
	"encoding/json"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type routingPolicyHandlerRepo struct {
	service.SettingRepository
	values map[string]string
}

func (r *routingPolicyHandlerRepo) GetValue(_ context.Context, k string) (string, error) {
	v, ok := r.values[k]
	if !ok {
		return "", service.ErrSettingNotFound
	}
	return v, nil
}
func (r *routingPolicyHandlerRepo) CompareAndSwapGroupRoutingPolicy(_ context.Context, k, old, next string) (bool, error) {
	if r.values[k] != old {
		return false, nil
	}
	r.values[k] = next
	return true, nil
}

type routingPolicyHandlerGroups struct{}

func (routingPolicyHandlerGroups) GetByID(_ context.Context, id int64) (*service.Group, error) {
	return &service.Group{ID: id, Platform: service.PlatformOpenAI}, nil
}

func TestGroupRoutingPolicyHandlerPathIdentityAndReadOnlyGet(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &routingPolicyHandlerRepo{values: map[string]string{"openai_advanced_scheduler_enabled": "true"}}
	settings := service.NewSettingService(repo, &config.Config{})
	settings.SetDefaultSubscriptionGroupReader(routingPolicyHandlerGroups{})
	h := NewGroupRoutingPolicyHandler(settings)
	r := gin.New()
	r.GET("/groups/:id/routing-policy", h.Get)
	r.PUT("/groups/:id/routing-policy", h.Put)
	get := httptest.NewRecorder()
	r.ServeHTTP(get, httptest.NewRequest("GET", "/groups/24/routing-policy", nil))
	require.Equal(t, 200, get.Code)
	require.Len(t, repo.values, 1)
	w := httptest.NewRecorder()
	req := httptest.NewRequest("PUT", "/groups/24/routing-policy", strings.NewReader(`{"group_id":999,"mode":"observe","strategy":"latency","revision":0}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	require.Equal(t, 200, w.Code)
	var value service.GroupRoutingPolicy
	require.NoError(t, json.Unmarshal([]byte(repo.values["hongai_group_routing_policy_24"]), &value))
	require.EqualValues(t, 24, value.GroupID)
	require.NotContains(t, repo.values, "hongai_group_routing_policy_999")
}

func TestGroupRoutingPolicyHandlerRejectMalformedInput(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h := NewGroupRoutingPolicyHandler(nil)
	r.GET("/groups/:id/routing-policy", h.Get)
	r.PUT("/groups/:id/routing-policy", h.Put)
	for _, tc := range []struct{ method, path, body string }{
		{"GET", "/groups/no/routing-policy", ""}, {"GET", "/groups/0/routing-policy", ""},
		{"PUT", "/groups/1/routing-policy", `{"mode":"active","strategy":"latency"}`},
		{"PUT", "/groups/1/routing-policy", `{"mode":"active","strategy":"latency","revision":"bad"}`},
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)
		require.Equal(t, http.StatusBadRequest, w.Code)
	}
}
