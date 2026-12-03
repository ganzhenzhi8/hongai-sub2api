package admin

import (
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/rolling"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestRollingUpdateGuardsDoNotReachInPlaceUpdater(t *testing.T) {
	for k,v:=range map[string]string{
		"HONGAI_ROLLING_MODE":"1","HONGAI_ROLLING_INSTANCE":"green",
		"HONGAI_ROLLING_ACTIVATION_FILE":"/tmp/admin-rolling-unused-proof",
		"HONGAI_ROLLING_CONTROL_SOCKET":"/tmp/admin-rolling-unused-socket",
		"HONGAI_ROLLING_MAX_OPEN":"20","HONGAI_ROLLING_PEER_MAX_OPEN":"150","HONGAI_ROLLING_OTHER_CONNECTIONS":"20",
	} {t.Setenv(k,v)}
	require.NoError(t,rolling.Configure())
	t.Cleanup(func(){t.Setenv("HONGAI_ROLLING_MODE","0");require.NoError(t,rolling.Configure())})
	h:=&SystemHandler{} // Nil dependencies would panic if the guard fell through.
	for _,handle:=range []gin.HandlerFunc{h.PerformUpdate,h.Rollback,h.RestartService} {
		w:=httptest.NewRecorder();ctx,_:=gin.CreateTestContext(w)
		ctx.Request=httptest.NewRequest("POST","/",nil)
		handle(ctx)
		require.Equal(t,409,w.Code)
	}
}
