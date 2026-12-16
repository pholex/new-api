package controller

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func runRedemptionTests(t *testing.T, test func(t *testing.T, db, logDB *gorm.DB)) {
	t.Helper()
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			var driver, logDriver gorm.Dialector
			dbType := common.DatabaseTypeSQLite
			switch dialect {
			case "sqlite":
				driver = sqlite.Open(":memory:")
				logDriver = sqlite.Open(":memory:")
			case "mysql":
				dsn := os.Getenv("TEST_MYSQL_DSN")
				if dsn == "" {
					t.Skip("TEST_MYSQL_DSN is not configured")
				}
				driver = mysql.Open(dsn)
				logDSN := os.Getenv("TEST_MYSQL_LOG_DSN")
				if logDSN == "" {
					logDSN = dsn
				}
				logDriver = mysql.Open(logDSN)
				dbType = common.DatabaseTypeMySQL
			case "postgres":
				dsn := os.Getenv("TEST_POSTGRES_DSN")
				if dsn == "" {
					t.Skip("TEST_POSTGRES_DSN is not configured")
				}
				driver = postgres.Open(dsn)
				logDSN := os.Getenv("TEST_POSTGRES_LOG_DSN")
				if logDSN == "" {
					logDSN = dsn
				}
				logDriver = postgres.Open(logDSN)
				dbType = common.DatabaseTypePostgreSQL
			}
			db, err := gorm.Open(driver, &gorm.Config{})
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			sqlDB.SetMaxOpenConns(1)
			t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
			var version string
			query := "SELECT version()"
			if dialect == "sqlite" {
				query = "SELECT sqlite_version()"
			}
			require.NoError(t, db.Raw(query).Scan(&version).Error)
			t.Logf("database version: %s", version)

			logDB, err := gorm.Open(logDriver, &gorm.Config{})
			require.NoError(t, err)
			logSQL, err := logDB.DB()
			require.NoError(t, err)
			logSQL.SetMaxOpenConns(1)
			t.Cleanup(func() { require.NoError(t, logSQL.Close()) })
			previousDB, previousLogDB := model.DB, model.LOG_DB
			previousMain, previousLog := common.MainDatabaseType(), common.LogDatabaseType()
			previousRedis := common.RedisEnabled
			model.DB, model.LOG_DB = db, logDB
			common.SetDatabaseTypes(dbType, dbType)
			common.RedisEnabled = false
			t.Cleanup(func() {
				model.DB, model.LOG_DB = previousDB, previousLogDB
				common.SetDatabaseTypes(previousMain, previousLog)
				common.RedisEnabled = previousRedis
			})
			for _, table := range []any{&model.User{}, &model.UserSession{}, &model.UserAccessToken{}, &model.Redemption{}} {
				require.False(t, db.Migrator().HasTable(table), "use an empty test database")
				require.NoError(t, db.AutoMigrate(table))
				t.Cleanup(func() { require.NoError(t, db.Migrator().DropTable(table)) })
			}
			for _, table := range []any{&model.AuditLog{}, &model.Log{}} {
				require.False(t, logDB.Migrator().HasTable(table), "use an empty test log database")
				require.NoError(t, logDB.AutoMigrate(table))
				t.Cleanup(func() { require.NoError(t, logDB.Migrator().DropTable(table)) })
			}
			test(t, db, logDB)
		})
	}
}

