//go:build unit

package service

import (
 "context"
 "encoding/json"
 "fmt"
 "net/http"
 "net/http/httptest"
 "strings"
 "testing"
 "time"
 "github.com/stretchr/testify/require"
 "github.com/tidwall/gjson"
)

func TestMonitorProbeMetricsStream(t *testing.T){
 swapMonitorHTTPClient(t)
 server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  var body map[string]any;require.NoError(t,json.NewDecoder(r.Body).Decode(&body));require.Equal(t,true,body["stream"]);require.Equal(t,true,body["stream_options"].(map[string]any)["include_usage"])
  answer:=answerFromOpenAIRequest(body)
  w.Header().Set("Content-Type","text/event-stream");fmt.Fprint(w,"data: {\"choices\":[{\"delta\":{\"role\":\"assistant\"}}]}\n\n");w.(http.Flusher).Flush();time.Sleep(25*time.Millisecond)
  raw,_:=json.Marshal(map[string]any{"choices":[]any{map[string]any{"delta":map[string]string{"content":answer}}}});fmt.Fprintf(w,"data: %s\n\n",raw);w.(http.Flusher).Flush();time.Sleep(15*time.Millisecond)
  fmt.Fprint(w,"data: {\"choices\":[],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":2,\"prompt_tokens_details\":{\"cached_tokens\":0}}}\n\ndata: [DONE]\n\n")
 }));defer server.Close()
 result:=runCheckForModel(context.Background(),MonitorProviderOpenAI,server.URL,"fake","m",&CheckOptions{MeasureStream:true})
 require.Equal(t,MonitorStatusOperational,result.Status,result.Message);require.NotNil(t,result.ProbeMetrics.FirstTokenMS);require.GreaterOrEqual(t,*result.ProbeMetrics.FirstTokenMS,int64(20));require.Equal(t,int64(2),*result.ProbeMetrics.OutputTokens);require.Equal(t,int64(0),*result.ProbeMetrics.CachedTokens);require.NotNil(t,result.ProbeMetrics.TokensPerSecond)
}

func TestMonitorProbeMetricsResponsesAnthropicAndMissingCompletion(t *testing.T){
 for _,tc:=range []struct{provider,mode,body string;input,output int64}{
  {MonitorProviderOpenAI,MonitorAPIModeResponses,"data: {\"type\":\"response.output_text.delta\",\"delta\":\"42\"}\n\ndata: {\"type\":\"response.completed\",\"response\":{\"usage\":{\"input_tokens\":10,\"output_tokens\":2,\"input_tokens_details\":{\"cached_tokens\":5}}}}\n\n",10,2},
  {MonitorProviderAnthropic,"","data: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":3,\"output_tokens\":1,\"cache_read_input_tokens\":5,\"cache_creation_input_tokens\":2}}}\n\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"42\"}}\n\ndata: {\"type\":\"message_delta\",\"usage\":{\"output_tokens\":2}}\n\ndata: {\"type\":\"message_stop\"}\n\n",10,2},
 }{m:=&MonitorProbeMetrics{};text,err:=readProbeStream(strings.NewReader(tc.body),tc.provider,tc.mode,time.Now(),m);require.NoError(t,err);require.Equal(t,"42",text);require.Equal(t,tc.input,*m.InputTokens);require.Equal(t,tc.output,*m.OutputTokens);require.NotNil(t,m.FirstTokenMS)}
 for _,body:=range []string{"data: {\"choices\":[{\"delta\":{\"content\":\"42\"}}]}\n\n","data: {\"type\":\"response.failed\",\"response\":{\"error\":{\"message\":\"bad\"}}}\n\n","data: broken\n\n"}{_,err:=readProbeStream(strings.NewReader(body),MonitorProviderOpenAI,"",time.Now(),&MonitorProbeMetrics{});require.Error(t,err)}
}

func TestMonitorProbeMetricsMissingUsageAndJSONFallback(t *testing.T){
 m:=&MonitorProbeMetrics{};captureProbeUsage(m,gjson.Parse(`{"prompt_tokens":10,"completion_tokens":2}`),MonitorProviderOpenAI);require.Nil(t,m.CachedTokens)
 swapMonitorHTTPClient(t)
 server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){w.Header().Set("Content-Type","application/json");fmt.Fprint(w,`{"choices":[{"message":{"content":"42"}}],"usage":{"prompt_tokens":10,"completion_tokens":2}}`)}));defer server.Close()
 text,_,status,metrics,err:=callMeasuredMonitorProvider(context.Background(),MonitorProviderOpenAI,server.URL,"fake","m","test",&CheckOptions{MeasureStream:true});require.NoError(t,err);require.Equal(t,200,status);require.Equal(t,"42",text);require.Nil(t,metrics.FirstTokenMS);require.Nil(t,metrics.TokensPerSecond)
}
