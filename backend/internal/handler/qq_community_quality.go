package handler

import (
	"net/http"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/qqcommunity"
	"github.com/gin-gonic/gin"
)

func (h *QQCommunityHandler) AnswerQuality(c *gin.Context) {
	if !requireQQBotAdmin(c) {
		return
	}
	c.Header("Cache-Control", "no-store")
	out, err := h.bot.AnswerQuality(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, out)
}

func (h *QQCommunityHandler) SaveReviewCase(c *gin.Context) {
	if !requireQQBotAdmin(c) {
		return
	}
	var item qqcommunity.ReviewCase
	if c.ShouldBindJSON(&item) != nil {
		response.BadRequest(c, "请检查问题格式")
		return
	}
	if err := h.bot.SaveReviewCase(c.Request.Context(), item); err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, gin.H{"success": true})
}

func (h *QQCommunityHandler) ChangeReviewCase(c *gin.Context) {
	if !requireQQBotAdmin(c) {
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "无效的测试编号")
		return
	}
	if err := h.bot.ChangeReviewCase(c.Request.Context(), id, c.Request.Method == http.MethodDelete); err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	response.Success(c, gin.H{"success": true})
}
