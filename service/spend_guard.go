package service

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/bytedance/gopkg/util/gopool"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/shopspring/decimal"
)

//go:embed spend_guard.lua
var spendScript string

var spendLimiter = redis.NewScript(spendScript)
var spendGuardEnabled bool

// InitSpendGuard runs once before the HTTP listener and task pollers start.
func InitSpendGuard() error {
	spendGuardEnabled = common.GetEnvOrDefaultBool("SPEND_GUARD_ENABLED", common.RedisEnabled)
	if !spendGuardEnabled {
		return nil
	}
	if common.RDB == nil {
		return errors.New("SPEND_GUARD_ENABLED requires Redis")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if _, err := currentSpendGuardConfig(); err != nil {
		return err
	}
	return spendLimiter.Load(ctx, common.RDB).Err()
}

type spendReservation struct {
	id          string
	user, token int
	video, task bool
	streamQuota int
}

func isVideoSubmission(info *relaycommon.RelayInfo) bool {
	if info.TaskRelayInfo == nil {
		return false
	}
	switch constant.NormalizeTaskAction(info.Action) {
	case constant.TaskActionImageToVideo, constant.TaskActionTextToVideo, constant.TaskActionFirstTailToVideo, constant.TaskActionReferenceToVideo, constant.TaskActionRemix:
		return true
	}
	return info.RelayMode == relayconstant.RelayModeVideoSubmit || info.RelayMode == relayconstant.RelayModeMidjourneyVideo
}

func openSpendReservation(c *gin.Context, info *relaycommon.RelayInfo, quota int) (*spendReservation, *types.NewAPIError) {
	if !spendGuardEnabled || info == nil {
		return nil, nil
	}
	r := &spendReservation{id: common.GetUUID(), user: info.UserId, token: info.TokenId}
	if info.TaskRelayInfo != nil && info.PublicTaskID != "" {
		r.id = info.PublicTaskID
		r.task = true
		r.video = GuardVideoTask(c, info)
	}
	if info.IsPlayground {
		r.token = 0
	}
	if err := r.update("open", quota, i18n.StatedLang(c)); err != nil {
		return nil, err
	}
	return r, nil
}

// Use micro-USD so that a subsequent change of quota_per_unit cannot reprice
// prior consumption. The ledger never modifies the wallet or subscription.
func (r *spendReservation) update(op string, quota int, lang string) *types.NewAPIError {
	if r == nil {
		return nil
	}
	unavailable := func() *types.NewAPIError {
		common.SysError(common.LogText("spend guard unavailable during %s", op))
		return types.NewErrorWithStatusCode(errors.New(i18n.Translate(lang, i18n.MsgSpendUnavailable)), types.ErrorCodeQueryDataError, http.StatusServiceUnavailable, types.ErrOptionWithSkipRetry())
	}
	if common.RDB == nil || quota < 0 || common.QuotaPerUnit <= 0 || math.IsNaN(common.QuotaPerUnit) || math.IsInf(common.QuotaPerUnit, 0) {
		return unavailable()
	}
	amount, err := common.WalletQuotaFromDecimalStrict(decimal.NewFromInt(int64(quota)).Mul(decimal.NewFromInt(1000000)).Div(decimal.NewFromFloat(common.QuotaPerUnit)).Ceil())
	if err != nil {
		return unavailable()
	}
	if op == "open" || op == "raise" {
		// Even zero-output estimates must occupy capacity until the response arrives.
		amount = max(amount, 10000)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	ttl := max(86400, constant.TaskTimeoutMinutes*60+3600)
	cfg, err := currentSpendGuardConfig()
	if err != nil {
		return unavailable()
	}
	value, err := spendLimiter.Run(ctx, common.RDB, []string{"new-api:{spend}:v1:receipt:" + r.id}, op, r.user, r.token, r.video, amount, 10000, ttl,
		cfg.PlatformHour, cfg.PlatformDay, cfg.UserDay, cfg.KeyHour, cfg.KeyDay, cfg.Video, cfg.Warning, cfg.Critical).Text()
	if err != nil {
		return unavailable()
	}
	state, alerts, _ := strings.Cut(value, ":")
	if alerts != "" {
		message := fmt.Sprintf("%s (user #%d, key #%d)", alerts, r.user, r.token)
		common.SysLog(common.LogText("spend guard threshold reached: %s", message))
		gopool.Go(func() {
			render := func(lang string) (string, string) {
				return i18n.Translate(lang, i18n.MsgSpendAlert), i18n.Translate(lang, i18n.MsgSpendDetails, map[string]any{"Details": message})
			}
			if cfg.Email == "" {
				notifyAdmins("spend_guard", func(role int, _ dto.UserSetting) bool { return role == common.RoleRootUser }, render)
				return
			}
			title, body := render("")
			if err := NotifyUser(0, cfg.Email, dto.UserSetting{NotifyType: dto.NotifyTypeEmail}, dto.NewNotify("spend_guard", title, body, nil)); err != nil {
				common.SysError(common.LogText("failed to send spend guard email"))
			}
		})
	}
	switch state {
	case "ok":
		return nil
	case "missing":
		if op == "finish" && r.task {
			return nil
		} // Tasks submitted before activation.
	case "limit", "video":
		key := i18n.MsgSpendLimit
		if state == "video" {
			key = i18n.MsgSpendVideo
		}
		return types.NewErrorWithStatusCode(errors.New(i18n.Translate(lang, key)), types.ErrorCodeInsufficientUserQuota, http.StatusTooManyRequests, types.ErrOptionWithSkipRetry())
	}
	return unavailable()
}

// FinishTaskSpend reconciles an asynchronous charge and releases its video slot.
func FinishTaskSpend(task *model.Task) {
	if !spendGuardEnabled || task == nil || task.TaskID == "" {
		return
	}
	r := spendReservation{id: task.TaskID, user: task.UserId, token: task.PrivateData.TokenId, task: true}
	r.update("finish", task.Quota, "")
}

// GuardVideoTask includes zero-priced video submissions in concurrency limits.
func GuardVideoTask(c *gin.Context, info *relaycommon.RelayInfo) bool {
	return spendGuardEnabled && (isVideoSubmission(info) || (c != nil && c.Request != nil && strings.HasPrefix(c.Request.URL.Path, "/v1/videos")))
}
