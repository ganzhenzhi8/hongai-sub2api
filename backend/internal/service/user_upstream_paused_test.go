package service

import (
 "context"
 "testing"
 "time"
 "github.com/stretchr/testify/require"
)

func pausedRouteContext() context.Context {
 return withUserUpstreamRoute(context.Background(), &UserUpstreamRoute{ID:4,GroupID:24,UserID:7,Enabled:true,AllowPausedAccounts:true,AccountIDs:[]int64{9,10}})
}

func TestUserUpstreamPausedHealthGatesAndIsolation(t *testing.T) {
 ctx:=pausedRouteContext()
 base:=Account{ID:9,Platform:PlatformOpenAI,Type:AccountTypeAPIKey,Status:StatusActive,Schedulable:false,Concurrency:10}
 require.True(t,userUpstreamAccountSchedulable(ctx,&base))
 require.False(t,base.Schedulable,"shared account object must not change")
 require.False(t,userUpstreamAccountSchedulable(context.Background(),&base))
 require.False(t,userUpstreamAccountSchedulable(userRouteTestContext(9),&base),"default is off")
 require.True(t,isOpenAICompatibleAccountEligibleForRequestBeforeProfit(ctx,&base,PlatformOpenAI,"",false,""))
 require.False(t,shouldClearUserUpstreamStickySession(ctx,&base,""))
 future:=time.Now().Add(time.Hour); past:=time.Now().Add(-time.Hour)
 for _,tc:=range []struct{name string; mutate func(*Account)}{
  {"disabled",func(a *Account){a.Status=StatusDisabled}},
  {"error",func(a *Account){a.Status=StatusError}},
  {"rate_limit",func(a *Account){a.RateLimitResetAt=&future}},
  {"overload",func(a *Account){a.OverloadUntil=&future}},
  {"temporary_pause",func(a *Account){a.TempUnschedulableUntil=&future}},
  {"expired",func(a *Account){a.AutoPauseOnExpired=true;a.ExpiresAt=&past}},
 } {t.Run(tc.name,func(t *testing.T){a:=base;tc.mutate(&a);require.False(t,userUpstreamAccountSchedulable(ctx,&a));require.False(t,isOpenAICompatibleAccountEligibleForRequestBeforeProfit(ctx,&a,PlatformOpenAI,"",false,""));require.True(t,shouldClearUserUpstreamStickySession(ctx,&a,""))})}
 foreign:=base;foreign.ID=1
 require.False(t,userUpstreamAccountSchedulable(ctx,&foreign))
}

func TestUserUpstreamPausedSelectionRetryAndOrdinaryPool(t *testing.T) {
 for _,advanced:=range []bool{false,true} {t.Run(map[bool]string{false:"legacy",true:"advanced"}[advanced],func(t *testing.T){
  repo:=newUserRouteTestAccounts()
  for i:=range repo.accounts {if repo.accounts[i].ID!=1 {repo.accounts[i].Schedulable=false}}
  svc:=&OpenAIGatewayService{accountRepo:repo,cache:&schedulerTestGatewayCache{},cfg:newSchedulerTestOpenAIWSV2Config(),concurrencyService:NewConcurrencyService(schedulerTestConcurrencyCache{})}
  group:=int64(24)
  choose:=func(ctx context.Context,excluded map[int64]struct{})(*Account,error){
   if !advanced{return svc.SelectAccountForModelWithExclusions(ctx,&group,"sticky","",excluded)}
   scheduler:=newDefaultOpenAIAccountScheduler(svc,newOpenAIAccountRuntimeStats())
   sel,_,err:=scheduler.Select(ctx,OpenAIAccountScheduleRequest{GroupID:&group,Platform:PlatformOpenAI,SessionHash:"sticky",ExcludedIDs:excluded,RequiredTransport:OpenAIUpstreamTransportAny})
   if sel==nil{return nil,err};if sel.ReleaseFunc!=nil{sel.ReleaseFunc()};return sel.Account,err
  }
  blocked,err:=choose(userRouteTestContext(9,10),nil);require.Error(t,err);require.Nil(t,blocked)
  ctx:=pausedRouteContext();first,err:=choose(ctx,nil);require.NoError(t,err);require.Contains(t,[]int64{9,10},first.ID)
  second,err:=choose(ctx,map[int64]struct{}{first.ID:{}});require.NoError(t,err);require.NotEqual(t,first.ID,second.ID)
  exhausted,err:=choose(ctx,map[int64]struct{}{9:{},10:{}});require.Error(t,err);require.Nil(t,exhausted)
  ordinary,err:=choose(context.Background(),nil);require.NoError(t,err);require.Equal(t,int64(1),ordinary.ID)
  for _,a:=range repo.accounts {if a.ID!=1 {require.False(t,a.Schedulable)}}
 })}
}

func TestUserUpstreamPausedSaveCacheAndWebSocketOff(t *testing.T){
 s:=newUserRouteTestService(&userRouteTestRepo{});ctx:=context.Background()
 saved,err:=s.Save(ctx,24,7,[]int64{9},true,0,true);require.NoError(t,err)
 rule,err:=s.Resolve(ctx,24,7);require.NoError(t,err);require.True(t,rule.AllowPausedAccounts)
 private:=&Account{ID:9,Platform:PlatformOpenAI,Status:StatusActive,Schedulable:false}
 group:=int64(24);key:=&APIKey{UserID:7,GroupID:&group,Group:&Group{ID:24,Platform:PlatformOpenAI}}
 auth:=&APIKeyService{userUpstreamRouting:s}
 require.NoError(t,auth.CheckUserUpstreamRoutingAccount(withUserUpstreamRoute(ctx,rule),key,private))
 _,err=s.Save(ctx,24,7,[]int64{9},true,saved.Revision,false);require.NoError(t,err)
 require.ErrorIs(t,auth.CheckUserUpstreamRoutingAccount(withUserUpstreamRoute(ctx,rule),key,private),ErrUserUpstreamRouteChanged)
}
