package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type userRouteHandlerRepo struct {
	service.UserUpstreamRouteRepository
	saved    *service.UserUpstreamRoute
	revision int64
}

func (r *userRouteHandlerRepo) ListByGroup(_ context.Context, _ int64) ([]service.UserUpstreamRoute, error) {
	return []service.UserUpstreamRoute{}, nil
}

func (r *userRouteHandlerRepo) Put(_ context.Context, rule *service.UserUpstreamRoute, revision int64) (*service.UserUpstreamRoute, error) {
	r.saved = rule
	r.revision = revision
	rule.ID = 1
	rule.Revision = revision + 1
	return rule, nil
}

type userRouteHandlerGroupReader struct{ service.GroupRepository }

func (userRouteHandlerGroupReader) GetByID(_ context.Context, id int64) (*service.Group, error) {
	return &service.Group{ID: id, Platform: service.PlatformOpenAI}, nil
}

type userRouteHandlerUserReader struct{ service.UserRepository }

func (userRouteHandlerUserReader) GetByID(_ context.Context, id int64) (*service.User, error) {
	return &service.User{ID: id}, nil
}

type userRouteHandlerAccountReader struct{ service.AccountRepository }

func (userRouteHandlerAccountReader) GetByIDs(_ context.Context, ids []int64) ([]*service.Account, error) {
	a := []*service.Account{}
	for _, id := range ids {
		a = append(a, &service.Account{ID: id, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey})
	}
	return a, nil
}
func newUserRouteHandlerTest() *UserUpstreamRouteHandler {
	return NewUserUpstreamRouteHandler(service.NewUserUpstreamRoutingService(&userRouteHandlerRepo{}, userRouteHandlerGroupReader{}, userRouteHandlerUserReader{}, userRouteHandlerAccountReader{}))
}
func TestUserUpstreamRouteHandlerAdvertisesExistingGroupSupport(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/groups/:id/user-upstream-routes", newUserRouteHandlerTest().List)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/groups/24/user-upstream-routes", nil))
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, "true", w.Header().Get("X-User-Upstream-Same-Group"))
	require.Equal(t, "true", w.Header().Get("X-User-Upstream-Allow-Paused"))
	require.NotContains(t, w.Body.String(), "credentials")
}
func TestUserUpstreamRouteHandlerRejectsInvalidInput(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct{ path, body string }{
		{"/groups/bad/user-upstream-routes/7", `{"account_ids":[9],"revision":0}`},
		{"/groups/24/user-upstream-routes/-1", `{"account_ids":[9],"revision":0}`},
		{"/groups/24/user-upstream-routes/7", `{"account_ids":[9]}`},
		{"/groups/24/user-upstream-routes/7", `{"account_ids":[],"revision":0}`},
		{"/groups/24/user-upstream-routes/7", `{"account_ids":[9],"revision":-1}`},
	} {
		h := newUserRouteHandlerTest()
		r := gin.New()
		r.PUT("/groups/:id/user-upstream-routes/:user_id", h.Put)
		req := httptest.NewRequest(http.MethodPut, tc.path, strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		require.Equal(t, 400, w.Code, w.Body.String())
	}
}
func TestUserUpstreamRouteHandlerUsesURLIdentity(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &userRouteHandlerRepo{}
	h := NewUserUpstreamRouteHandler(service.NewUserUpstreamRoutingService(repo, userRouteHandlerGroupReader{}, userRouteHandlerUserReader{}, userRouteHandlerAccountReader{}))
	r := gin.New()
	r.PUT("/groups/:id/user-upstream-routes/:user_id", h.Put)
	req := httptest.NewRequest(http.MethodPut, "/groups/24/user-upstream-routes/7", strings.NewReader(`{"group_id":99,"user_id":88,"account_ids":[9,10],"enabled":true,"revision":0}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, 200, w.Code, w.Body.String())
	require.Equal(t, int64(24), repo.saved.GroupID)
	require.Equal(t, int64(7), repo.saved.UserID)
	require.Equal(t, []int64{9, 10}, repo.saved.AccountIDs)
	require.Zero(t, repo.revision)
	var body map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.NotContains(t, w.Body.String(), "credentials")
}

func TestUserUpstreamRouteHandlerPausedOptInDefaultsOff(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct{extra string; want bool}{ {"",false}, {`,"allow_paused_accounts":true`,true}, {`,"allow_paused_accounts":false`,false} } {
		repo:=&userRouteHandlerRepo{}
		h:=NewUserUpstreamRouteHandler(service.NewUserUpstreamRoutingService(repo,userRouteHandlerGroupReader{},userRouteHandlerUserReader{},userRouteHandlerAccountReader{}))
		r:=gin.New();r.PUT("/groups/:id/user-upstream-routes/:user_id",h.Put)
		req:=httptest.NewRequest(http.MethodPut,"/groups/24/user-upstream-routes/7",strings.NewReader(`{"account_ids":[9],"enabled":true,"revision":0`+tc.extra+`}`))
		req.Header.Set("Content-Type","application/json")
		w:=httptest.NewRecorder();r.ServeHTTP(w,req)
		require.Equal(t,200,w.Code,w.Body.String());require.Equal(t,tc.want,repo.saved.AllowPausedAccounts)
	}
}
