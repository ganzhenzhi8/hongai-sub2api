package service

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestCompatEmptyCompletedFailsOver(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, route := range []string{"chat-buffered", "chat-stream", "messages-buffered", "messages-stream"} {
		for _, terminal := range []string{
			`{"type":"response.completed","response":{"id":"r1","status":"completed","output":[]}}`,
			`{"type":"response.completed","response":{"id":"r1","status":"completed","output":[],"usage":null,"error":null}}`,
			`{"type":"response.completed","response":{"id":"r1","status":"completed","output":[],"usage":{"input_tokens":0,"output_tokens":0}}}`,
			`{"type":"response.completed","response":{"id":"r1","status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":""}]}],"usage":null,"error":null}}`,
		} {
			t.Run(route+terminal, func(t *testing.T) {
				recorder := httptest.NewRecorder()
				ctx, _ := gin.CreateTestContext(recorder)
				ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
				response := &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(
					"data: {\"type\":\"response.created\",\"response\":{\"id\":\"r1\",\"status\":\"in_progress\"}}\n\n" + "data: " + terminal + "\n\n"))}
				account := &Account{ID: 5193, Platform: PlatformOpenAI, Type: AccountTypeAPIKey}
				service := &OpenAIGatewayService{}
				var err error
				switch route {
				case "chat-buffered":
					_, err = service.handleChatBufferedStreamingResponse(response, ctx, account, "deepseek-v4.1-flash", "deepseek-v4.1-flash", "deepseek-v4.1-flash", time.Now())
				case "chat-stream":
					_, err = service.handleChatStreamingResponse(response, ctx, account, "deepseek-v4.1-flash", "deepseek-v4.1-flash", "deepseek-v4.1-flash", time.Now(), 64)
				case "messages-buffered":
					_, err = service.handleAnthropicBufferedStreamingResponse(response, ctx, account, "deepseek-v4.1-flash", "deepseek-v4.1-flash", "deepseek-v4.1-flash", time.Now())
				case "messages-stream":
					_, err = service.handleAnthropicStreamingResponse(response, ctx, account, "deepseek-v4.1-flash", "deepseek-v4.1-flash", "deepseek-v4.1-flash", time.Now())
				}
				var failover *UpstreamFailoverError
				require.ErrorAs(t, err, &failover)
				require.Equal(t, http.StatusBadGateway, failover.StatusCode)
				require.Empty(t, recorder.Body.String())
				require.False(t, ctx.Writer.Written())
			})
		}
	}
}

func TestCompatCompletedWithDeltaWithoutUsagePreservesOutput(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, streaming := range []bool{false, true} {
		recorder := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(recorder)
		ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
		response := &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(
			"data: {\"type\":\"response.created\",\"response\":{\"id\":\"r1\",\"status\":\"in_progress\"}}\n\n" +
				"data: {\"type\":\"response.output_text.delta\",\"output_index\":0,\"content_index\":0,\"delta\":\"hello\"}\n\n" +
				"data: {\"type\":\"response.completed\",\"response\":{\"id\":\"r1\",\"status\":\"completed\",\"output\":[],\"usage\":null,\"error\":null}}\n\n"))}
		account := &Account{ID: 5193, Platform: PlatformOpenAI, Type: AccountTypeAPIKey}
		service := &OpenAIGatewayService{}
		var result *OpenAIForwardResult
		var err error
		if streaming {
			result, err = service.handleChatStreamingResponse(response, ctx, account, "deepseek-v4.1-flash", "deepseek-v4.1-flash", "deepseek-v4.1-flash", time.Now(), 64)
		} else {
			result, err = service.handleChatBufferedStreamingResponse(response, ctx, account, "deepseek-v4.1-flash", "deepseek-v4.1-flash", "deepseek-v4.1-flash", time.Now())
		}
		require.NoError(t, err)
		require.Contains(t, recorder.Body.String(), "hello")
		require.Zero(t, result.Usage.InputTokens)
		require.Zero(t, result.Usage.OutputTokens)
	}
}

func TestCompatProgressiveUsageSurvivesZeroTerminalUsage(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, route := range []string{"chat-buffered", "chat-stream", "messages-buffered", "messages-stream", "responses-buffered"} {
		t.Run(route, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(recorder)
			ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
			stream := "data: {\"type\":\"response.created\",\"response\":{\"id\":\"r1\",\"status\":\"in_progress\"}}\n\n" +
				"data: {\"type\":\"response.output_text.delta\",\"output_index\":0,\"content_index\":0,\"delta\":\"hello\",\"usage\":{\"prompt_tokens\":12,\"completion_tokens\":5,\"prompt_cache_hit_tokens\":4}}\n\n" +
				"data: {\"type\":\"response.completed\",\"response\":{\"id\":\"r1\",\"status\":\"completed\",\"output\":[],\"usage\":{\"input_tokens\":0,\"output_tokens\":0}}}\n\n"
			response := &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(stream))}
			account := &Account{ID: 5193, Platform: PlatformOpenAI, Type: AccountTypeAPIKey}
			service := &OpenAIGatewayService{}
			var result *OpenAIForwardResult
			var err error
			switch route {
			case "chat-buffered":
				result, err = service.handleChatBufferedStreamingResponse(response, ctx, account, "deepseek-v4.1-flash", "deepseek-v4.1-flash", "deepseek-v4.1-flash", time.Now())
			case "chat-stream":
				result, err = service.handleChatStreamingResponse(response, ctx, account, "deepseek-v4.1-flash", "deepseek-v4.1-flash", "deepseek-v4.1-flash", time.Now(), 64)
			case "messages-buffered":
				result, err = service.handleAnthropicBufferedStreamingResponse(response, ctx, account, "deepseek-v4.1-flash", "deepseek-v4.1-flash", "deepseek-v4.1-flash", time.Now())
			case "messages-stream":
				result, err = service.handleAnthropicStreamingResponse(response, ctx, account, "deepseek-v4.1-flash", "deepseek-v4.1-flash", "deepseek-v4.1-flash", time.Now())
			case "responses-buffered":
				buffered, bufferedErr := service.handleSSEToJSON(response, ctx, account, []byte(stream), "deepseek-v4.1-flash", "deepseek-v4.1-flash")
				err = bufferedErr
				if buffered != nil {
					result = &OpenAIForwardResult{Usage: *buffered.usage}
				}
			}
			require.NoError(t, err)
			require.NotNil(t, result)
			require.Equal(t, 12, result.Usage.InputTokens)
			require.Equal(t, 5, result.Usage.OutputTokens)
			require.Equal(t, 4, result.Usage.CacheReadInputTokens)
		})
	}
}
