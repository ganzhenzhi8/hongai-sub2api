package service

import (
 "context"
 "testing"
 "time"
 "github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
 "github.com/stretchr/testify/require"
)

func TestRoutingDiagnosticsRingIsolationPaginationAndRetention(t *testing.T) {
 s:=&routingEventStore{};now:=time.Now()
 s.append(RoutingEvent{GroupID:24,UserID:7,AccountID:9,Model:"gpt",Time:now.Add(-3*time.Hour)})
 for i:=0;i<routingEventCapacity+10;i++ {s.append(RoutingEvent{GroupID:24,UserID:7,AccountID:9,Model:"gpt",Time:now})}
 require.Len(t,s.items,routingEventCapacity)
 rows,total:=s.list(RoutingEventFilter{GroupID:24,UserID:7,Model:"GPT",Since:now.Add(-time.Hour),Page:1})
 require.Equal(t,routingEventCapacity,total);require.Len(t,rows,50);require.Greater(t,rows[0].ID,rows[1].ID)
 next,_:=s.list(RoutingEventFilter{GroupID:24,Since:now.Add(-time.Hour),Page:2});require.Less(t,next[0].ID,rows[49].ID)
 empty,count:=s.list(RoutingEventFilter{GroupID:25,Since:now.Add(-time.Hour),Page:1});require.Empty(t,empty);require.Zero(t,count)
 _,count=s.list(RoutingEventFilter{GroupID:24,AccountID:10,Since:now.Add(-time.Hour),Page:1});require.Zero(t,count)
}
func TestRoutingDiagnosticsObservationIsNotActualSelection(t *testing.T) {
 s:=&defaultOpenAIAccountScheduler{service:&OpenAIGatewayService{},stats:&openAIAccountRuntimeStats{}}
 id:=int64(24);req:=OpenAIAccountScheduleRequest{GroupID:&id,RequestedModel:"gpt",routingPolicy:&GroupRoutingPolicy{Mode:"observe",Strategy:"reliability"},routingObservation:&routingObservation{}}
 for i:=0;i<30;i++ { s.stats.routingQuality.report(1,"gpt",true,nil,time.Now());s.stats.routingQuality.report(2,"gpt",false,nil,time.Now()) }
 plan:=routingTestPlan();s.applyGroupRoutingOrder(req,&plan)
 require.EqualValues(t,2,plan.selectionOrder[0].account.ID);require.EqualValues(t,1,req.routingObservation.ProposedAccountID)
 ctx:=context.WithValue(userRouteTestContext(2),ctxkey.UserID,int64(7))
 s.stats.routingEvents.record(ctx,req,OpenAIAccountScheduleDecision{Layer:"load_balance"},&AccountSelectionResult{Account:&Account{ID:2,Name:"actual"},Acquired:true},nil)
 rows,_:=s.stats.routingEvents.list(RoutingEventFilter{GroupID:24,Since:time.Now().Add(-time.Minute),Page:1})
 require.Len(t,rows,1);require.EqualValues(t,2,rows[0].AccountID);require.EqualValues(t,1,rows[0].Observation.ProposedAccountID);require.Equal(t,"dedicated",rows[0].Pool)
}
func TestRoutingDiagnosticsNoSamplesAndModelIsolation(t *testing.T) {
 q:=&groupRoutingQualityStore{};now:=time.Now();ms:=1000
 q.report(1,"a",true,&ms,now);q.report(1,"b",false,nil,now)
 require.Zero(t,q.summary(1,"missing",now).Samples)
 require.Equal(t,0.0,q.summary(1,"a",now).FailureRate)
 require.Equal(t,0.5,q.summary(1,"",now).FailureRate)
 require.Zero(t,q.summary(1,"",now.Add(121*time.Second)).Samples)
}
