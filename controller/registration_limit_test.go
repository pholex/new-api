package controller

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func registrationFixture(t *testing.T) (*miniredis.Miniredis, *gin.Engine) {
	t.Helper()
	t.Setenv("REGISTRATION_RATE_LIMIT_ENABLED", "true")
	previous, enabled := common.RDB, common.RedisEnabled
	registration, password := common.RegisterEnabled, common.PasswordRegisterEnabled
	email, token := common.EmailVerificationEnabled, constant.GenerateDefaultToken
	turnstile := common.TurnstileCheckEnabled
	server := miniredis.RunT(t)
	server.SetTime(time.Unix(1800000000, 0))
	client := redis.NewClient(&redis.Options{Addr: server.Addr(), MaxRetries: -1})
	common.RedisEnabled, common.RDB = true, client
	common.RegisterEnabled, common.PasswordRegisterEnabled = true, true
	common.EmailVerificationEnabled, constant.GenerateDefaultToken = true, false
	common.TurnstileCheckEnabled = false
	t.Cleanup(func() {
		common.RDB, common.RedisEnabled = previous, enabled
		common.RegisterEnabled, common.PasswordRegisterEnabled = registration, password
		common.EmailVerificationEnabled, constant.GenerateDefaultToken = email, token
		common.TurnstileCheckEnabled = turnstile
		client.Close()
	})
	router := gin.New()
	require.NoError(t, router.SetTrustedProxies(nil))
	router.POST("/register", middleware.TurnstileCheck(), Register)
	return server, router
}

func registerRequest(router http.Handler, ip, name, email string, cookie *http.Cookie) *httptest.ResponseRecorder {
	body := fmt.Sprintf(`{"username":%q,"password":"test-password","email":%q,"verification_code":"123456"}`, name, email)
	req := httptest.NewRequest("POST", "https://example.org/register", strings.NewReader(body))
	req.RemoteAddr = net.JoinHostPort(ip, "1234")
	req.Header.Set("X-Forwarded-For", "192.0.2.200")
	if cookie != nil {
		req.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func TestRedisRegistrationWindows(t *testing.T) {
	server, router := registrationFixture(t)
	const ip = "192.0.2.1"
	for range 3 {
		require.Equal(t, 200, registerRequest(router, ip, "user", "", nil).Code)
	}
	denied := registerRequest(router, "::ffff:192.0.2.1", "user", "", nil)
	require.Equal(t, 429, denied.Code)
	assert.Equal(t, "600", denied.Header().Get("Retry-After"))
	server.SetTime(time.Unix(1800000600, 0))
	for range 2 {
		require.Equal(t, 200, registerRequest(router, ip, "user", "", nil).Code)
	}
	denied = registerRequest(router, ip, "user", "", nil)
	require.Equal(t, 429, denied.Code)
	assert.Equal(t, "85800", denied.Header().Get("Retry-After"))
	server.SetTime(time.Unix(1800086400, 0))
	assert.Equal(t, 200, registerRequest(router, ip, "user", "", nil).Code)
	server.Close()
	require.Equal(t, 503, registerRequest(router, ip, "user", "", nil).Code)
	common.RDB = nil
	require.Equal(t, 503, registerRequest(router, ip, "user", "", nil).Code)
	t.Setenv("REGISTRATION_RATE_LIMIT_ENABLED", "false")
	assert.Equal(t, 200, registerRequest(router, ip, "user", "", nil).Code)
}

func TestRedisRegistrationDistributed(t *testing.T) {
	for _, prefix := range []string{"192.0.2.", "2001:db8::"} {
		t.Run(prefix, func(t *testing.T) {
			server, router := registrationFixture(t)
			for i := range 10 {
				require.Equal(t, 200, registerRequest(router, fmt.Sprint(prefix, i+1), "user", "", nil).Code)
			}
			require.Equal(t, 429, registerRequest(router, "198.51.100.1", "user", "", nil).Code)
			server.SetTime(time.Unix(1800000060, 0))
			require.Equal(t, 429, registerRequest(router, prefix+"11", "user", "", nil).Code)
			require.Equal(t, 200, registerRequest(router, "198.51.100.1", "user", "", nil).Code)
		})
	}
	server, router := registrationFixture(t)
	for i := range 3 {
		require.Equal(t, 200, registerRequest(router, fmt.Sprintf("192.0.%d.1", i), "user", "Test@example.org", nil).Code)
	}
	blocked := registerRequest(router, "198.51.100.1", "user", " test@EXAMPLE.org ", nil)
	require.Equal(t, 429, blocked.Code)
	assert.Equal(t, "3600", blocked.Header().Get("Retry-After"))
	assert.NotContains(t, strings.Join(server.Keys(), " "), "example.org")
}

func TestRedisRegistrationCreatesAccounts(t *testing.T) {
	db := setupManageUserTestDB(t)
	_, router := registrationFixture(t)
	const ip = "192.0.2.1"
	var browser *http.Cookie
	for i := range 3 {
		name := fmt.Sprint("signup", i)
		email := name + "@example.org"
		common.RegisterVerificationCodeWithKey(email, "123456", common.EmailVerificationPurpose)
		defer common.DeleteKey(email, common.EmailVerificationPurpose)
		res := registerRequest(router, ip, name, email, browser)
		if i == 2 {
			require.Equal(t, 429, res.Code)
			require.Equal(t, 429, registerRequest(router, "198.51.100.1", name, email, browser).Code)
			assert.True(t, common.VerifyCodeWithKey(email, "123456", common.EmailVerificationPurpose))
			break
		}
		require.Equal(t, 200, res.Code)
		require.Contains(t, res.Body.String(), `"success":true`)
		assert.False(t, common.VerifyCodeWithKey(email, "123456", common.EmailVerificationPurpose))
		cookies := res.Result().Cookies()
		require.Len(t, cookies, 1)
		browser = cookies[0]
		assert.True(t, browser.HttpOnly && browser.Secure && browser.SameSite == http.SameSiteStrictMode)
	}
	var count int64
	require.NoError(t, db.Model(&model.User{}).Count(&count).Error)
	assert.Equal(t, int64(2), count)
}

func TestRedisRegistrationConcurrentReservations(t *testing.T) {
	_, router := registrationFixture(t)
	router.POST("/reserve", func(c *gin.Context) {
		if slot, ok := reserveRegistration(c, c.ClientIP()); ok {
			if c.Query("rollback") != "" {
				slot.release()
				slot.release()
			}
			c.Status(204)
		}
	})
	reserve := func(i int, suffix string) int {
		req := httptest.NewRequest("POST", "/reserve"+suffix, nil)
		req.RemoteAddr = fmt.Sprintf("192.0.2.%d:1234", i)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w.Code
	}
	require.Equal(t, 204, reserve(1, ""))
	require.Equal(t, 204, reserve(1, "?rollback=1"))
	require.Equal(t, 204, reserve(1, ""))
	require.Equal(t, 429, reserve(1, ""))
	var accepted, denied atomic.Int32
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			switch reserve(i+2, "") {
			case 204:
				accepted.Add(1)
			case 429:
				denied.Add(1)
			}
		})
	}
	wg.Wait()
	assert.Equal(t, int32(18), accepted.Load())
	assert.Equal(t, int32(2), denied.Load())
}