func TestDeleteRedemptionBatch(t *testing.T) {
	runRedemptionTests(t, func(t *testing.T, db, logDB *gorm.DB) {
		admin := model.User{Username: "redemption-audit-admin", Password: "unused", Role: common.RoleAdminUser, Status: common.UserStatusEnabled, Group: "default"}
		require.NoError(t, db.Create(&admin).Error)
		_, token := createAccessTokenTestSession(t, admin.Id, "batch-session")
		codes := make([]model.Redemption, 16)
		for index := range codes {
			codes[index] = model.Redemption{Name: "selected", Key: fmt.Sprintf("%032d", index+1), Quota: 100, Status: common.RedemptionCodeStatusEnabled}
		}
		codes[1].Status = common.RedemptionCodeStatusUsed
		codes[15].Name = "unselected"
		codes[15].Status = common.RedemptionCodeStatusDisabled
		require.NoError(t, model.DB.Create(&codes).Error)
		router := gin.New()
		router.Use(middleware.RequestId())
		router.POST("/api/redemption/batch", middleware.AdminAuth(), DeleteRedemptionBatch)

		overLimit := make([]int, 1001)
		for index := range overLimit {
			overLimit[index] = codes[0].Id
		}
		oversized, err := common.Marshal(map[string]any{"ids": overLimit})
		require.NoError(t, err)
		for _, body := range []string{"{}", `{"ids":[]}`, `{"ids":null}`, `{"ids":[0]}`, `{"ids":[1,-1]}`, `{"ids":["1"]}`, "{", string(oversized)} {
			t.Run("invalid_"+body[:min(len(body), 30)], func(t *testing.T) {
				response := httptest.NewRecorder()
				request := httptest.NewRequest(http.MethodPost, "/api/redemption/batch", bytes.NewBufferString(body))
				request.Header.Set("Authorization", "Bearer "+token)
				router.ServeHTTP(response, request)
				var result struct {
					Success bool `json:"success"`
				}
				require.NoError(t, common.Unmarshal(response.Body.Bytes(), &result))
				assert.False(t, result.Success)
				var count int64
				require.NoError(t, model.DB.Model(&model.Redemption{}).Count(&count).Error)
				assert.EqualValues(t, 16, count)
				var events []model.AuditLog
				require.NoError(t, logDB.Where("request_id = ? AND category = ?", response.Header().Get(common.RequestIdKey), model.AuditCategoryOperation).Find(&events).Error)
				require.Len(t, events, 1)
				assert.False(t, events[0].Success)
				assert.Equal(t, "redemption.delete_batch", events[0].Action)
			})
		}
		_, err = model.BatchDeleteRedemptions(nil)
		require.Error(t, err)
		requestedIDs := make([]int, 0, 17)
		for _, code := range codes[:15] {
			requestedIDs = append(requestedIDs, code.Id)
		}
		requestedIDs = append(requestedIDs, codes[0].Id, 999999)
		payload, err := common.Marshal(map[string]any{"ids": requestedIDs})
		require.NoError(t, err)
		for _, expectedCount := range []int64{15, 0} {
			response := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodPost, "/api/redemption/batch", bytes.NewReader(payload))
			request.Header.Set("Authorization", "Bearer "+token)
			router.ServeHTTP(response, request)
			assert.Equal(t, http.StatusOK, response.Code)
			var result struct {
				Success bool  `json:"success"`
				Data    int64 `json:"data"`
			}
			require.NoError(t, common.Unmarshal(response.Body.Bytes(), &result))
			assert.True(t, result.Success)
			assert.Equal(t, expectedCount, result.Data)
			var events []model.AuditLog
			require.NoError(t, logDB.Where("request_id = ? AND category = ?", response.Header().Get(common.RequestIdKey), model.AuditCategoryOperation).Find(&events).Error)
			require.Len(t, events, 1, "one operation event, without a duplicate single-delete fallback")
			event := events[0]
			assert.Equal(t, "redemption.delete_batch", event.Action)
			assert.Equal(t, fmt.Sprintf("Batch deleted %d redemption codes", expectedCount), event.Content)
			assert.True(t, event.Success)
			assert.Equal(t, admin.Id, event.UserId)
			assert.Equal(t, "/api/redemption/batch", event.Route)
			require.NotNil(t, event.Other.Op)
			encoded, err := common.Marshal(event.Other.Op.Params)
			require.NoError(t, err)
			var params struct {
				Count int64 `json:"count"`
				Total int   `json:"total"`
				IDs   []int `json:"requested_redemption_ids"`
			}
			require.NoError(t, common.Unmarshal(encoded, &params))
			assert.Equal(t, expectedCount, params.Count)
			assert.Equal(t, len(requestedIDs), params.Total)
			assert.Equal(t, requestedIDs, params.IDs)
			encoded, err = common.Marshal(event)
			require.NoError(t, err)
			assert.NotContains(t, string(encoded), token)
			for _, code := range codes {
				assert.NotContains(t, string(encoded), code.Key)
			}
		}
		var active []model.Redemption
		require.NoError(t, model.DB.Find(&active).Error)
		require.Len(t, active, 1)
		assert.Equal(t, codes[15], active[0])
		var all []model.Redemption
		require.NoError(t, model.DB.Unscoped().Order("id").Find(&all).Error)
		require.Len(t, all, 16)
		for _, code := range all[:15] {
			assert.True(t, code.DeletedAt.Valid)
		}
		assert.False(t, all[15].DeletedAt.Valid)
	})
}

