package admin

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"strconv"
)

type AccountDispatchHandler struct{ settings *service.SettingService }

func NewAccountDispatchHandler(s *service.SettingService) *AccountDispatchHandler {
	return &AccountDispatchHandler{s}
}
func (h *AccountDispatchHandler) Get(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid account ID")
		return
	}
	value, err := h.settings.GetAccountDispatchPolicy(c.Request.Context(), id)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, value)
}
func (h *AccountDispatchHandler) Put(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid account ID")
		return
	}
	var p service.AccountDispatchPolicy
	if err = c.ShouldBindJSON(&p); err != nil || p.AccountID != id || p.GroupID != 0 || p.UserID != 0 || p.TargetGroupID != 0 || (p.TargetType != "" && p.TargetType != "account") {
		response.BadRequest(c, "Invalid dispatch policy")
		return
	}
	p.TargetType = "account"
	value, err := h.settings.SaveAccountDispatchPolicy(c.Request.Context(), p)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, value)
}

func (h *AccountDispatchHandler) GroupGet(c *gin.Context) {
	groupID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || groupID <= 0 {
		response.BadRequest(c, "Invalid group ID")
		return
	}
	value, err := h.settings.GetGroupDispatchPolicy(c.Request.Context(), groupID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, value)
}

func (h *AccountDispatchHandler) GroupPut(c *gin.Context) {
	groupID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || groupID <= 0 {
		response.BadRequest(c, "Invalid group ID")
		return
	}
	var p service.AccountDispatchPolicy
	if err = c.ShouldBindJSON(&p); err != nil || p.AccountID != 0 || p.GroupID != 0 || p.UserID != 0 {
		response.BadRequest(c, "Invalid group dispatch policy")
		return
	}
	p.TargetType = "group"
	p.TargetGroupID = groupID
	value, err := h.settings.SaveAccountDispatchPolicy(c.Request.Context(), p)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, value)
}

func (h *AccountDispatchHandler) scopedParams(c *gin.Context) (int64, int64, int64, bool) {
	groupID, e1 := strconv.ParseInt(c.Param("id"), 10, 64)
	userID, e2 := strconv.ParseInt(c.Param("user_id"), 10, 64)
	accountID, e3 := strconv.ParseInt(c.Param("account_id"), 10, 64)
	if e1 != nil || e2 != nil || e3 != nil || groupID <= 0 || userID <= 0 || accountID <= 0 {
		response.BadRequest(c, "Invalid dedicated account scope")
		return 0, 0, 0, false
	}
	return groupID, userID, accountID, true
}

func (h *AccountDispatchHandler) ScopedGet(c *gin.Context) {
	groupID, userID, accountID, ok := h.scopedParams(c)
	if !ok {
		return
	}
	value, err := h.settings.GetUserAccountDispatchPolicy(c.Request.Context(), accountID, groupID, userID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, value)
}

func (h *AccountDispatchHandler) ScopedPut(c *gin.Context) {
	groupID, userID, accountID, ok := h.scopedParams(c)
	if !ok {
		return
	}
	var p service.AccountDispatchPolicy
	if err := c.ShouldBindJSON(&p); err != nil || p.AccountID != accountID || p.GroupID != groupID || p.UserID != userID || p.TargetGroupID != 0 || (p.TargetType != "" && p.TargetType != "account") {
		response.BadRequest(c, "Invalid dedicated dispatch policy")
		return
	}
	p.TargetType = "account"
	value, err := h.settings.SaveAccountDispatchPolicy(c.Request.Context(), p)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, value)
}
