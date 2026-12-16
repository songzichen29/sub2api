package qqcommunity

import (
	"context"
	"fmt"
	"time"
)

const qualifyingUsageCountSQL = "COUNT(CASE WHEN actual_cost > 0.001 THEN 1 END)"
const qualifyingUsageDescription = "单次实际计费金额 > USD 0.001"

func loadRuleProgress(ctx context.Context, db queryRower, uid int64, tasks []GrowthTask, since *time.Time, at time.Time, lock bool) (growthProgress, error) {
	p := growthProgress{at: at, amountDays: make(map[string][]growthAmountDay)}
	var usage, recharge bool
	for _, t := range tasks {
		switch t.Kind {
		case "usage_count", "usage_tokens", "usage_amount":
			usage = true
		case "recharge_total":
			recharge = true
		}
		source := growthAmountDaySource(t.Kind)
		if source == "" {
			continue
		}
		if _, ok := p.amountDays[source]; ok {
			continue
		}
		days, err := loadGrowthAmountDays(ctx, db, uid, source, since, at, lock)
		if err != nil {
			return p, err
		}
		p.amountDays[source] = days
	}
	if usage {
		err := db.QueryRowContext(ctx, `SELECT `+qualifyingUsageCountSQL+`,COALESCE(SUM(COALESCE(input_tokens,0)+COALESCE(output_tokens,0)+COALESCE(cache_creation_tokens,0)+COALESCE(cache_read_tokens,0)),0),COALESCE(SUM(actual_cost),0) FROM usage_logs WHERE user_id=$1 AND created_at <= $2 AND ($3 IS NULL OR created_at >= $3)`, uid, at, since).Scan(&p.usage, &p.tokens, &p.spent)
		if err != nil {
			return p, err
		}
	}
	if recharge {
		var err error
		p.recharge, err = rechargeSum(ctx, db, uid, since, lock)
		if err != nil {
			return p, err
		}
	}
	return p, nil
}

func (task GrowthTask) periodLabel() string {
	switch task.Period {
	case "daily":
		return "每日 · "
	case "weekly":
		return "每周 · "
	}
	return ""
}
func taskStart(period string, at time.Time) time.Time {
	start := beijingDayStart(at)
	if period == "weekly" {
		return start.AddDate(0, 0, -(int(start.Weekday())+6)%7)
	}
	return start
}

func (task GrowthTask) rewardKey(uid int64, at time.Time) string {
	key := fmt.Sprintf("qq-growth:%d:%s", uid, task.ID)
	if task.Period == "daily" || task.Period == "weekly" {
		return key + ":" + task.Period + ":" + day(taskStart(task.Period, at))
	}
	return key
}

func taskProgress(ctx context.Context, db queryRower, uid int64, tasks []GrowthTask, lifetime growthProgress, at time.Time, lock bool) ([]growthProgress, error) {
	byPeriod := make(map[string][]GrowthTask)
	for _, task := range tasks {
		if task.Period == "daily" || task.Period == "weekly" || isGrowthAmountDayKind(task.Kind) {
			byPeriod[task.Period] = append(byPeriod[task.Period], task)
		}
	}
	loaded := map[string]growthProgress{}
	for period, selected := range byPeriod {
		var since *time.Time
		if period == "daily" || period == "weekly" {
			start := taskStart(period, at)
			since = &start
		}
		progress, err := loadRuleProgress(ctx, db, uid, selected, since, at, lock)
		if err != nil {
			return nil, err
		}
		loaded[period] = progress
	}
	result := make([]growthProgress, len(tasks))
	for i, task := range tasks {
		result[i] = lifetime
		if task.Period == "daily" || task.Period == "weekly" || isGrowthAmountDayKind(task.Kind) {
			result[i] = loaded[task.Period]
		}
	}
	return result, nil
}
