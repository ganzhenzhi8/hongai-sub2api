package admin

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"strconv"
	"time"
)

type GroupRoutingPolicyHandler struct{ settings *service.SettingService }

func NewGroupRoutingPolicyHandler(s *service.SettingService) *GroupRoutingPolicyHandler {
	return &GroupRoutingPolicyHandler{s}
}
func (h *GroupRoutingPolicyHandler) id(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid group ID")
		return 0, false
	}
	return id, true
}
func (h *GroupRoutingPolicyHandler) Get(c *gin.Context) {
	id, ok := h.id(c)
	if !ok {
		return
	}
	v, err := h.settings.GetGroupRoutingPolicy(c.Request.Context(), id)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, v)
}
func (h *GroupRoutingPolicyHandler) Put(c *gin.Context) {
	id, ok := h.id(c)
	if !ok {
		return
	}
	var req struct {
		Mode     string `json:"mode" binding:"required"`
		Strategy string `json:"strategy" binding:"required"`
		Revision *int64 `json:"revision" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid routing policy")
		return
	}
	v, err := h.settings.SaveGroupRoutingPolicy(c.Request.Context(), service.GroupRoutingPolicy{GroupID: id, Mode: req.Mode, Strategy: req.Strategy, Revision: *req.Revision})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, v)
}

func (h *GroupRoutingPolicyHandler) Diagnostics(c *gin.Context) {
	id,ok:=h.id(c);if !ok{return}
	parse:=func(key string, fallback int64)(int64,bool){raw:=c.Query(key);if raw==""{return fallback,true};value,err:=strconv.ParseInt(raw,10,64);return value,err==nil&&value>=0}
	userID,ok:=parse("user_id",0);if !ok{response.BadRequest(c,"Invalid user ID");return}
	accountID,ok:=parse("account_id",0);if !ok{response.BadRequest(c,"Invalid account ID");return}
	page,ok:=parse("page",1);if !ok||page<1||page>100000{response.BadRequest(c,"Invalid page");return}
	since:=time.Now().Add(-2*time.Hour)
	if raw:=c.Query("since");raw!=""{value,err:=time.Parse(time.RFC3339,raw);if err!=nil{response.BadRequest(c,"Invalid since time");return};since=value}
	data,err:=h.settings.GetRoutingDiagnostics(c.Request.Context(),service.RoutingEventFilter{GroupID:id,UserID:userID,AccountID:accountID,Model:c.Query("model"),Since:since,Page:int(page)})
	if err!=nil{response.ErrorFrom(c,err);return};response.Success(c,data)
}
