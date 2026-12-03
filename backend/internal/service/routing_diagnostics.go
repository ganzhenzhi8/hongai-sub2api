package service

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
)

const routingEventCapacity = 20000

type RoutingRankView struct {
	AccountID int64 `json:"account_id"`
	Score float64 `json:"score"`
	Samples int `json:"samples"`
	FailureRate float64 `json:"failure_rate"`
	Degraded bool `json:"degraded"`
}
type routingObservation struct {
	OriginalAccountID int64 `json:"original_account_id"`
	ProposedAccountID int64 `json:"proposed_account_id"`
	Ranks []RoutingRankView `json:"ranks"`
}
type RoutingEvent struct {
	ID uint64 `json:"id"`
	Time time.Time `json:"time"`
	GroupID int64 `json:"group_id"`
	UserID int64 `json:"user_id"`
	AccountID int64 `json:"account_id"`
	AccountName string `json:"account_name"`
	Model string `json:"model"`
	Pool string `json:"pool"`
	Mode string `json:"mode"`
	Strategy string `json:"strategy"`
	Layer string `json:"layer"`
	Outcome string `json:"outcome"`
	LatencyMS int64 `json:"latency_ms"`
	Candidates int `json:"candidates"`
	Observation routingObservation `json:"observation"`
}
// Bounded, O(1) writes, no DB or remote calls on the request path. Selection
// events are NOT successful/completed usage records and never contain secrets.
type routingEventStore struct {
	mu sync.Mutex
	items []RoutingEvent
	next int
	sequence uint64
}
func (s *routingEventStore) append(e RoutingEvent) {
	s.mu.Lock(); defer s.mu.Unlock()
	s.sequence++; e.ID = s.sequence
	if len(s.items) < routingEventCapacity { s.items = append(s.items,e); return }
	s.items[s.next] = e; s.next = (s.next+1)%routingEventCapacity
}
func boundedRoutingText(s string) string {
	r := []rune(s); if len(r)>128 { return string(r[:128]) }; return s
}
func (s *routingEventStore) record(ctx context.Context, req OpenAIAccountScheduleRequest, d OpenAIAccountScheduleDecision, selected *AccountSelectionResult, err error) {
	e := RoutingEvent{Time:time.Now().UTC(),GroupID:*req.GroupID,Model:boundedRoutingText(req.RequestedModel),Pool:"group",Mode:"original",Layer:d.Layer,Outcome:"unavailable",LatencyMS:d.LatencyMs,Candidates:d.CandidateCount}
	e.UserID,_ = ctx.Value(ctxkey.UserID).(int64)
	if r:=userUpstreamRouteFromContext(ctx);r!=nil { e.Pool="dedicated"; e.UserID=r.route.UserID }
	if req.routingPolicy!=nil { e.Mode=req.routingPolicy.Mode;e.Strategy=req.routingPolicy.Strategy }
	if req.routingObservation!=nil { e.Observation=*req.routingObservation }
	if err==nil && selected!=nil && selected.Account!=nil {
		e.AccountID=selected.Account.ID;e.AccountName=boundedRoutingText(selected.Account.Name)
		e.Outcome="selected";if !selected.Acquired { e.Outcome="waiting" }
	}
	s.append(e)
}
type RoutingEventFilter struct {
	GroupID,UserID,AccountID int64
	Model string
	Since time.Time
	Page int
}
func (s *routingEventStore) list(f RoutingEventFilter) ([]RoutingEvent,int) {
	s.mu.Lock();defer s.mu.Unlock()
	out:=[]RoutingEvent{};total:=0
	page:=max(1,f.Page);offset:=(page-1)*50
	for i:=len(s.items)-1;i>=0;i-- {
		index:=i;if len(s.items)==routingEventCapacity { index=(s.next+i)%len(s.items) }
		e:=s.items[index]
		if e.GroupID!=f.GroupID || e.Time.Before(f.Since) || (f.UserID>0&&e.UserID!=f.UserID) || (f.AccountID>0&&e.AccountID!=f.AccountID) || (f.Model!=""&&!strings.EqualFold(e.Model,f.Model)) { continue }
		if total>=offset&&len(out)<50 { out=append(out,e) };total++
	}
	return out,total
}
type RoutingAccountView struct {
	ID int64 `json:"id"`
	Name string `json:"name"`
	Source string `json:"source"`
	Eligible bool `json:"eligible"`
	Reason string `json:"reason"`
	Samples int `json:"samples"`
	FailureRate *float64 `json:"failure_rate"`
	TTFTMS *float64 `json:"ttft_ms"`
	Degraded bool `json:"degraded"`
	Concurrency int `json:"concurrency"`
	Load *AccountLoadInfo `json:"load"`
}
type RoutingDiagnostics struct {
	Accounts []RoutingAccountView `json:"accounts"`
	Events []RoutingEvent `json:"events"`
	Total int `json:"total"`
	Page int `json:"page"`
	Pool string `json:"pool"`
	UserID int64 `json:"user_id"`
	GeneratedAt time.Time `json:"generated_at"`
	AdvancedEnabled bool `json:"advanced_enabled"`
	LoadAvailable bool `json:"load_available"`
}

