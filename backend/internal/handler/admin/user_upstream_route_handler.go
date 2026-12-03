package admin

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"strconv"
)

type UserUpstreamRouteHandler struct {
	service *service.UserUpstreamRoutingService
}

func NewUserUpstreamRouteHandler(s *service.UserUpstreamRoutingService) *UserUpstreamRouteHandler {
	return &UserUpstreamRouteHandler{service: s}
}
func (h *UserUpstreamRouteHandler) params(c *gin.Context, needUser bool) (int64, int64, bool) {
	groupID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || groupID <= 0 {
		response.BadRequest(c, "Invalid group ID")
		return 0, 0, false
	}
	var userID int64
	if needUser {
		userID, err = strconv.ParseInt(c.Param("user_id"), 10, 64)
		if err != nil || userID <= 0 {
			response.BadRequest(c, "Invalid user ID")
			return 0, 0, false
		}
	}
	if h.service == nil {
		response.Error(c, 503, "Routing management unavailable")
		return 0, 0, false
	}
	return groupID, userID, true
}
func (h *UserUpstreamRouteHandler) List(c *gin.Context) {
	groupID, _, ok := h.params(c, false)
	if !ok {
		return
	}
	result, err := h.service.List(c.Request.Context(), groupID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	// Older binaries reject existing group members. The frontend must not
	// offer that selection until the running backend advertises support.
	c.Header("X-User-Upstream-Same-Group", "true")
	c.Header("X-User-Upstream-Allow-Paused", "true")
	response.Success(c, result)
}
func (h *UserUpstreamRouteHandler) Put(c *gin.Context) {
	groupID, userID, ok := h.params(c, true)
	if !ok {
		return
	}
	var req struct {
		AccountIDs []int64 `json:"account_ids" binding:"required,min=1,max=20"`
		Enabled    bool    `json:"enabled"`
		AllowPausedAccounts bool `json:"allow_paused_accounts"`
		Revision   *int64  `json:"revision" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid routing rule")
		return
	}
	result, err := h.service.Save(c.Request.Context(), groupID, userID, req.AccountIDs, req.Enabled, *req.Revision, req.AllowPausedAccounts)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}
func (h *UserUpstreamRouteHandler) Delete(c *gin.Context) {
	groupID, userID, ok := h.params(c, true)
	if !ok {
		return
	}
	revision, err := strconv.ParseInt(c.Query("revision"), 10, 64)
	if err != nil || revision <= 0 {
		response.BadRequest(c, "Revision required")
		return
	}
	if err = h.service.Delete(c.Request.Context(), groupID, userID, revision); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"deleted": true})
}
