package service

import (
	"context"
	"fmt"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSpendGuardDeploymentDefaults(t *testing.T) {
	old := common.OptionMap
	t.Cleanup(func() { common.OptionMap = old })
	common.OptionMap = map[string]string{}
	t.Setenv("SPEND_GUARD_DEFAULTS", "{}")
	_, err := currentSpendGuardConfig()
	require.Error(t, err)

	config := SpendGuardConfig{KeyHour: 125, KeyDay: 500, UserDay: 900, PlatformHour: 800, PlatformDay: 1500, Video: 1, Warning: 70, Critical: 90}
	raw, err := common.Marshal(config)
	require.NoError(t, err)
	t.Setenv("SPEND_GUARD_DEFAULTS", string(raw))
	actual, err := currentSpendGuardConfig()
	require.NoError(t, err)
	assert.Equal(t, config, actual)

	config.KeyHour = 225
	raw, err = common.Marshal(config)
	require.NoError(t, err)
	common.OptionMap[SpendGuardOption] = string(raw)
	actual, err = currentSpendGuardConfig()
	require.NoError(t, err)
	assert.Equal(t, config, actual)
}

func TestSpendGuardWindows(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	defer client.Close()
	start := time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC)
	server.SetTime(start)
	run := func(id string, user, key int, op string, halfDollars int) string {
		v, err := spendLimiter.Run(context.Background(), client, []string{"receipt:" + id}, op, user, key, false, halfDollars*500000, 10000, 86400, 2500, 10000, 5000, 1000, 2500, 2, 80, 100).Text()
		require.NoError(t, err)
		return v
	}
	require.Equal(t, "ok:key-hour=80%", run("a", 1, 1, "open", 16))
	assert.Equal(t, "ok:", run("a", 1, 1, "raise", 16))
	assert.Equal(t, "limit", run("a", 1, 1, "raise", 21))
	assert.Equal(t, "ok:key-hour=100%", run("a", 1, 1, "raise", 20))
	assert.Equal(t, "limit", run("b", 1, 1, "open", 1))
	assert.Equal(t, "ok:", run("a", 1, 1, "finish", 10))
	assert.Equal(t, "ok", run("a", 1, 1, "finish", 0))
	assert.Equal(t, "limit", run("b", 1, 1, "open", 11))
	assert.Equal(t, "ok:", run("b", 1, 1, "open", 10))
	server.SetTime(start.Add(time.Hour))
	assert.Contains(t, run("c", 1, 1, "open", 20), "key-day=80%")
	server.SetTime(start.Add(2 * time.Hour))
	assert.Contains(t, run("d", 1, 1, "open", 10), "key-day=100%")
	assert.Equal(t, "limit", run("e", 1, 1, "open", 1))
	assert.Contains(t, run("f", 1, 2, "open", 20), "ok:")
	assert.Contains(t, run("g", 1, 3, "open", 20), "platform-hour=100%")
	assert.Equal(t, "limit", run("h", 2, 4, "open", 1))
	server.SetTime(start.Add(3 * time.Hour))
	assert.Contains(t, run("i", 1, 2, "open", 10), "user-day=100%")
	assert.Equal(t, "limit", run("j", 1, 5, "open", 1))
	for hour := range 2 {
		server.SetTime(start.Add(time.Duration(4+hour) * time.Hour))
		for k, amount := range []int{20, 20, 10} {
			id := 10 + hour*3 + k
			assert.Contains(t, run(fmt.Sprint(id), id, id, "open", amount), "ok:")
		}
	}
	server.SetTime(start.Add(6*time.Hour - time.Second))
	assert.Equal(t, "limit", run("l", 7, 7, "open", 1))
	server.SetTime(start.Add(6 * time.Hour)) // Midnight in Tokyo.
	assert.Equal(t, "ok:", run("m", 1, 1, "open", 1))
	assert.Equal(t, "ok:", run("b", 1, 1, "finish", 0))
	assert.Equal(t, "limit", run("n", 1, 1, "open", 20))
}

