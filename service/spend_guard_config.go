package service

import (
	"context"
	"net/mail"
	"os"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
)

const SpendGuardOption = "SpendGuardConfig"

// Amounts are stored in cents. The Redis ledger uses micro-USD and never
// needs to be rewritten when an administrator changes a limit.
type SpendGuardConfig struct {
	KeyHour      int    `json:"key_hour_cents"`
	KeyDay       int    `json:"key_day_cents"`
	UserDay      int    `json:"user_day_cents"`
	PlatformHour int    `json:"platform_hour_cents"`
	PlatformDay  int    `json:"platform_day_cents"`
	Video        int    `json:"video_concurrency"`
	Warning      int    `json:"warning_percent"`
	Critical     int    `json:"critical_percent"`
	Email        string `json:"email"`
}

func ParseSpendGuardConfig(raw string) (SpendGuardConfig, error) {
	var cfg SpendGuardConfig
	invalid := func() error { return common.NewMessage("Invalid spending limits or alert settings") }
	if len(raw) > 2048 || common.UnmarshalJsonStr(raw, &cfg) != nil {
		return cfg, invalid()
	}
	for _, limit := range []int{cfg.KeyHour, cfg.KeyDay, cfg.UserDay, cfg.PlatformHour, cfg.PlatformDay} {
		if limit < 1 || limit > 100_000_000 {
			return cfg, invalid()
		}
	}
	if cfg.Video < 1 || cfg.Video > 1000 || cfg.Warning < 1 || cfg.Warning >= cfg.Critical || cfg.Critical > 100 {
		return cfg, invalid()
	}
	if cfg.Email != "" {
		address, err := mail.ParseAddress(cfg.Email)
		if len(cfg.Email) > 254 || strings.ContainsAny(cfg.Email, "\r\n,;") || err != nil || address.Address != cfg.Email {
			return cfg, invalid()
		}
	}
	return cfg, nil
}

func currentSpendGuardConfig() (SpendGuardConfig, error) {
	common.OptionMapRWMutex.RLock()
	raw, ok := common.OptionMap[SpendGuardOption]
	common.OptionMapRWMutex.RUnlock()
	if !ok {
		raw, ok = os.LookupEnv("SPEND_GUARD_DEFAULTS")
	}
	if ok {
		return ParseSpendGuardConfig(raw)
	}
	return SpendGuardConfig{KeyHour: 1000, KeyDay: 3000, UserDay: 6000, PlatformHour: 4000, PlatformDay: 12000, Video: 2, Warning: 80, Critical: 100}, nil
}

type SpendGuardStatus struct {
	Config  SpendGuardConfig `json:"config"`
	Enabled bool             `json:"enabled"`
	Usage   *SpendGuardUsage `json:"usage"`
}

type SpendGuardUsage struct {
	HourReset    int64  `json:"hour_reset"`
	DayReset     int64  `json:"day_reset"`
	PlatformHour int64  `json:"platform_hour"`
	PlatformDay  int64  `json:"platform_day"`
	UserDay      *int64 `json:"user_day,omitempty"`
	KeyHour      *int64 `json:"key_hour,omitempty"`
	KeyDay       *int64 `json:"key_day,omitempty"`
}

// Read only requested numeric IDs. A missing snapshot means unavailable,
// never zero usage. Redis TIME drives both admission and reset boundaries.
func ReadSpendGuard(ctx context.Context, user, token int) (SpendGuardStatus, error) {
	cfg, err := currentSpendGuardConfig()
	status := SpendGuardStatus{Config: cfg, Enabled: spendGuardEnabled}
	if err != nil || !spendGuardEnabled || common.RDB == nil {
		return status, err
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	vals, err := spendLimiter.Run(ctx, common.RDB, []string{"new-api:{spend}:v1:status"}, "status", user, token).Int64Slice()
	if err != nil || len(vals) != 7 {
		return status, nil
	}
	usage := &SpendGuardUsage{HourReset: vals[0], DayReset: vals[1], PlatformHour: vals[2], PlatformDay: vals[3]}
	if user > 0 {
		usage.UserDay = &vals[4]
	}
	if token > 0 {
		usage.KeyHour = &vals[5]
		usage.KeyDay = &vals[6]
	}
	status.Usage = usage
	return status, nil
}
