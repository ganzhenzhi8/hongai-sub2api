package handler

import (
 "time"
 "github.com/gin-gonic/gin"
 "github.com/Wei-Shaw/sub2api/internal/pkg/response"
 "github.com/Wei-Shaw/sub2api/internal/service"
)

func (h *ChannelMonitorV2Handler) DisplayOrder(c *gin.Context){
 result,err:=h.service.MonitorDisplayOrder(c.Request.Context());if err!=nil{response.ErrorFrom(c,err);return};response.Success(c,result)
}
func (h *ChannelMonitorV2Handler) SaveDisplayOrder(c *gin.Context){
 var value service.MonitorDisplayOrder;if err:=c.ShouldBindJSON(&value);err!=nil{response.BadRequest(c,"invalid order");return}
 if err:=h.service.SaveMonitorDisplayOrder(c.Request.Context(),value);err!=nil{if err==service.ErrChannelMonitorV2InvalidConfig{response.BadRequest(c,"invalid order")}else{response.ErrorFrom(c,err)};return};response.Success(c,value)
}
func (h *ChannelMonitorV2Handler) ErrorEvents(c *gin.Context){
 start,e1:=time.Parse(time.RFC3339,c.Query("start"));end,e2:=time.Parse(time.RFC3339,c.Query("end"))
 if e1!=nil||e2!=nil{response.BadRequest(c,"invalid time range");return}
 result,err:=h.service.MonitorErrorEvents(c.Request.Context(),start,end);if err!=nil{if err==service.ErrChannelMonitorV2InvalidRange{response.BadRequest(c,"range must be ordered and at most 31 days")}else{response.ErrorFrom(c,err)};return};response.Success(c,result)
}

func(h *ChannelMonitorV2Handler) UpstreamProbeDashboard(c *gin.Context){
 start,e1:=time.Parse(time.RFC3339,c.Query("start"));end,e2:=time.Parse(time.RFC3339,c.Query("end"))
 if e1!=nil||e2!=nil{response.BadRequest(c,"invalid time range");return}
 result,err:=h.service.UpstreamProbeDashboard(c.Request.Context(),start,end)
 if err!=nil{if err==service.ErrChannelMonitorV2InvalidRange{response.BadRequest(c,"range must be ordered and at most 30 days")}else{response.ErrorFrom(c,err)};return}
 response.Success(c,result)
}
