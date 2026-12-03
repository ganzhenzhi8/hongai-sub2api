//go:build unit

package service

import (
 "context"
 "testing"
 "time"
 "github.com/stretchr/testify/require"
)
type monitorAdminRepoStub struct {
 ChannelMonitorV2Repository
 saved MonitorDisplayOrder
 groups []int64
}
func (r *monitorAdminRepoStub) GetMonitorDisplayOrder(context.Context)(*MonitorDisplayOrder,error){return &r.saved,nil}
func (r *monitorAdminRepoStub) SaveMonitorDisplayOrder(_ context.Context,v MonitorDisplayOrder)error{r.saved=v;return nil}
func (r *monitorAdminRepoStub) GetConfig(context.Context)(*ChannelMonitorV2Config,error){return &ChannelMonitorV2Config{GroupIDs:[]int64{2}},nil}
func (r *monitorAdminRepoStub) GetMonitorErrorEvents(_ context.Context,start,end time.Time,groups []int64)(*MonitorErrorEvents,error){r.groups=groups;return &MonitorErrorEvents{Start:start,End:end},nil}
func TestMonitorAdminDisplayOrderValidation(t *testing.T){
 r:=&monitorAdminRepoStub{};s:=NewChannelMonitorV2Service(r)
 for _,ids:=range [][]int64{{0},{-1},{2,2}} {require.ErrorIs(t,s.SaveMonitorDisplayOrder(context.Background(),MonitorDisplayOrder{GroupIDs:ids}),ErrChannelMonitorV2InvalidConfig)}
 value:=MonitorDisplayOrder{GroupIDs:[]int64{4,2},MonitorIDs:[]int64{7,1}}
 require.NoError(t,s.SaveMonitorDisplayOrder(context.Background(),value));require.Equal(t,value,r.saved)
}
func TestMonitorAdminErrorRangeValidationAndScope(t *testing.T){
 r:=&monitorAdminRepoStub{};s:=NewChannelMonitorV2Service(r);end:=time.Now();start:=end.Add(-time.Hour)
 _,err:=s.MonitorErrorEvents(context.Background(),start,end);require.NoError(t,err);require.Equal(t,[]int64{2},r.groups)
 for _,pair:=range [][2]time.Time{{end,start},{time.Time{},end},{end.Add(-32*24*time.Hour),end},{start,end.Add(time.Hour)}}{_,err=s.MonitorErrorEvents(context.Background(),pair[0],pair[1]);require.ErrorIs(t,err,ErrChannelMonitorV2InvalidRange)}
}