func (q *groupRoutingQualityStore) summary(id int64,model string,now time.Time) groupRoutingQualitySnapshot {
	if model!="" { return q.snapshot(id,model,now) }
	q.mu.Lock();models:=[]string{}
	for key:=range q.entries { if key.accountID==id { models=append(models,key.model) } };q.mu.Unlock()
	var out groupRoutingQualitySnapshot
	for _,m:=range models { v:=q.snapshot(id,m,now);out.Samples+=v.Samples;out.FailureRate+=v.FailureRate*float64(v.Samples);out.MeanTTFT+=v.MeanTTFT*float64(v.LatencySamples);out.LatencySamples+=v.LatencySamples;out.ConsecutiveFailures=max(out.ConsecutiveFailures,v.ConsecutiveFailures) }
	if out.Samples>0 { out.FailureRate/=float64(out.Samples) };if out.LatencySamples>0 { out.MeanTTFT/=float64(out.LatencySamples) };return out
}

// A read-only candidate/health preview, deliberately not a scheduler Select:
// no slots, bindings, billable probes, or fake "actual selection" are created.
func (s *SettingService) GetRoutingDiagnostics(ctx context.Context,f RoutingEventFilter) (*RoutingDiagnostics,error) {
	if err:=s.validateRoutingGroup(ctx,f.GroupID);err!=nil{return nil,err}
	gateway:=s.routingGateway;if gateway==nil{return nil,fmt.Errorf("routing diagnostics unavailable")}
	if f.UserID<0||f.AccountID<0||len(f.Model)>128||f.Page<1||f.Page>100000 { return nil,ErrGroupRoutingPolicyInvalid }
	group,err:=gateway.accountRepo.ListByGroup(ctx,f.GroupID);if err!=nil{return nil,err}
	accounts:=make([]*Account,0,len(group));members:=map[int64]bool{}
	for i:=range group { a:=&group[i];accounts=append(accounts,a);members[a.ID]=true }
	pool:="group"
	if s.userUpstreamRouting!=nil {
		rules,err:=s.userUpstreamRouting.repo.ListByGroup(ctx,f.GroupID);if err!=nil{return nil,err}
		if f.UserID>0 {
			if _,err:=s.userUpstreamRouting.users.GetByID(ctx,f.UserID);err!=nil{return nil,err}
			for _,r:=range rules { if r.UserID==f.UserID&&r.Enabled { accounts,err=gateway.accountRepo.GetByIDs(ctx,r.AccountIDs);if err!=nil{return nil,err};ctx=withUserUpstreamRoute(ctx,&r);pool="dedicated";break } }
		}
	}
	advanced:=gateway.getOpenAIAccountScheduler(ctx)
	var stats *openAIAccountRuntimeStats
	if scheduler,ok:=advanced.(*defaultOpenAIAccountScheduler);ok { stats=scheduler.stats }
	checker:=&defaultOpenAIAccountScheduler{service:gateway,stats:stats}
	now:=time.Now().UTC();out:=&RoutingDiagnostics{Accounts:[]RoutingAccountView{},Events:[]RoutingEvent{},Pool:pool,UserID:f.UserID,GeneratedAt:now,Page:f.Page,AdvancedEnabled:advanced!=nil}
	if f.Since.IsZero()||f.Since.Before(now.Add(-2*time.Hour)){f.Since=now.Add(-2*time.Hour)}
	if stats!=nil {out.Events,out.Total=stats.routingEvents.list(f)}
	loads:=map[int64]*AccountLoadInfo{}
	if gateway.concurrencyService!=nil {
		batch:=make([]AccountWithConcurrency,0,len(accounts));for _,a:=range accounts { batch=append(batch,AccountWithConcurrency{ID:a.ID,MaxConcurrency:a.Concurrency}) }
		if len(batch)>0 { if values,e:=gateway.concurrencyService.GetAccountsLoadBatch(ctx,batch);e==nil { loads=values;out.LoadAvailable=true } }
	}
	g,err:=s.defaultSubGroupReader.GetByID(ctx,f.GroupID);if err!=nil{return nil,err}
	if snapshot:=userUpstreamRouteFromContext(ctx);snapshot!=nil { snapshot.requireOAuthOnly=g.RequireOAuthOnly;snapshot.requirePrivacySet=g.RequirePrivacySet }
	req:=OpenAIAccountScheduleRequest{GroupID:&f.GroupID,Platform:PlatformOpenAI,RequestedModel:f.Model,RequirePrivacySet:g.RequirePrivacySet,RequiredCapability:OpenAIEndpointCapabilityResponses}
	for _,a:=range accounts {
		v:=RoutingAccountView{ID:a.ID,Name:a.Name,Source:"outside",Eligible:true,Reason:"eligible",Concurrency:a.Concurrency,Load:loads[a.ID]}
		if members[a.ID] {v.Source="group"}
		if !a.IsSchedulable() {v.Eligible=false;v.Reason="not_schedulable"} else if g.RequireOAuthOnly&&a.Type==AccountTypeAPIKey {v.Eligible=false;v.Reason="oauth_only"} else if ok,reason:=checker.isAccountRequestCompatibleReason(ctx,a,req);!ok {v.Eligible=false;v.Reason=reason}
		if stats!=nil { q:=stats.routingQuality.summary(a.ID,canonicalOpenAIAccountSchedulingModel(a,f.Model),now);v.Samples=q.Samples;if q.Samples>0 {rate:=q.FailureRate;v.FailureRate=&rate};if q.LatencySamples>0 {ttft:=q.MeanTTFT;v.TTFTMS=&ttft};v.Degraded=q.ConsecutiveFailures>=3||(q.Samples>=20&&q.FailureRate>=0.4) }
		out.Accounts=append(out.Accounts,v)
	}
	return out,nil
}
