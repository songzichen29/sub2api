package handler

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/qqcommunity"
	"github.com/gin-gonic/gin"
)

func (h *QQCommunityHandler) ActivityOverview(c *gin.Context) {
	if !requireQQBotAdmin(c) {
		return
	}
	out, err := h.bot.ActivityOverview(c.Request.Context())
	if err != nil {
		response.InternalError(c, "读取活动配置失败")
		return
	}
	c.Header("Cache-Control", "no-store")
	response.Success(c, out)
}

func (h *QQCommunityHandler) ApplyActivityTemplate(c *gin.Context) {
	if !requireQQBotAdmin(c) {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
	var req qqcommunity.ActivityTemplateRequest
	if c.ShouldBindJSON(&req) != nil {
		response.BadRequest(c, "请确认模板并填写有效的每日奖励预算")
		return
	}
	if err := h.bot.ApplyActivityTemplate(c.Request.Context(), req); err != nil {
		qqBotConfigError(c, err)
		return
	}
	response.Success(c, nil)
}

func (h *QQCommunityHandler) RewardReport(c *gin.Context) {
	if !requireQQBotAdmin(c) {
		return
	}
	zone := time.FixedZone("Asia/Shanghai", 8*60*60)
	start, startErr := time.ParseInLocation(time.DateOnly, c.Query("start"), zone)
	end, endErr := time.ParseInLocation(time.DateOnly, c.Query("end"), zone)
	if startErr != nil || endErr != nil || end.Before(start) {
		response.BadRequest(c, "请按 YYYY-MM-DD 选择有效的日期范围")
		return
	}
	rows, err := h.bot.RewardReport(c.Request.Context(), start, end.AddDate(0, 0, 1))
	if err != nil {
		response.InternalError(c, "读取奖励报表失败")
		return
	}
	c.Header("Cache-Control", "no-store")
	response.Success(c, rows)
}

func (h *QQCommunityHandler) SendAnnouncement(c *gin.Context) {
	if !requireQQBotAdmin(c) {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16384)
	var req struct {
		Group     string `json:"group" binding:"required"`
		Body      string `json:"body" binding:"required,max=2000"`
		Confirmed bool   `json:"confirmed" binding:"required"`
	}
	if c.ShouldBindJSON(&req) != nil || strings.TrimSpace(req.Body) == "" {
		response.BadRequest(c, "请选择目标群、填写公告并确认发送")
		return
	}
	err := h.bot.SendAnnouncement(c.Request.Context(), req.Group, req.Body)
	if errors.Is(err, qqcommunity.ErrDisabled) {
		response.Forbidden(c, "机器人未启用或目标群未开放通知")
		return
	}
	if err != nil {
		response.Error(c, http.StatusBadGateway, "未能确认公告送达，请先核对群消息")
		return
	}
	response.Success(c, nil)
}