func TestSpendGuardConcurrentAdmission(t *testing.T) {
	server := miniredis.RunT(t)
	server.SetTime(time.Date(2026, 12, 13, 8, 1, 0, 0, time.UTC))
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	defer client.Close()
	var wg sync.WaitGroup
	results := make([]string, 32)
	for i := range results {
		wg.Go(func() {
			v, err := spendLimiter.Run(context.Background(), client, []string{fmt.Sprint(i)}, "open", 1, 1, false, 500000, 10000, 86400, 2500, 10000, 5000, 1000, 2500, 2, 80, 100).Text()
			assert.NoError(t, err)
			results[i] = v
		})
	}
	wg.Wait()
	counts := map[string]int{}
	for _, v := range results {
		counts[v]++
	}
	assert.Equal(t, map[string]int{"ok:": 18, "ok:key-hour=80%": 1, "ok:key-hour=100%": 1, "limit": 12}, counts)
}

func TestSpendGuardVideo(t *testing.T) {
	server := miniredis.RunT(t)
	previous, enabled, unit := common.RDB, spendGuardEnabled, common.QuotaPerUnit
	client := redis.NewClient(&redis.Options{Addr: server.Addr(), MaxRetries: -1})
	common.RDB, common.QuotaPerUnit = client, 500000
	t.Cleanup(func() { common.RDB, spendGuardEnabled, common.QuotaPerUnit = previous, enabled, unit; client.Close() })
	t.Setenv("SPEND_GUARD_ENABLED", "true")
	require.NoError(t, InitSpendGuard())
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/videos", nil)
	info := &relaycommon.RelayInfo{UserId: 1, TokenId: 2, TaskRelayInfo: &relaycommon.TaskRelayInfo{Action: constant.TaskActionTextToVideo}}
	info.PublicTaskID = "first"
	first, apiErr := openSpendReservation(c, info, 500000)
	require.Nil(t, apiErr)
	require.Nil(t, first.update("pending", 500000, ""))
	info.PublicTaskID = "second"
	info.TokenId = 3
	second, apiErr := openSpendReservation(c, info, 500000)
	require.Nil(t, apiErr)
	info.PublicTaskID = "third"
	_, apiErr = openSpendReservation(c, info, 1)
	require.NotNil(t, apiErr)
	assert.Equal(t, 429, apiErr.StatusCode)
	FinishTaskSpend(&model.Task{TaskID: "first", UserId: 1, Quota: 1000000})
	third, apiErr := openSpendReservation(c, info, 500000)
	require.Nil(t, apiErr)
	session := BillingSession{guard: second}
	session.Refund(c)
	session.Refund(c)
	require.Nil(t, third.update("finish", 0, ""))
	info.PublicTaskID = "large"
	info.TokenId = 2
	_, apiErr = openSpendReservation(c, info, 9*500000)
	require.NotNil(t, apiErr)
	assert.Equal(t, 429, apiErr.StatusCode)
	server.Close()
	_, apiErr = openSpendReservation(c, info, 500000)
	require.NotNil(t, apiErr)
	assert.Equal(t, 503, apiErr.StatusCode)
}

func TestSpendGuardBillingSession(t *testing.T) {
	truncate(t)
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	previous, enabled, unit := common.RDB, spendGuardEnabled, common.QuotaPerUnit
	t.Cleanup(func() { common.RDB, spendGuardEnabled, common.QuotaPerUnit = previous, enabled, unit; client.Close() })
	const dollar = 500000
	common.RDB, spendGuardEnabled, common.QuotaPerUnit = client, true, dollar
	seedUser(t, 4101, 100*dollar)
	seedToken(t, 4102, 4101, "guard-test", 100*dollar)
	c := newBillingTestContext(t)
	newInfo := func() *relaycommon.RelayInfo {
		info := &relaycommon.RelayInfo{UserId: 4101, TokenId: 4102, TokenKey: "guard-test", ForcePreConsume: true}
		info.UserSetting.BillingPreference = "wallet_only"
		return info
	}
	info := newInfo()
	require.Nil(t, PreConsumeBilling(c, 2*dollar, info))
	require.Nil(t, PreConsumeBilling(c, 5*dollar, info))
	require.NoError(t, info.Billing.Settle(3*dollar))
	require.NoError(t, info.Billing.Settle(3*dollar))
	rejected := PreConsumeBilling(c, 8*dollar, newInfo())
	require.NotNil(t, rejected)
	assert.Equal(t, 429, rejected.StatusCode)
	assert.Equal(t, 97*dollar, getUserQuota(t, 4101))
	assert.Equal(t, 97*dollar, getTokenRemainQuota(t, 4102))
	info = newInfo()
	require.Nil(t, PreConsumeBilling(c, dollar, info))
	require.NoError(t, info.Billing.Settle(2*dollar))
	assert.Equal(t, 95*dollar, getUserQuota(t, 4101))
}

