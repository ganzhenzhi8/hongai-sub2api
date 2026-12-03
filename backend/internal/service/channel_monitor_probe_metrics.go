package service

import (
 "bufio"
 "bytes"
 "context"
 "encoding/json"
 "fmt"
 "io"
 "net/http"
 "strings"
 "time"
 "github.com/tidwall/gjson"
)

// Missing usage is kept distinct from an explicitly reported zero.
type MonitorProbeMetrics struct {
 FirstTokenMS *int64 `json:"first_token_ms,omitempty"`
 OutputTokens *int64 `json:"output_tokens,omitempty"`
 InputTokens *int64 `json:"input_tokens,omitempty"`
 CachedTokens *int64 `json:"cached_tokens,omitempty"`
 TokensPerSecond *float64 `json:"tokens_per_second,omitempty"`
}

func captureProbeUsage(metrics *MonitorProbeMetrics, usage gjson.Result, provider string) {
 if !usage.IsObject() { return }
 paths:=[]string{"prompt_tokens","completion_tokens","prompt_tokens_details.cached_tokens"}
 if provider==MonitorProviderAnthropic { paths=[]string{"input_tokens","output_tokens","cache_read_input_tokens"} }
 if usage.Get("input_tokens").Exists() && provider!=MonitorProviderAnthropic { paths=[]string{"input_tokens","output_tokens","input_tokens_details.cached_tokens"} }
 for index,path:=range paths { value:=usage.Get(path); if !value.Exists() || value.Type!=gjson.Number || value.Int()<0 {continue}; number:=value.Int(); switch index {case 0:metrics.InputTokens=&number;case 1:metrics.OutputTokens=&number;case 2:metrics.CachedTokens=&number} }
 if provider==MonitorProviderAnthropic && usage.Get("input_tokens").Exists() && metrics.InputTokens!=nil {
  // Anthropic input_tokens excludes both cache reads and cache writes.
  value:=*metrics.InputTokens+usage.Get("cache_read_input_tokens").Int()+usage.Get("cache_creation_input_tokens").Int()
  metrics.InputTokens=&value
 }
}

func callMeasuredMonitorProvider(ctx context.Context,provider,endpoint,key,model,prompt string,opts *CheckOptions)(string,string,int,*MonitorProbeMetrics,error){
 adapter,apiMode,ok:=providerAdapterFor(provider,checkAPIMode(opts));if !ok{return "","",0,nil,fmt.Errorf("unsupported provider %q",provider)}
 if err:=validateAPIMode(provider,checkAPIMode(opts));err!=nil{return "","",0,nil,err}
 body,err:=buildRequestBody(adapter,provider,apiMode,model,prompt,opts);if err!=nil{return "","",0,nil,err}
 stream:=isOpenAICompatibleChatProvider(provider)||provider==MonitorProviderAnthropic
 if stream {var payload map[string]any;if err=json.Unmarshal(body,&payload);err!=nil{return "","",0,nil,err};payload["stream"]=true;if isOpenAICompatibleChatProvider(provider)&&apiMode!=MonitorAPIModeResponses {payload["stream_options"]=map[string]bool{"include_usage":true}};body,err=json.Marshal(payload);if err!=nil{return "","",0,nil,err}}
 req,err:=http.NewRequestWithContext(ctx,http.MethodPost,joinURL(endpoint,adapter.buildPath(model)),bytes.NewReader(body));if err!=nil{return "","",0,nil,err}
 req.Header.Set("Content-Type","application/json");req.Header.Set("Accept","text/event-stream, application/json")
 for name,value:=range mergeHeaders(adapter.buildHeaders(key),opts){req.Header.Set(name,value)}
 started:=time.Now();resp,err:=monitorHTTPClient.Do(req);if err!=nil{return "","",0,nil,err};defer resp.Body.Close()
 metrics:=&MonitorProbeMetrics{}
 if resp.StatusCode<200||resp.StatusCode>=300||!strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")),"text/event-stream"){
  raw,err:=io.ReadAll(io.LimitReader(resp.Body,monitorResponseMaxBytes+1));if err!=nil{return "","",resp.StatusCode,nil,err};if len(raw)>monitorResponseMaxBytes{return "","",resp.StatusCode,nil,fmt.Errorf("probe response exceeds size limit")}
  captureProbeUsage(metrics,gjson.GetBytes(raw,"usage"),provider)
  text:=extractMonitorResponseText(adapter,raw);if apiMode==MonitorAPIModeResponses{text=extractOpenAIResponsesText(raw)}
  // A JSON fallback cannot provide a measured first-token time or token speed.
  return text,string(raw),resp.StatusCode,metrics,nil
 }
 text,err:=readProbeStream(resp.Body,provider,apiMode,started,metrics)
 // Full-request throughput also includes reasoning time; do not divide all
 // output tokens by the short interval after the first visible text token.
 if err==nil&&metrics.FirstTokenMS!=nil&&metrics.OutputTokens!=nil {seconds:=time.Since(started).Seconds();if seconds>0.001 {speed:=float64(*metrics.OutputTokens)/seconds;metrics.TokensPerSecond=&speed}}
 return text,"",resp.StatusCode,metrics,err
}

