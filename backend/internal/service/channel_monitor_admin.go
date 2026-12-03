package service

import (
 "context"
 "fmt"
 "time"
)

type MonitorDisplayOrder struct {
 GroupIDs []int64 `json:"group_ids"`
 MonitorIDs []int64 `json:"monitor_ids"`
}
type MonitorErrorEvent struct {
 GroupID int64 `json:"group_id"`
 GroupName string `json:"group_name"`
 AccountID int64 `json:"account_id"`
 AccountName string `json:"account_name"`
 Model string `json:"model"`
 Category string `json:"category"`
 StatusCode int `json:"status_code"`
 UpstreamStatusCode int `json:"upstream_status_code"`
 Message string `json:"message"`
 Count int64 `json:"count"`
}
type MonitorErrorEvents struct {
 Items []MonitorErrorEvent `json:"items"`
 Truncated bool `json:"truncated"`
 Start time.Time `json:"start"`
 End time.Time `json:"end"`
}
type monitorAdminRepository interface {
 GetMonitorDisplayOrder(context.Context) (*MonitorDisplayOrder,error)
 SaveMonitorDisplayOrder(context.Context,MonitorDisplayOrder) error
 GetMonitorErrorEvents(context.Context,time.Time,time.Time,[]int64) (*MonitorErrorEvents,error)
}
func (s *ChannelMonitorV2Service) MonitorDisplayOrder(ctx context.Context) (*MonitorDisplayOrder,error) {
 r,ok:=s.repo.(monitorAdminRepository); if !ok { return nil,fmt.Errorf("monitor management unavailable") }; return r.GetMonitorDisplayOrder(ctx)
}
func (s *ChannelMonitorV2Service) SaveMonitorDisplayOrder(ctx context.Context,value MonitorDisplayOrder) error {
 for _,ids:=range [][]int64{value.GroupIDs,value.MonitorIDs} { if len(ids)>10000 { return ErrChannelMonitorV2InvalidConfig }; seen:=map[int64]bool{}; for _,id:=range ids {if id<=0||seen[id] {return ErrChannelMonitorV2InvalidConfig}; seen[id]=true} }
 r,ok:=s.repo.(monitorAdminRepository); if !ok{return fmt.Errorf("monitor management unavailable")}; return r.SaveMonitorDisplayOrder(ctx,value)
}
func (s *ChannelMonitorV2Service) MonitorErrorEvents(ctx context.Context,start,end time.Time) (*MonitorErrorEvents,error) {
 if start.IsZero()||end.IsZero()||!start.Before(end)||end.Sub(start)>31*24*time.Hour||end.After(time.Now().Add(time.Minute)) {return nil,ErrChannelMonitorV2InvalidRange}
 cfg,err:=s.repo.GetConfig(ctx);if err!=nil{return nil,err}
 r,ok:=s.repo.(monitorAdminRepository);if !ok{return nil,fmt.Errorf("monitor management unavailable")}
 ctx,cancel:=context.WithTimeout(ctx,15*time.Second);defer cancel()
 return r.GetMonitorErrorEvents(ctx,start,end,cfg.GroupIDs)
}
