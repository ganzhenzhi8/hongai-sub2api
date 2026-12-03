package handler

import (
	"github.com/Wei-Shaw/sub2api/internal/service"
	coderws "github.com/coder/websocket"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestUserUpstreamRouteReconnectIsNotAccountFailure(t *testing.T) {
	err := service.NewOpenAIWSClientCloseError(coderws.StatusTryAgainLater, "upstream route changed, please reconnect", service.ErrUserUpstreamRouteChanged)
	require.False(t, shouldReportOpenAIWSProxyAccountFailure(err))
}
