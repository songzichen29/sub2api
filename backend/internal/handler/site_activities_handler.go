package handler

import (
	"errors"
	"fmt"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/qqcommunity"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
)

func activityUser(c *gin.Context) (int64, bool) {
	c.Header("Cache-Control", "no-store")
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return 0, false
	}
	return subject.UserID, true
}

func (h *QQCommunityHandler) SiteActivities(c *gin.Context) {
	uid, ok := activityUser(c)
	if !ok {
		return
	}
	data, err := h.bot.SiteActivities(c.Request.Context(), uid)
	if err != nil {
		response.InternalError(c, "读取活动信息失败")
		return
	}
	response.Success(c, data)
}

func (h *QQCommunityHandler) SiteRankings(c *gin.Context) {
	if _, ok := activityUser(c); !ok {
		return
	}
	data, err := h.bot.SiteRankings(c.Request.Context())
	if errors.Is(err, qqcommunity.ErrSiteRankingsClosed) {
		response.BadRequest(c, err.Error())
		return
	}
	if err != nil {
		response.InternalError(c, "读取排行榜失败")
		return
	}
	response.Success(c, data)
}

func (h *QQCommunityHandler) ClaimSiteRewards(c *gin.Context) {
	uid, ok := activityUser(c)
	if !ok {
		return
	}
	err := h.bot.ClaimSiteRewards(c.Request.Context(), uid)
	if errors.Is(err, qqcommunity.ErrRewardBudget) {
		response.BadRequest(c, "今日奖励预算已用尽，请查看已到账记录，未领取部分明天再试")
		return
	}
	if err != nil {
		response.InternalError(c, "奖励核对未完成，请刷新记录后重试")
		return
	}
	response.Success(c, gin.H{"message": "已核对可领奖励，请查看奖励记录。"})
}

func (h *QQCommunityHandler) SiteLottery(c *gin.Context) {
	uid, ok := activityUser(c)
	if !ok {
		return
	}
	var body struct {
		Count int    `json:"count" binding:"required,min=1,max=10"`
		ID    string `json:"request_id" binding:"required,min=16,max=64"`
	}
	if c.ShouldBindJSON(&body) != nil {
		response.BadRequest(c, "请检查抽奖次数和请求标识")
		return
	}
	result, err := h.bot.SpinActivityLottery(c.Request.Context(), uid, body.ID, body.Count)
	if err != nil {
		lotterySpinError(c, err)
		return
	}
	names := make([]string, len(result.Draws))
	for i, draw := range result.Draws {
		names[i] = draw.Name
	}
	response.Success(c, gin.H{"draws": result.Draws, "message": fmt.Sprintf("抽奖结果：%s。剩余 %d 次。", strings.Join(names, "、"), result.Remaining)})
}

func (h *QQCommunityHandler) SiteActivityOverview(c *gin.Context) {
	if !requireQQBotAdmin(c) {
		return
	}
	c.Header("Cache-Control", "no-store")
	report, err := h.bot.SiteActivityReport(c.Request.Context())
	if err != nil {
		response.InternalError(c, "读取活动报表失败")
		return
	}
	response.Success(c, report)
}

func (h *QQCommunityHandler) SaveActivityBudget(c *gin.Context) {
	if !requireQQBotAdmin(c) {
		return
	}
	var body struct {
		Version string   `json:"version" binding:"required"`
		Budget  *float64 `json:"reward_budget_daily"`
		Alert   *float64 `json:"reward_alert_daily" binding:"required"`
		Clear   bool     `json:"clear_budget"`
	}
	if c.ShouldBindJSON(&body) != nil || (body.Budget == nil) != body.Clear {
		response.BadRequest(c, "请确认预算和预警金额")
		return
	}
	err := h.bot.SaveActivityBudget(c.Request.Context(), qqcommunity.ActivityBudget{Version: body.Version, Budget: body.Budget, Alert: *body.Alert})
	if err != nil {
		qqBotConfigError(c, err)
		return
	}
	response.Success(c, gin.H{"saved": true})
}