func TestRedisRegistrationFailedInsert(t *testing.T) {
	db := setupManageUserTestDB(t)
	_, router := registrationFixture(t)
	common.EmailVerificationEnabled = false
	const ip = "192.0.2.14"
	const callback = "registration_test:fail_insert"
	require.NoError(t, db.Callback().Create().Before("gorm:create").Register(callback, func(tx *gorm.DB) {
		tx.AddError(errors.New("private database failure"))
	}))
	failed := registerRequest(router, ip, "failed", "", nil)
	require.Contains(t, failed.Body.String(), `"success":false`)
	assert.NotContains(t, failed.Body.String(), "private database failure")
	require.NoError(t, db.Callback().Create().Remove(callback))
	for _, name := range []string{"account1", "account2"} {
		res := registerRequest(router, ip, name, "", nil)
		require.Contains(t, res.Body.String(), `"success":true`)
	}
}

func TestRedisRegistrationGuards(t *testing.T) {
	server, router := registrationFixture(t)
	const email = "expired@example.org"
	previous := common.VerificationValidMinutes
	t.Cleanup(func() {
		common.VerificationValidMinutes = previous
		common.DeleteKey(email, common.EmailVerificationPurpose)
	})
	common.RegisterVerificationCodeWithKey(email, "123456", common.EmailVerificationPurpose)
	common.RegisterEnabled = false
	closed := registerRequest(router, "192.0.2.2", "closed", email, nil)
	require.Contains(t, closed.Body.String(), "New user registration has been disabled")
	common.RegisterEnabled = true
	common.TurnstileCheckEnabled = true
	challenge := registerRequest(router, "192.0.2.2", "challenge", email, nil)
	require.Contains(t, challenge.Body.String(), "Turnstile token is empty")
	require.Empty(t, server.Keys())
	common.TurnstileCheckEnabled = false
	common.VerificationValidMinutes = 0
	expired := registerRequest(router, "192.0.2.2", "expired", email, nil)
	require.Contains(t, expired.Body.String(), "Verification code is incorrect or has expired")
}
