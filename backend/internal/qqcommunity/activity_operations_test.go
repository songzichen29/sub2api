package qqcommunity

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

func TestActivityTemplateRetainsStockTasksAndEligibility(t *testing.T) {
	stock := int64(17)
	b := activityBundle{Lottery: defaultLotteryConfig(), Ranking: defaultRankingConfig()}
	b.Checkin.Growth.Tasks = []GrowthTask{{ID: "previous", Name: "绑定", Kind: "binding", Target: 1}}
	b.Lottery.Prizes[0].ID = "prior-id"
	b.Lottery.Prizes[0].StockLimit = &stock
	b.Checkin.RechargeWindowDays = 30
	c := Config{AppID: "app", AllowedGroups: []string{"1", "2"}, GroupPolicies: []GroupPolicy{{GroupID: "2", DisableNotifications: true}}}
	before := b.overview(c)
	require.Equal(t, []string{"1"}, before.Groups)
	now := time.Date(2026, 12, 31, 16, 0, 0, 0, time.UTC)
	b.apply(false, now)
	require.Empty(t, b.Ranking.SettlementStart)
	b.apply(true, now)
	require.Equal(t, "2027-01-02", b.Ranking.SettlementStart)
	require.NoError(t, validateRankingConfig(b.Ranking))
	require.NoError(t, validateLottery(b.Lottery))
	require.NoError(t, validateCheckin(b.Checkin))
	require.NotEqual(t, before.Version, b.overview(c).Version)
	require.Equal(t, "2027-01-02", b.Ranking.EffectiveDay)
	require.Equal(t, .02, b.Ranking.TokenRewards[2].Reward.Amount)
	require.True(t, b.Lottery.Enabled)
	b.apply(false, now.AddDate(0, 0, 5))
	require.Equal(t, "2027-01-02", b.Ranking.SettlementStart)
	require.Equal(t, "2027-01-07", b.Ranking.EffectiveDay)
	require.False(t, b.Lottery.Enabled)
	require.False(t, b.Ranking.RewardsEnabled)
	require.True(t, b.Checkin.Enabled)
	require.Equal(t, "prior-id", b.Lottery.Prizes[0].ID)
	require.Equal(t, stock, *b.Lottery.Prizes[0].StockLimit)
	require.Equal(t, "previous", b.Checkin.Growth.Tasks[0].ID)
	require.Equal(t, 30, b.Checkin.RechargeWindowDays)
}

func TestActivityTaskWindowBeijingMonday(t *testing.T) {
	sunday := time.Date(2026, 12, 13, 15, 59, 59, 0, time.UTC)
	monday := sunday.Add(time.Second)
	task := GrowthTask{ID: "spend", Period: "weekly"}
	require.Equal(t, "qq-growth:11:spend:weekly:2026-12-07", task.rewardKey(11, sunday))
	require.Equal(t, "qq-growth:11:spend:weekly:2026-12-14", task.rewardKey(11, monday))
	task.Period = "daily"
	require.Equal(t, "qq-growth:11:spend:daily:2026-12-13", task.rewardKey(11, sunday))
	task.Period = "once"
	require.Equal(t, "qq-growth:11:spend", task.rewardKey(11, monday))
}

func TestActivityBackupConnectionRedacted(t *testing.T) {
	c := Config{APIKey: "primary-example", BackupAPIKey: "backup-example", BackupModel: "secondary"}
	require.True(t, c.Public().BackupAPIKeySet)
	for _, value := range []interface{}{c.Public(), publicSection(c, "chat")} {
		raw, err := json.Marshal(value)
		require.NoError(t, err)
		require.NotContains(t, string(raw), c.APIKey)
		require.NotContains(t, string(raw), c.BackupAPIKey)
		require.Contains(t, string(raw), c.BackupModel)
	}
}

func TestActivityRankingMonitorRequiresTemplateOptIn(t *testing.T) {
	s, mock, c, _ := observationFixture(t)
	now := time.Date(2026, 12, 16, 4, 0, 0, 0, time.UTC)
	expectObservationConfig(mock, c)
	mock.ExpectQuery("SELECT value FROM settings").WithArgs(rankingConfigKey + c.AppID).WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow(`{"enabled":true,"rewards_enabled":true}`))
	require.NoError(t, s.settleDueRankings(context.Background(), now))
	expectObservationConfig(mock, c)
	mock.ExpectQuery("SELECT value FROM settings").WithArgs(rankingConfigKey + c.AppID).WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow(`{"enabled":true,"settlement_start":"2026-12-14"}`))
	mock.ExpectQuery("generate_series").WithArgs(c.AppID, "2026-12-15", "2026-12-14").WillReturnRows(sqlmock.NewRows([]string{"day"}))
	require.NoError(t, s.settleDueRankings(context.Background(), now))
	require.NoError(t, mock.ExpectationsWereMet())
}