func readProbeStream(reader io.Reader,provider,apiMode string,started time.Time,metrics *MonitorProbeMetrics)(string,error){
 limited:=&io.LimitedReader{R:reader,N:monitorResponseMaxBytes+1}
 scanner:=bufio.NewScanner(limited);scanner.Buffer(make([]byte,4096),monitorResponseMaxBytes)
 var text strings.Builder;var data []string;terminal:=false
 consume:=func()error{
  if len(data)==0{return nil};payload:=strings.Join(data,"\n");data=nil
  if payload=="[DONE]" {terminal=true;return nil}
  if !gjson.Valid(payload){return fmt.Errorf("invalid probe stream JSON")};event:=gjson.Parse(payload)
  kind:=event.Get("type").String()
  if kind=="error"||kind=="response.failed"||kind=="response.incomplete"||event.Get("error").Exists(){return fmt.Errorf("probe stream error: %s",sanitizeErrorMessage(event.Get("error.message").String()+" "+event.Get("response.error.message").String()+" "+kind))}
  delta:=""
  switch {
  case provider==MonitorProviderAnthropic:
   if kind=="content_block_delta"&&event.Get("delta.type").String()=="text_delta" {delta=event.Get("delta.text").String()}
   if kind=="content_block_start"&&event.Get("content_block.type").String()=="text" {delta=event.Get("content_block.text").String()}
   if kind=="message_start" {captureProbeUsage(metrics,event.Get("message.usage"),provider)} else {captureProbeUsage(metrics,event.Get("usage"),provider)}
   if kind=="message_stop" {terminal=true}
  case apiMode==MonitorAPIModeResponses:
   if kind=="response.output_text.delta" {delta=event.Get("delta").String()}
   if kind=="response.completed" {terminal=true;captureProbeUsage(metrics,event.Get("response.usage"),provider)}
  default:
   delta=event.Get("choices.0.delta.content").String();captureProbeUsage(metrics,event.Get("usage"),provider)
  }
  if delta!="" {if metrics.FirstTokenMS==nil {ms:=time.Since(started).Milliseconds();metrics.FirstTokenMS=&ms};text.WriteString(delta)}
  return nil
 }
 for scanner.Scan(){line:=strings.TrimSuffix(scanner.Text(),"\r");if line=="" {if err:=consume();err!=nil{return text.String(),err};if terminal{return text.String(),nil};continue};if strings.HasPrefix(line,"data:"){data=append(data,strings.TrimPrefix(strings.TrimPrefix(line,"data:")," "))}}
 if err:=scanner.Err();err!=nil{return text.String(),err};if limited.N<=0{return text.String(),fmt.Errorf("probe stream exceeds size limit")};if err:=consume();err!=nil{return text.String(),err};if !terminal{return text.String(),fmt.Errorf("probe stream ended without completion")}
 return text.String(),nil
}
