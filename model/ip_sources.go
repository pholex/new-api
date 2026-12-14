package model

import (
	"context"
	"time"

	"github.com/QuantumNous/new-api/common"
)

// IPSourceBucket describes usage and error log entries, including failed attempts.
type IPSourceBucket struct {
	IP        string `json:"ip"`
	UserID    int    `json:"user_id"`
	Username  string `json:"username"`
	TokenName string `json:"token_name"`
	ModelName string `json:"model_name"`
	Hour      int64  `json:"created_at"`
	FirstSeen int64  `json:"first_seen"`
	LastSeen  int64  `json:"last_seen"`
	Count     int64  `json:"count"`
	Errors    int64  `json:"errors"`
	Quota     int64  `json:"quota"`
	TokenUsed int64  `json:"token_used"`
}

func GetIPSources(ctx context.Context, filter LogFilter, userID int) ([]IPSourceBucket, error) {
	const maxBuckets = 20000
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	tx, err := filter.apply(LOG_DB.WithContext(ctx).Table("logs"))
	if err != nil {
		return nil, err
	}
	if userID != 0 {
		tx = tx.Where("logs.user_id = ?", userID)
	}
	rows := make([]IPSourceBucket, 0)
	// Integer hour boundaries work across the primary databases and ClickHouse.
	const hour = "created_at - (created_at % 3600)"
	err = tx.Where("logs.type IN ?", []int{LogTypeConsume, LogTypeError}).
		Select(`ip, user_id, username, token_name, model_name, `+hour+` AS hour,
  MIN(created_at) AS first_seen, MAX(created_at) AS last_seen,
  SUM(CASE WHEN logs.type = ? THEN 1 ELSE 0 END) AS count,
  SUM(CASE WHEN logs.type = ? THEN 1 ELSE 0 END) AS errors,
  SUM(logs.quota) AS quota, SUM(prompt_tokens) + SUM(completion_tokens) AS token_used`, LogTypeConsume, LogTypeError).
		Group("ip, user_id, username, token_name, model_name, " + hour).
		Limit(maxBuckets + 1).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	if len(rows) > maxBuckets {
		return nil, common.NewMessage("Too many results. Narrow the time range or filters.")
	}
	return rows, nil
}
