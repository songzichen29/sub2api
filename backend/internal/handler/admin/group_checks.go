package admin

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type GroupCheckHandler struct{ svc *service.GroupCheckService }

func NewGroupCheckHandler(svc *service.GroupCheckService) *GroupCheckHandler {
	return &GroupCheckHandler{svc}
}

func (h *GroupCheckHandler) Operations(c *gin.Context) {
	id, ok := parsePositiveIDParam(c, "id")
	if !ok {
		return
	}
	out, err := h.svc.Operations(c.Request.Context(), id)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, out)
}

func (h *GroupCheckHandler) SetRouting(c *gin.Context) {
	id, ok := parsePositiveIDParam(c, "id")
	if !ok {
		return
	}
	var cfg service.StrictFailoverConfig
	if c.ShouldBindJSON(&cfg) != nil {
		response.BadRequest(c, "主备配置格式不正确")
		return
	}
	if err := h.svc.SetTiers(c.Request.Context(), id, cfg); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, cfg)
}

func (h *GroupCheckHandler) AddChecks(c *gin.Context) {
	id, ok := parsePositiveIDParam(c, "id")
	if !ok {
		return
	}
	var in struct {
		service.ModelCheck
		IDs []int64 `json:"account_ids" binding:"required,min=1,unique,dive,gt=0"`
	}
	if c.ShouldBindJSON(&in) != nil {
		response.BadRequest(c, "请选择检测账号")
		return
	}
	if err := h.svc.AddChecks(c.Request.Context(), id, in.IDs, in.ModelCheck); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"added": len(in.IDs)})
}

func (h *GroupCheckHandler) ChangeCheck(c *gin.Context) {
	id, ok := parsePositiveIDParam(c, "id")
	if !ok {
		return
	}
	check, ok := parsePositiveIDParam(c, "check")
	if !ok {
		return
	}
	action := "release"
	if c.Request.Method == http.MethodDelete {
		action = "delete"
	}
	if err := h.svc.ChangeCheck(c.Request.Context(), id, check, action); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"success": true})
}

func (h *GroupCheckHandler) SetProbe(c *gin.Context) {
	id, ok := parsePositiveIDParam(c, "id")
	if !ok {
		return
	}
	var probe *service.GroupProbe
	if c.Request.Method != http.MethodDelete {
		probe = &service.GroupProbe{}
		if c.ShouldBindJSON(probe) != nil {
			response.BadRequest(c, "探测配置格式不正确")
			return
		}
	}
	if err := h.svc.SetProbe(c.Request.Context(), id, probe); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"success": true})
}

func (h *GroupCheckHandler) SetQualityConfig(c *gin.Context) {
	if adminaccess.RestrictedFromContext(c.Request.Context()) != nil {
		response.Forbidden(c, "需要全站管理权限")
		return
	}
	var cfg service.QualityOperationsConfig
	if c.ShouldBindJSON(&cfg) != nil {
		response.BadRequest(c, "预算参数格式不正确")
		return
	}
	if err := h.svc.SetQualityConfig(c.Request.Context(), cfg); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"updated": true})
}
