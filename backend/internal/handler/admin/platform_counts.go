package admin

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/gin-gonic/gin"
)

func (h *AccountHandler) PlatformCounts(c *gin.Context) {
	counts, err := h.adminService.ListAccountPlatformCounts(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, counts)
}

func (h *GroupHandler) PlatformCounts(c *gin.Context) {
	counts, err := h.adminService.ListGroupPlatformCounts(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, counts)
}