func TestSpendGuardLiveSettings(t *testing.T) {
	server := miniredis.RunT(t)
	now := time.Date(2026, 12, 13, 14, 50, 0, 0, time.UTC)
	server.SetTime(now)
	client := redis.NewClient(&redis.Options{Addr: server.Addr(), MaxRetries: -1})
	oldDB, oldEnabled, oldUnit, oldMap := common.RDB, spendGuardEnabled, common.QuotaPerUnit, common.OptionMap
	t.Cleanup(func() {
		common.RDB, spendGuardEnabled, common.QuotaPerUnit, common.OptionMap = oldDB, oldEnabled, oldUnit, oldMap
		client.Close()
	})
	common.RDB, spendGuardEnabled, common.QuotaPerUnit, common.OptionMap = client, true, 500000, map[string]string{}
	ctx := context.Background()
	status, err := ReadSpendGuard(ctx, 0, 0)
	require.NoError(t, err)
	require.NotNil(t, status.Usage)
	assert.Nil(t, status.Usage.KeyDay)
	assert.Nil(t, status.Usage.UserDay)
	assert.Equal(t, now.Add(10*time.Minute).Unix(), status.Usage.DayReset)
	assert.Equal(t, status.Usage.DayReset, status.Usage.HourReset)
	r := &spendReservation{id: "one", user: 1, token: 2}
	require.Nil(t, r.update("open", 500000, ""))
	require.Nil(t, r.update("finish", 250000, ""))
	cfg := status.Config
	cfg.KeyHour = 50
	raw, err := common.Marshal(cfg)
	require.NoError(t, err)
	common.OptionMap[SpendGuardOption] = string(raw)
	status, err = ReadSpendGuard(ctx, 1, 2)
	require.NoError(t, err)
	require.NotNil(t, status.Usage)
	assert.Equal(t, int64(500000), status.Usage.PlatformHour)
	assert.Equal(t, status.Usage.PlatformHour, status.Usage.PlatformDay)
	assert.Equal(t, int64(500000), *status.Usage.UserDay)
	assert.Equal(t, int64(500000), *status.Usage.KeyDay)
	assert.Equal(t, int64(500000), *status.Usage.KeyHour)
	next := &spendReservation{id: "two", user: 1, token: 2}
	denial := next.update("open", 1, "")
	require.NotNil(t, denial)
	assert.Equal(t, 429, denial.StatusCode)
	delete(common.OptionMap, SpendGuardOption)
	require.Nil(t, next.update("open", 1, ""))
	server.SetTime(now.Add(10 * time.Minute))
	status, err = ReadSpendGuard(ctx, 1, 2)
	require.NoError(t, err)
	require.NotNil(t, status.Usage)
	assert.Zero(t, status.Usage.PlatformHour)
	assert.Zero(t, *status.Usage.KeyDay)
	server.Close()
	status, err = ReadSpendGuard(ctx, 1, 2)
	require.NoError(t, err)
	assert.Nil(t, status.Usage)
}

func TestSpendGuardCustomThresholds(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	defer client.Close()
	run := func(id string, video bool, amount int) string {
		result, err := spendLimiter.Run(t.Context(), client, []string{id}, "open", 1, 2, video, amount, 10000, 86400, 4000, 12000, 6000, 1000, 3000, 1, 70, 95).Text()
		require.NoError(t, err)
		return result
	}
	assert.Equal(t, "ok:key-hour=70%", run("first", true, 7000000))
	assert.Equal(t, "video", run("second", true, 1000000))
	assert.Equal(t, "ok:key-hour=95%", run("third", false, 2500000))
	assert.Equal(t, "ok:", run("fourth", false, 500000))
	assert.Equal(t, "limit", run("fifth", false, 10000))
}