func TestAssignRedemption(t *testing.T) {
	runRedemptionTests(t, func(t *testing.T, db, logDB *gorm.DB) {
		payment := operation_setting.GetPaymentSetting()
		previous := *payment
		t.Cleanup(func() { *payment = previous })
		payment.ComplianceTermsVersion = operation_setting.CurrentComplianceTermsVersion
		payment.ComplianceConfirmed = true
		root := model.User{Username: "operator", Role: common.RoleRootUser}
		admin := model.User{Username: "admin", Role: common.RoleAdminUser}
		target := model.User{Username: "recipient", Quota: 50}
		disabled := model.User{Username: "disabled", Status: common.UserStatusDisabled}
		deleted := model.User{Username: "deleted"}
		full := model.User{Username: "full", Quota: common.MaxWalletQuota}
		for _, u := range []*model.User{&root, &admin, &target, &disabled, &deleted, &full} {
			u.AffCode = u.Username
			require.NoError(t, db.Create(u).Error)
		}
		require.NoError(t, db.Delete(&deleted).Error)
		_, session := createAccessTokenTestSession(t, root.Id, "root-session")
		_, adminSession := createAccessTokenTestSession(t, admin.Id, "admin-session")
		pat, _ := createScopedAccessToken(t, root.Id, common.GetTimestamp()+3600, "redemption:write")
		codes := []model.Redemption{
			{Key: common.GetUUID(), Quota: 100, UserId: admin.Id},
			{Key: common.GetUUID(), Quota: 100, ExpiredTime: common.GetTimestamp() - 1},
			{Key: common.GetUUID(), Quota: 100, Status: common.RedemptionCodeStatusDisabled},
			{Key: common.GetUUID(), Quota: 100},
			{Key: common.GetUUID(), Quota: 100},
		}
		require.NoError(t, db.Create(&codes).Error)
		require.NoError(t, db.Delete(&codes[3]).Error)
		code := codes[0]
		const path = "/api/redemption/assign"
		router := gin.New()
		router.Use(middleware.RequestId())
		router.POST(path, middleware.RootAuth(), AssignRedemption)
		submit := func(token string, id, userID, quota int, want bool) *httptest.ResponseRecorder {
			t.Helper()
			body := fmt.Sprintf(`{"id":%d,"user_id":%d,"expected_quota":%d}`, id, userID, quota)
			response := accessTokenRequest(router, http.MethodPost, path, token, "", body)
			var result struct {
				Success bool `json:"success"`
			}
			require.NoError(t, common.Unmarshal(response.Body.Bytes(), &result))
			require.Equal(t, want, result.Success, response.Body.String())
			assert.NotContains(t, response.Body.String(), code.Key)
			return response
		}
		for _, token := range []string{adminSession, pat} {
			assert.Equal(t, http.StatusForbidden, submit(token, code.Id, target.Id, 100, false).Code)
		}
		payment.ComplianceConfirmed = false
		submit(session, code.Id, target.Id, 100, false)
		payment.ComplianceConfirmed = true
		for _, id := range []int{0, 99999, disabled.Id, deleted.Id, full.Id} {
			submit(session, code.Id, id, 100, false)
		}
		for _, invalid := range codes[1:4] {
			submit(session, invalid.Id, target.Id, 100, false)
		}
		stale := submit(session, code.Id, target.Id, 99, false)
		var rejected model.AuditLog
		require.NoError(t, logDB.Where("request_id = ?", stale.Header().Get(common.RequestIdKey)).First(&rejected).Error)
		assert.Equal(t, "redemption.assign", rejected.Action)
		assert.False(t, rejected.Success)
		submit(session, code.Id, target.Id, 0, false)
		before, err := model.GetRedemptionById(code.Id)
		require.NoError(t, err)
		require.Equal(t, code, *before)
		response := submit(session, code.Id, target.Id, 100, true)
		submit(session, code.Id, admin.Id, 100, false)
		require.Error(t, code.Update(), "a stale edit must not reopen a used code")
		_, err = model.Redeem(code.Key, admin.Id)
		require.Error(t, err)
		used, err := model.GetRedemptionById(code.Id)
		require.NoError(t, err)
		assert.Equal(t, common.RedemptionCodeStatusUsed, used.Status)
		assert.Equal(t, target.Id, used.UsedUserId)
		assert.Equal(t, admin.Id, used.UserId)
		assert.Positive(t, used.RedeemedTime)
		var recipient model.User
		require.NoError(t, db.First(&recipient, target.Id).Error)
		assert.Equal(t, 150, recipient.Quota)
		var logs []model.Log
		require.NoError(t, logDB.Find(&logs).Error)
		require.Len(t, logs, 1)
		assert.Equal(t, model.LogTypeTopup, logs[0].Type)
		assert.Equal(t, target.Id, logs[0].UserId)
		assert.NotContains(t, logs[0].Content, code.Key)
		var events []model.AuditLog
		require.NoError(t, logDB.Where("request_id = ?", response.Header().Get(common.RequestIdKey)).Find(&events).Error)
		require.Len(t, events, 1)
		event := events[0]
		assert.True(t, event.Success)
		assert.Equal(t, root.Id, event.UserId)
		assert.Equal(t, "redemption.assign", event.Action)
		require.NotNil(t, event.Other.Op)
		params, err := common.Marshal(event.Other.Op.Params)
		require.NoError(t, err)
		var assignment struct {
			Target int    `json:"target_user_id"`
			Code   int    `json:"redemption_id"`
			Quota  string `json:"quota"`
		}
		require.NoError(t, common.Unmarshal(params, &assignment))
		assert.Equal(t, target.Id, assignment.Target)
		assert.Equal(t, code.Id, assignment.Code)
		assert.NotEmpty(t, assignment.Quota)
		raw, err := common.Marshal(event)
		require.NoError(t, err)
		assert.NotContains(t, string(raw), code.Key)

		// An administrator and the code holder race for the same remaining code.
		if common.MainDatabaseType() != common.DatabaseTypeSQLite {
			sqlDB, err := db.DB()
			require.NoError(t, err)
			sqlDB.SetMaxOpenConns(3)
		}
		var wg sync.WaitGroup
		var assignErr, secondErr, redeemErr error
		wg.Go(func() { _, assignErr = model.AssignRedemption(codes[4].Id, target.Id, 100) })
		wg.Go(func() { _, secondErr = model.AssignRedemption(codes[4].Id, admin.Id, 100) })
		wg.Go(func() { _, redeemErr = model.Redeem(codes[4].Key, admin.Id) })
		wg.Wait()
		successes := 0
		for _, err := range []error{assignErr, secondErr, redeemErr} {
			if err == nil {
				successes++
			} else {
				assert.ErrorIs(t, err, model.ErrRedeemFailed)
			}
		}
		assert.Equal(t, 1, successes)
		var total int
		require.NoError(t, db.Model(&model.User{}).Where("id IN ?", []int{admin.Id, target.Id}).Select("SUM(quota)").Scan(&total).Error)
		assert.Equal(t, 250, total)
	})
}
