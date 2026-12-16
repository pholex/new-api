package controller

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/service/authz"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/alicebob/miniredis/v2"
	"github.com/go-redis/redis/v8"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupManageUserTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	require.NoError(t, i18n.Init())
	previousDB, previousLogDB := model.DB, model.LOG_DB
	previousRedisEnabled, previousSecret := common.RedisEnabled, common.SessionSecret
	previousMainDatabaseType, previousLogDatabaseType := common.MainDatabaseType(), common.LogDatabaseType()
	dialect := os.Getenv("TEST_MANAGE_USER_DIALECT")
	if dialect == "" {
		dialect = "sqlite"
	}
	databaseTypes := map[string]common.DatabaseType{
		"sqlite": common.DatabaseTypeSQLite, "mysql": common.DatabaseTypeMySQL, "postgres": common.DatabaseTypePostgreSQL,
	}
	require.Contains(t, databaseTypes, dialect)
	dsn := os.Getenv("TEST_" + strings.ToUpper(dialect) + "_DSN")
	db, _ := newAuditTestDatabase(t, dialect, dsn)
	logDB := db
	if os.Getenv("TEST_MANAGE_USER_SEPARATE_LOG_DB") == "1" {
		logDB, _ = newAuditTestDatabase(t, dialect, dsn)
	}
	model.DB, model.LOG_DB = db, logDB
	common.RedisEnabled = false
	common.SessionSecret = "manage-user-test-secret"
	common.SetDatabaseTypes(databaseTypes[dialect], databaseTypes[dialect])

	t.Cleanup(func() {
		model.DB, model.LOG_DB = previousDB, previousLogDB
		common.RedisEnabled, common.SessionSecret = previousRedisEnabled, previousSecret
		common.SetDatabaseTypes(previousMainDatabaseType, previousLogDatabaseType)
		sqlDB, err := db.DB()
		if err == nil {
			_ = sqlDB.Close()
		}
		if logDB != db {
			sqlLogDB, err := logDB.DB()
			if err == nil {
				_ = sqlLogDB.Close()
			}
		}
	})
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.UserSession{}, &model.CasbinRule{}, &model.AuthzRole{}, &model.AuthFlow{}, &model.TwoFA{}, &model.PasskeyCredential{}, &model.UserAccessToken{}))
	require.NoError(t, logDB.AutoMigrate(&model.Log{}, &model.AuditLog{}))
	versionQuery := "SELECT version()"
	if dialect == "sqlite" {
		versionQuery = "SELECT sqlite_version()"
	}
	var version string
	require.NoError(t, db.Raw(versionQuery).Scan(&version).Error)
	t.Logf("database: %s %s, separate log database: %v", dialect, version, logDB != db)
	return db
}

func performManageUserRequest(t *testing.T, body string) *httptest.ResponseRecorder {
	t.Helper()
	return performVerifiedManageUserRequest(t, body, service.AuthIdentity{UserID: 9999}, "")
}

// performVerifiedManageUserRequest drives ManageUser as the root operator from
// a dashboard login session, carrying the step-up proof status or role changes need.
func performVerifiedManageUserRequest(t *testing.T, body string, identity service.AuthIdentity, proof string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/user/manage", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	if proof != "" {
		c.Request.Header.Set("X-Security-Proof", proof)
	}
	c.Set("id", identity.UserID)
	c.Set("role", common.RoleRootUser)
	c.Set("username", "root-operator")
	c.Set("session_id", identity.SessionID)
	c.Set("auth_version", identity.UserAuthVersion)
	c.Set("session_version", identity.SessionVersion)
	c.Set(common.RequestIdKey, "quota-test-request")
	ManageUser(c)
	return recorder
}

// manageUserProof signs the root operator in and issues a password-method proof
// bound to one ManageUser operation.
func manageUserProof(t *testing.T, db *gorm.DB, operation service.VerificationOperation) (service.AuthIdentity, string) {
	t.Helper()
	operator := createQuotaTestOperator(t, db, common.RoleRootUser)
	require.NoError(t, model.PublishUserAuthCache(operator.Id))
	bundle, err := service.CreateLoginSession(operator.Id, "password", "127.0.0.1", "manage-user-test")
	require.NoError(t, err)
	identity, err := service.ParseAccessToken(bundle.AccessToken)
	require.NoError(t, err)
	binding, err := service.BindVerificationOperation(operation)
	require.NoError(t, err)
	proof, _, err := service.IssueSecurityProof(identity, service.VerificationMethodPassword, binding)
	require.NoError(t, err)
	return identity, proof
}

func TestManageUserDisableAdvancesAuthVersionOnceAndRevokesSession(t *testing.T) {
	db := setupManageUserTestDB(t)
	now := time.Now().Unix()
	user := model.User{
		Username: "managed-disable-user", Password: "password", Role: common.RoleCommonUser,
		Status: common.UserStatusEnabled, Group: "default", AuthVersion: 1,
	}
	require.NoError(t, db.Create(&user).Error)
	require.NoError(t, db.Create(&model.UserSession{
		SID: "managed-disable-session", UserID: user.Id, Version: 1, UserAuthVersion: 1,
		Status: model.UserSessionStatusActive, RefreshHash: "refresh-hash", LoginMethod: "password",
		LastActiveAt: now, ExpiresAt: now + 3600,
	}).Error)

	identity, proof := manageUserProof(t, db, service.VerificationOperation{Scope: service.VerificationScopeAdminUserManage, Context: []byte(fmt.Sprintf(`{"user_id":%d,"action":"disable"}`, user.Id))})
	recorder := performVerifiedManageUserRequest(t, fmt.Sprintf(`{"id":%d,"action":"disable"}`, user.Id), identity, proof)
	assert.Equal(t, http.StatusOK, recorder.Code)
	assert.Contains(t, recorder.Body.String(), `"success":true`)

	var updated model.User
	require.NoError(t, db.First(&updated, user.Id).Error)
	assert.Equal(t, common.UserStatusDisabled, updated.Status)
	assert.EqualValues(t, 2, updated.AuthVersion)
	var session model.UserSession
	require.NoError(t, db.First(&session, "sid = ?", "managed-disable-session").Error)
	assert.Equal(t, model.UserSessionStatusRevoked, session.Status)
}

func TestManageUserDemoteAdvancesAuthVersionAndRevokesSessionsOnce(t *testing.T) {
	db := setupManageUserTestDB(t)
	previousMaster := common.IsMasterNode
	common.IsMasterNode = false
	t.Cleanup(func() { common.IsMasterNode = previousMaster })
	require.NoError(t, authz.Init(db))

	now := time.Now().Unix()
	user := model.User{
		Username: "managed-demote-user", Password: "password", Role: common.RoleAdminUser,
		Status: common.UserStatusEnabled, Group: "default", AuthVersion: 1,
	}
	require.NoError(t, db.Create(&user).Error)
	for _, sid := range []string{"managed-demote-session-one", "managed-demote-session-two"} {
		require.NoError(t, db.Create(&model.UserSession{
			SID: sid, UserID: user.Id, Version: 1, UserAuthVersion: 1,
			Status: model.UserSessionStatusActive, RefreshHash: "refresh-" + sid, LoginMethod: "password",
			LastActiveAt: now, ExpiresAt: now + 3600,
		}).Error)
	}

	sessionUpdateCount := 0
	require.NoError(t, db.Callback().Update().Before("gorm:update").Register("test:count_demote_session_updates", func(tx *gorm.DB) {
		if tx.Statement != nil && tx.Statement.Table == "user_sessions" {
			sessionUpdateCount++
		}
	}))

	identity, proof := manageUserProof(t, db, service.VerificationOperation{Scope: service.VerificationScopeAdminUserManage, Context: []byte(fmt.Sprintf(`{"user_id":%d,"action":"demote"}`, user.Id))})
	recorder := performVerifiedManageUserRequest(t, fmt.Sprintf(`{"id":%d,"action":"demote"}`, user.Id), identity, proof)
	assert.Equal(t, http.StatusOK, recorder.Code)
	assert.Contains(t, recorder.Body.String(), `"success":true`)

	var updated model.User
	require.NoError(t, db.First(&updated, user.Id).Error)
	assert.Equal(t, common.RoleCommonUser, updated.Role)
	assert.EqualValues(t, 2, updated.AuthVersion)
	var sessions []model.UserSession
	require.NoError(t, db.Where("user_id = ?", user.Id).Order("sid asc").Find(&sessions).Error)
	require.Len(t, sessions, 2)
	for _, session := range sessions {
		assert.Equal(t, model.UserSessionStatusRevoked, session.Status)
		assert.Equal(t, "admin_demote", session.RevokedReason)
	}
	assert.Equal(t, 1, sessionUpdateCount)
}

func TestManageUserDeleteReturnsImmediatelyAndUnknownActionFails(t *testing.T) {
	db := setupManageUserTestDB(t)
	deleted := model.User{
		Username: "managed-delete-user", Password: "password", Role: common.RoleCommonUser,
		Status: common.UserStatusEnabled, Group: "default", AuthVersion: 1, AffCode: "delete-aff",
	}
	require.NoError(t, db.Create(&deleted).Error)

	identity, proof := manageUserProof(t, db, service.VerificationOperation{Scope: service.VerificationScopeAdminUserDelete, Context: []byte(fmt.Sprintf(`{"user_id":%d}`, deleted.Id))})
	recorder := performVerifiedManageUserRequest(t, fmt.Sprintf(`{"id":%d,"action":"delete"}`, deleted.Id), identity, proof)
	assert.Contains(t, recorder.Body.String(), `"success":true`)
	var deletedCount int64
	require.NoError(t, db.Unscoped().Model(&model.User{}).Where("id = ? AND deleted_at IS NOT NULL", deleted.Id).Count(&deletedCount).Error)
	assert.EqualValues(t, 1, deletedCount)

	unchanged := model.User{
		Username: "managed-unknown-user", Password: "password", Role: common.RoleCommonUser,
		Status: common.UserStatusEnabled, Group: "default", AuthVersion: 1, AffCode: "unknown-aff",
	}
	require.NoError(t, db.Create(&unchanged).Error)
	recorder = performManageUserRequest(t, fmt.Sprintf(`{"id":%d,"action":"unknown"}`, unchanged.Id))
	assert.Contains(t, recorder.Body.String(), `"success":false`)
	require.NoError(t, db.First(&unchanged, unchanged.Id).Error)
	assert.EqualValues(t, 1, unchanged.AuthVersion)
	assert.Equal(t, common.UserStatusEnabled, unchanged.Status)
}

func createQuotaTestOperator(t *testing.T, db *gorm.DB, role int) model.User {
	t.Helper()
	if role == 0 {
		role = common.RoleRootUser
	}
	operator := model.User{Id: 9999, Username: "root-operator", Password: "root-operator-hash", Role: role, Status: common.UserStatusEnabled, AuthVersion: 1, AffCode: "root-operator-aff"}
	require.NoError(t, db.Create(&operator).Error)
	return operator
}

func TestManageUserQuotaRecordsTopupAndAudit(t *testing.T) {
	for _, tc := range []struct {
		name, mode, action, content string
		value, wantQuota            int
	}{
		{"add", "add", "user.quota_add", "Increased user quota by 500", 500, 1500},
		{"subtract", "subtract", "user.quota_subtract", "Decreased user quota by 500", 500, 500},
		{"override_up", "override", "user.quota_override", "Overrode user quota from 1000 to 1500", 1500, 1500},
		{"override_down", "override", "user.quota_override", "Overrode user quota from 1000 to 500", 500, 500},
		{"override_unchanged", "override", "user.quota_override", "Overrode user quota from 1000 to 1000", 1000, 1000},
		{"override_zero", "override", "user.quota_override", "Overrode user quota from 1000 to 0", 0, 0},
		{"override_negative", "override", "user.quota_override", "Overrode user quota from 1000 to -1", -1, -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := setupManageUserTestDB(t)
			user := model.User{Username: "quota-owner", Role: common.RoleCommonUser, Quota: 1000, AffCode: "quota-owner-aff"}
			require.NoError(t, db.Create(&user).Error)
			createQuotaTestOperator(t, db, common.RoleRootUser)

			recorder := performManageUserRequest(t, fmt.Sprintf(`{"id":%d,"action":"add_quota","mode":%q,"value":%d}`, user.Id, tc.mode, tc.value))
			assert.Equal(t, http.StatusOK, recorder.Code)
			require.Contains(t, recorder.Body.String(), `"success":true`)
			require.NoError(t, db.First(&user, user.Id).Error)
			assert.Equal(t, tc.wantQuota, user.Quota)

			logs, total, err := model.GetAllLogs(model.LogFilter{Type: model.LogTypeTopup}, 0, 20)
			require.NoError(t, err)
			assert.EqualValues(t, 1, total)
			require.Len(t, logs, 1)
			assert.Equal(t, user.Id, logs[0].UserId)
			assert.Equal(t, user.Username, logs[0].Username)
			assert.Equal(t, tc.content, logs[0].Content)
			model.FormatAdminLogs(logs)
			var other model.AuditOther
			require.NoError(t, common.UnmarshalJsonStr(logs[0].Other, &other))
			assert.Equal(t, &model.AuditAdminInfo{AdminID: 9999, AdminUsername: "root-operator", AdminRole: common.RoleRootUser, AuthMethod: "session"}, other.AdminInfo)

			logs, total, err = model.GetUserLogs(user.Id, model.LogFilter{Type: model.LogTypeTopup}, 0, 20)
			require.NoError(t, err)
			assert.EqualValues(t, 1, total)
			require.Len(t, logs, 1)
			other = model.AuditOther{}
			require.NoError(t, common.UnmarshalJsonStr(logs[0].Other, &other))
			assert.Nil(t, other.AdminInfo)
			require.NotNil(t, other.Op)
			assert.Equal(t, tc.action, other.Op.Action)
			params, err := common.Marshal(other.Op.Params)
			require.NoError(t, err)
			expectedParams := model.AuditFields{"target_user_id": user.Id, "target_username": user.Username, "mode": tc.mode, "requested_quota": tc.value, "from": 1000, "to": tc.wantQuota}
			if tc.mode != "override" {
				expectedParams["quota"] = tc.value
			}
			expected, err := common.Marshal(expectedParams)
			require.NoError(t, err)
			assert.JSONEq(t, string(expected), string(params))
			assert.Equal(t, "quota-test-request", logs[0].RequestId)
			assert.Empty(t, logs[0].Ip, "recipient logs must not disclose the administrator IP")

			logs, total, err = model.GetUserLogs(9999, model.LogFilter{Type: model.LogTypeTopup}, 0, 20)
			require.NoError(t, err)
			assert.Zero(t, total)
			assert.Empty(t, logs)
			var audits []model.AuditLog
			require.NoError(t, model.LOG_DB.Find(&audits).Error)
			require.Len(t, audits, 1)
			assert.Equal(t, 9999, audits[0].UserId)
			assert.Equal(t, "root-operator", audits[0].Username)
			assert.Equal(t, tc.action, audits[0].Action)
			assert.True(t, audits[0].Success)
			params, err = common.Marshal(audits[0].Other.Op.Params)
			require.NoError(t, err)
			assert.JSONEq(t, string(expected), string(params))
			assert.Equal(t, "quota-test-request", audits[0].RequestId)
		})
	}
}

func TestManageUserQuotaFailuresDoNotRecordTopup(t *testing.T) {
	for _, tc := range []struct {
		name, mode string
		value      int
		failUpdate bool
	}{
		{"zero_add", "add", 0, false},
		{"negative_subtract", "subtract", -1, false},
		{"invalid_mode", "invalid", 500, false},
		{"add_update_error", "add", 500, true},
		{"subtract_update_error", "subtract", 500, true},
		{"override_update_error", "override", 500, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := setupManageUserTestDB(t)
			createQuotaTestOperator(t, db, common.RoleRootUser)
			user := model.User{Username: "quota-owner", Role: common.RoleCommonUser, Quota: 1000}
			require.NoError(t, db.Create(&user).Error)
			if tc.failUpdate {
				require.NoError(t, db.Callback().Update().Before("gorm:update").Register("test:fail_quota_update", func(tx *gorm.DB) {
					if tx.Statement.Table == "users" {
						tx.AddError(errors.New("quota update unavailable"))
					}
				}))
			}
			recorder := performManageUserRequest(t, fmt.Sprintf(`{"id":%d,"action":"add_quota","mode":%q,"value":%d}`, user.Id, tc.mode, tc.value))
			assert.Contains(t, recorder.Body.String(), `"success":false`)
			require.NoError(t, db.First(&user, user.Id).Error)
			assert.Equal(t, 1000, user.Quota)
			var logCount, auditCount int64
			require.NoError(t, model.LOG_DB.Model(&model.Log{}).Count(&logCount).Error)
			require.NoError(t, model.LOG_DB.Model(&model.AuditLog{}).Count(&auditCount).Error)
			assert.Zero(t, logCount)
			assert.EqualValues(t, 1, auditCount)
			var audit model.AuditLog
			require.NoError(t, model.LOG_DB.First(&audit).Error)
			assert.False(t, audit.Success)
			params, err := common.Marshal(audit.Other.Op.Params)
			require.NoError(t, err)
			assert.NotContains(t, string(params), `"from"`)
			assert.NotContains(t, string(params), `"to"`)
			assert.NotContains(t, string(params), `"target_username"`)
			assert.NotContains(t, string(params), "quota update unavailable")
			reason := "invalid_parameters"
			if tc.failUpdate {
				reason = "database_error"
			}
			assert.Contains(t, string(params), `"failure_reason":"`+reason+`"`)
			assert.Contains(t, string(params), fmt.Sprintf(`"requested_quota":%d`, tc.value))
		})
	}
}

func TestManageUserQuotaLogFailureKeepsSuccessfulAdjustment(t *testing.T) {
	for _, failedTable := range []string{"logs", "audit_logs"} {
		t.Run(failedTable, func(t *testing.T) {
			db := setupManageUserTestDB(t)
			createQuotaTestOperator(t, db, common.RoleRootUser)
			user := model.User{Username: "quota-owner", Role: common.RoleCommonUser, Quota: 1000}
			require.NoError(t, db.Create(&user).Error)
			require.NoError(t, model.LOG_DB.Callback().Create().Before("gorm:create").Register("test:fail_quota_log", func(tx *gorm.DB) {
				if tx.Statement.Table == failedTable {
					tx.AddError(errors.New("quota log unavailable"))
				}
			}))
			recorder := performManageUserRequest(t, fmt.Sprintf(`{"id":%d,"action":"add_quota","mode":"add","value":500}`, user.Id))
			assert.Contains(t, recorder.Body.String(), `"success":true`)
			require.NoError(t, db.First(&user, user.Id).Error)
			assert.Equal(t, 1500, user.Quota)
			var logCount, auditCount int64
			require.NoError(t, model.LOG_DB.Model(&model.Log{}).Count(&logCount).Error)
			require.NoError(t, model.LOG_DB.Model(&model.AuditLog{}).Count(&auditCount).Error)
			if failedTable == "logs" {
				assert.Zero(t, logCount)
				assert.EqualValues(t, 1, auditCount)
			} else {
				assert.EqualValues(t, 1, logCount)
				assert.Zero(t, auditCount)
			}
		})
	}
}

func TestManageUserQuotaTargetsAndWalletBounds(t *testing.T) {
	for _, tc := range []struct {
		name, mode, reason                                string
		before, value, targetID, targetRole, operatorRole int
		deleted, failRead                                 bool
	}{
		{name: "zero_id", mode: "add", value: 1, reason: "invalid_parameters"},
		{name: "negative_id", mode: "subtract", value: 1, targetID: -1, reason: "invalid_parameters"},
		{name: "missing", mode: "override", value: 1, targetID: 12345, reason: "target_not_found"},
		{name: "deleted", mode: "add", value: 1, targetID: 1, deleted: true, reason: "target_not_found"},
		{name: "peer_admin", mode: "add", value: 1, targetID: 1, targetRole: common.RoleAdminUser, operatorRole: common.RoleAdminUser, reason: "permission_denied"},
		{name: "higher_role", mode: "override", value: 1, targetID: 1, targetRole: common.RoleRootUser, operatorRole: common.RoleAdminUser, reason: "permission_denied"},
		{name: "read_error", mode: "add", value: 1, targetID: 1, failRead: true, reason: "database_error"},
		{name: "add_overflow", mode: "add", before: common.MaxWalletQuota, value: 1, targetID: 1, reason: "quota_limit_exceeded"},
		{name: "subtract_underflow", mode: "subtract", before: -common.MaxWalletQuota, value: 1, targetID: 1, reason: "quota_limit_exceeded"},
		{name: "oversized_add", mode: "add", value: common.MaxWalletQuota + 1, targetID: 1, reason: "quota_limit_exceeded"},
		{name: "oversized_subtract", mode: "subtract", value: common.MaxWalletQuota + 1, targetID: 1, reason: "quota_limit_exceeded"},
		{name: "oversized_override", mode: "override", value: -common.MaxWalletQuota - 1, targetID: 1, reason: "quota_limit_exceeded"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := setupManageUserTestDB(t)
			createQuotaTestOperator(t, db, tc.operatorRole)
			user := model.User{Id: 1, Username: "private-target-name", Role: tc.targetRole, Quota: tc.before}
			require.NoError(t, db.Create(&user).Error)
			if tc.deleted {
				require.NoError(t, db.Delete(&user).Error)
			}
			if tc.failRead {
				require.NoError(t, db.Callback().Query().Before("gorm:query").Register("test:quota_read_error", func(tx *gorm.DB) {
					if tx.Statement.Table == "users" && len(tx.Statement.Selects) == 0 {
						tx.AddError(errors.New("private database error"))
					}
				}))
			}
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Request = httptest.NewRequest(http.MethodPost, "/api/user/manage", strings.NewReader(fmt.Sprintf(`{"id":%d,"action":"add_quota","mode":%q,"value":%d}`, tc.targetID, tc.mode, tc.value)))
			role := tc.operatorRole
			if role == 0 {
				role = common.RoleRootUser
			}
			c.Set("id", 9999)
			c.Set("role", role)
			ManageUser(c)
			require.Contains(t, recorder.Body.String(), `"success":false`)
			if tc.failRead {
				require.NoError(t, db.Callback().Query().Remove("test:quota_read_error"))
			}
			require.NoError(t, db.Unscoped().First(&user, user.Id).Error)
			assert.Equal(t, tc.before, user.Quota)
			var audits []model.AuditLog
			require.NoError(t, model.LOG_DB.Find(&audits).Error)
			require.Len(t, audits, 1)
			assert.False(t, audits[0].Success)
			params, err := common.Marshal(audits[0].Other.Op.Params)
			require.NoError(t, err)
			expected, err := common.Marshal(model.AuditFields{"target_user_id": tc.targetID, "mode": tc.mode, "requested_quota": tc.value, "failure_reason": tc.reason})
			require.NoError(t, err)
			assert.JSONEq(t, string(expected), string(params))
			assert.NotContains(t, audits[0].Content, user.Username)
			var count int64
			require.NoError(t, model.LOG_DB.Model(&model.Log{}).Count(&count).Error)
			assert.Zero(t, count)
		})
	}
}

func TestManageUserQuotaMiddlewareKeepsOneOperationPerRequest(t *testing.T) {
	db := setupManageUserTestDB(t)
	pat := "quota-middleware-test-token"
	operator := model.User{Id: 9999, Username: "root-operator", Role: common.RoleRootUser, Status: common.UserStatusEnabled, AuthVersion: 1, AccessToken: &pat, Quota: 1000}
	require.NoError(t, db.Create(&operator).Error)
	router := gin.New()
	router.Use(middleware.RequestId(), middleware.AccessTokenAudit())
	router.POST("/api/user/manage", middleware.AdminAuth(), ManageUser)
	for _, tc := range []struct {
		body, action string
		success      bool
	}{
		{`{"id":9999,"action":"add_quota","mode":"add","value":100}`, "user.quota_add", true},
		{`{"id":9999,"action":"add_quota","mode":"subtract","value":0}`, "user.quota_subtract", false},
		{`{"id":9999,"action":"add_quota","mode":"invalid","value":1}`, "generic", false},
		{`{"id":`, "generic", false},
	} {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/api/user/manage", strings.NewReader(tc.body))
		request.Header.Set("Authorization", "Bearer "+pat)
		request.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(recorder, request)
		assert.Equal(t, http.StatusOK, recorder.Code)
		assert.Contains(t, recorder.Body.String(), fmt.Sprintf(`"success":%t`, tc.success))
		requestID := recorder.Header().Get(common.RequestIdKey)
		require.NotEmpty(t, requestID)
		var audits []model.AuditLog
		require.NoError(t, model.LOG_DB.Where("request_id = ?", requestID).Find(&audits).Error)
		require.Len(t, audits, 2, "one operation audit and one PAT request audit")
		for _, audit := range audits {
			assert.Equal(t, tc.success, audit.Success)
			if audit.Category != model.AuditCategoryOperation {
				continue
			}
			assert.Equal(t, tc.action, audit.Action)
			assert.Equal(t, operator.Id, audit.UserId)
			assert.Equal(t, "/api/user/manage", audit.Route)
			if tc.success {
				params, err := common.Marshal(audit.Other.Op.Params)
				require.NoError(t, err)
				assert.Contains(t, string(params), `"target_user_id":9999`)
				assert.Contains(t, string(params), `"target_username":"root-operator"`)
			}
		}
		var count int64
		require.NoError(t, model.LOG_DB.Model(&model.Log{}).Where("request_id = ?", requestID).Count(&count).Error)
		if tc.success {
			assert.EqualValues(t, 1, count)
		} else {
			assert.Zero(t, count)
		}
	}
	require.NoError(t, db.First(&operator, operator.Id).Error)
	assert.Equal(t, 1100, operator.Quota)
}

func TestManageUserQuotaConcurrentSnapshots(t *testing.T) {
	db := setupManageUserTestDB(t)
	user := model.User{Username: "concurrent-quota", Quota: 1000}
	require.NoError(t, db.Create(&user).Error)
	var ready sync.WaitGroup
	ready.Add(2)
	release := make(chan struct{})
	require.NoError(t, db.Callback().Query().Before("gorm:query").Register("test:concurrent_quota_start", func(tx *gorm.DB) {
		if tx.Statement.Table == "users" {
			ready.Done()
			<-release
		}
	}))
	type result struct {
		adjustment *model.UserQuotaAdjustment
		err        error
		value      int
	}
	results := make(chan result, 2)
	for _, value := range []int{10, 20} {
		go func(value int) {
			adjustment, err := model.AdjustUserQuota(user.Id, common.RoleRootUser, "add", value)
			results <- result{adjustment, err, value}
		}(value)
	}
	ready.Wait()
	close(release)
	var committed []model.UserQuotaAdjustment
	for range 2 {
		result := <-results
		if result.err != nil {
			require.True(t, common.UsingMainDatabase(common.DatabaseTypeSQLite), "row-locking databases must serialize both adjustments: %v", result.err)
			assert.Contains(t, strings.ToLower(result.err.Error()), "locked")
			assert.Nil(t, result.adjustment)
			continue
		}
		require.NotNil(t, result.adjustment)
		assert.Equal(t, result.value, result.adjustment.After-result.adjustment.Before)
		committed = append(committed, *result.adjustment)
	}
	require.NoError(t, db.Callback().Query().Remove("test:concurrent_quota_start"))
	require.NotEmpty(t, committed)
	sort.Slice(committed, func(i, j int) bool { return committed[i].Before < committed[j].Before })
	balance := 1000
	for _, adjustment := range committed {
		assert.Equal(t, balance, adjustment.Before)
		balance = adjustment.After
	}
	require.NoError(t, db.First(&user, user.Id).Error)
	assert.Equal(t, balance, user.Quota)
}

func TestManageUserQuotaCacheUsesCommittedIntegerDifference(t *testing.T) {
	for _, tc := range []struct {
		name, mode                               string
		before, cached, value, after, wantCached int
		failUpdate, failCache, missingCache      bool
	}{
		{name: "add_preserves_reservations", mode: "add", before: 1000, cached: 900, value: 500, after: 1500, wantCached: 1400},
		{name: "subtract_preserves_reservations", mode: "subtract", before: 1000, cached: 900, value: 500, after: 500, wantCached: 400},
		{name: "override_preserves_reservations", mode: "override", before: 1000, cached: 900, value: 2000, after: 2000, wantCached: 1900},
		{name: "large_odd_difference", mode: "override", before: common.MaxWalletQuota - 1, cached: common.MaxWalletQuota - 1, value: -common.MaxWalletQuota, after: -common.MaxWalletQuota, wantCached: -common.MaxWalletQuota},
		{name: "rollback_does_not_change_cache", mode: "subtract", before: 1000, cached: 900, value: 500, after: 1000, wantCached: 900, failUpdate: true},
		{name: "cache_error_keeps_committed_change", mode: "add", before: 1000, value: 500, after: 1500, failCache: true},
		{name: "missing_cache_is_not_partially_created", mode: "add", before: 1000, value: 500, after: 1500, missingCache: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := setupManageUserTestDB(t)
			operator := createQuotaTestOperator(t, db, common.RoleRootUser)
			server := miniredis.RunT(t)
			oldRDB := common.RDB
			common.RDB = redis.NewClient(&redis.Options{Addr: server.Addr(), MaxRetries: -1})
			common.RedisEnabled = true
			t.Cleanup(func() { _ = common.RDB.Close(); common.RDB = oldRDB })
			user := model.User{Username: "cached-quota", Quota: tc.before, AuthVersion: 1}
			require.NoError(t, db.Create(&user).Error)
			cache, err := model.GetUserCache(user.Id)
			require.NoError(t, err)
			assert.Equal(t, tc.before, cache.Quota)
			_, err = model.GetUserCache(operator.Id)
			require.NoError(t, err)
			keys := server.Keys()
			var quotaKey string
			for _, key := range keys {
				if server.HGet(key, "Id") == strconv.Itoa(user.Id) && server.HGet(key, "Quota") != "" {
					quotaKey = key
					break
				}
			}
			require.NotEmpty(t, quotaKey)
			server.HSet(quotaKey, "Quota", strconv.Itoa(tc.cached))
			if tc.missingCache {
				server.Del(quotaKey)
			}
			if tc.failCache {
				server.SetError("ERR quota cache unavailable")
			}
			if tc.failUpdate {
				require.NoError(t, db.Callback().Update().After("gorm:update").Register("test:cache_quota_rollback", func(tx *gorm.DB) {
					if tx.Statement.Table == "users" {
						tx.AddError(errors.New("quota rollback"))
					}
				}))
			}
			recorder := performManageUserRequest(t, fmt.Sprintf(`{"id":%d,"action":"add_quota","mode":%q,"value":%d}`, user.Id, tc.mode, tc.value))
			assert.Contains(t, recorder.Body.String(), fmt.Sprintf(`"success":%t`, !tc.failUpdate))
			require.NoError(t, db.First(&user, user.Id).Error)
			assert.Equal(t, tc.after, user.Quota)
			if tc.missingCache {
				// Log username lookup may hydrate the whole user after commit.
				if server.Exists(quotaKey) {
					assert.Equal(t, strconv.Itoa(user.Id), server.HGet(quotaKey, "Id"))
					assert.NotEmpty(t, server.HGet(quotaKey, "CacheSchema"))
					assert.Equal(t, strconv.Itoa(tc.after), server.HGet(quotaKey, "Quota"))
				}
			} else if !tc.failCache {
				assert.Equal(t, strconv.Itoa(tc.wantCached), server.HGet(quotaKey, "Quota"))
			}
		})
	}
}

// Saving notification settings starts from what the user stored: fields the
// form does not manage stay, and switches an older client leaves out keep
// their stored values. Only administrators change the channel and upstream
// switches, and a threshold of 0 means the site default.
func TestUpdateUserSettingKeepsWhatTheRequestLeavesOut(t *testing.T) {
	on, off := true, false
	stored := dto.UserSetting{
		NotifyType:                       dto.NotifyTypeBark,
		BarkUrl:                          "https://api.day.app/key/{{title}}/{{content}}",
		QuotaWarningThreshold:            500000,
		QuotaWarningEnabled:              &off,
		ChannelNotifyEnabled:             &on,
		UpstreamModelUpdateNotifyEnabled: true,
		Language:                         "zhCN",
		SidebarModules:                   `{"chat":{"enabled":true}}`,
		BillingPreference:                "wallet_only",
	}
	kept := func(setting dto.UserSetting) dto.UserSetting {
		setting.Language, setting.SidebarModules, setting.BillingPreference = stored.Language, stored.SidebarModules, stored.BillingPreference
		return setting
	}
	switchesChanged := `{"notify_type":"email","quota_warning_threshold":0,"quota_warning_enabled":true,"channel_notify_enabled":false,"upstream_model_update_notify_enabled":false}`
	for _, tc := range []struct {
		name        string
		role        int
		body        string
		wantSuccess bool
		want        dto.UserSetting
	}{
		{
			name:        "older client without the new switches",
			role:        common.RoleAdminUser,
			body:        `{"notify_type":"webhook","quota_warning_threshold":2000,"webhook_url":"https://example.com/hook","webhook_secret":"hook-secret","accept_unset_model_ratio_model":true,"record_ip_log":true}`,
			wantSuccess: true,
			want: kept(dto.UserSetting{
				NotifyType: dto.NotifyTypeWebhook, WebhookUrl: "https://example.com/hook", WebhookSecret: "hook-secret",
				QuotaWarningThreshold: 2000, QuotaWarningEnabled: &off, ChannelNotifyEnabled: &on, UpstreamModelUpdateNotifyEnabled: true,
				AcceptUnsetRatioModel: true, RecordIpLog: true,
			}),
		},
		{
			name:        "administrator changes the switches and uses the site default threshold",
			role:        common.RoleAdminUser,
			body:        switchesChanged,
			wantSuccess: true,
			want:        kept(dto.UserSetting{NotifyType: dto.NotifyTypeEmail, QuotaWarningEnabled: &on, ChannelNotifyEnabled: &off}),
		},
		{
			name:        "user cannot change the administrator switches",
			role:        common.RoleCommonUser,
			body:        switchesChanged,
			wantSuccess: true,
			want:        kept(dto.UserSetting{NotifyType: dto.NotifyTypeEmail, QuotaWarningEnabled: &on, ChannelNotifyEnabled: &on, UpstreamModelUpdateNotifyEnabled: true}),
		},
		{
			name: "negative threshold",
			role: common.RoleCommonUser,
			body: `{"notify_type":"email","quota_warning_threshold":-1}`,
			want: stored,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := setupManageUserTestDB(t)
			setting, err := common.Marshal(stored)
			require.NoError(t, err)
			user := model.User{Username: "setting-owner", Role: tc.role, Status: common.UserStatusEnabled, AffCode: "setting-owner-aff", Setting: string(setting)}
			require.NoError(t, db.Create(&user).Error)

			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Request = httptest.NewRequest(http.MethodPut, "/api/user/setting", strings.NewReader(tc.body))
			c.Request.Header.Set("Content-Type", "application/json")
			c.Set("id", user.Id)
			UpdateUserSetting(c)

			assert.Contains(t, recorder.Body.String(), fmt.Sprintf(`"success":%t`, tc.wantSuccess))
			require.NoError(t, db.First(&user, user.Id).Error)
			assert.Equal(t, tc.want, user.GetSetting())
		})
	}
}

func TestNewUserIPLogging(t *testing.T) {
	db := setupManageUserTestDB(t)
	user := model.User{Username: "privacy-default", Role: common.RoleCommonUser, Status: common.UserStatusEnabled}
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error { return user.InsertWithTx(tx, 0) }))
	settings, err := model.GetUserSetting(user.Id, false)
	require.NoError(t, err)
	require.True(t, settings.RecordIpLog)
	policy := operation_setting.GetLogSetting()
	original := policy.ForceIPLogging
	t.Cleanup(func() { policy.ForceIPLogging = original })
	policy.ForceIPLogging = true
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Set("id", user.Id)
	c.Request = httptest.NewRequest(http.MethodPut, "/api/user/setting", strings.NewReader(`{"notify_type":"email","record_ip_log":false}`))
	UpdateUserSetting(c)
	require.Contains(t, rec.Body.String(), `"success":false`)
	policy.ForceIPLogging = false

	for _, step := range []struct {
		body string
		want bool
	}{
		{`{"notify_type":"email"}`, true},
		{`{"notify_type":"email","record_ip_log":false}`, false},
		{`{"notify_type":"email"}`, false},
		{`{"notify_type":"email","record_ip_log":true}`, true},
	} {
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		c.Request = httptest.NewRequest(http.MethodPut, "/api/user/setting", strings.NewReader(step.body))
		c.Request.Header.Set("Content-Type", "application/json")
		c.Set("id", user.Id)
		UpdateUserSetting(c)
		require.Contains(t, recorder.Body.String(), `"success":true`)
		saved, err := model.GetUserSetting(user.Id, false)
		require.NoError(t, err)
		assert.Equal(t, step.want, saved.RecordIpLog, step.body)
		if !step.want && strings.Contains(step.body, "false") {
			policy.ForceIPLogging = true
			oldExport, oldLog := common.DataExportEnabled, common.LogConsumeEnabled
			t.Cleanup(func() { common.DataExportEnabled, common.LogConsumeEnabled = oldExport, oldLog })
			common.DataExportEnabled, common.LogConsumeEnabled = false, true
			c.Request.RemoteAddr = "192.0.2.15:4567"
			model.RecordErrorLog(c, user.Id, 1, "example", "sample", "failed", 1, 1, false, "default", &model.LogOther{})
			model.RecordConsumeLog(c, user.Id, model.RecordConsumeLogParams{ModelName: "example", Other: &model.LogOther{}})
			var logged []int
			require.NoError(t, model.LOG_DB.Model(&model.Log{}).Where("ip = ? AND user_id = ?", "192.0.2.15", user.Id).Pluck("type", &logged).Error)
			assert.ElementsMatch(t, []int{model.LogTypeConsume, model.LogTypeError}, logged)
			policy.ForceIPLogging = false
		}
	}
}

func TestIPSourceAnalytics(t *testing.T) {
	for _, d := range []struct{ kind, env string }{{"sqlite", ""}, {"postgres", "TEST_POSTGRES_DSN"}, {"mysql", "TEST_MYSQL_DSN"}} {
		t.Run(d.kind, func(t *testing.T) {
			if d.env != "" && os.Getenv(d.env) == "" {
				t.Skip("missing test DSN")
			}
			db, _ := newAuditTestDatabase(t, d.kind, os.Getenv(d.env))
			old := model.LOG_DB
			model.LOG_DB = db
			t.Cleanup(func() { model.LOG_DB = old })
			require.NoError(t, db.AutoMigrate(&model.Log{}))
			var version string
			stmt := "SELECT version()"
			if d.kind == "sqlite" {
				stmt = "SELECT sqlite_version()"
			}
			require.NoError(t, db.Raw(stmt).Scan(&version).Error)
			t.Log(version)
			const ip = "2001:db8::1"
			for _, l := range []model.Log{
				{CreatedAt: 3601, Type: model.LogTypeConsume, Ip: ip, UserId: 1, Username: "alice", ModelName: "alpha", Quota: 10, PromptTokens: 2, CompletionTokens: 3},
				{CreatedAt: 3602, Type: model.LogTypeError, Ip: ip, UserId: 1, Username: "alice", ModelName: "alpha"},
				{CreatedAt: 3603, Type: model.LogTypeTopup, Ip: ip, UserId: 1, Username: "alice", Quota: 100},
				{CreatedAt: 3604, Type: model.LogTypeConsume, Ip: "", UserId: 2, Username: "bob"},
				{CreatedAt: 7200, Type: model.LogTypeConsume, Ip: ip, UserId: 1, Username: "alice", ModelName: "alpha"},
			} {
				require.NoError(t, db.Create(&l).Error)
			}
			filter := model.LogFilter{StartTimestamp: 3600, EndTimestamp: 7199, IP: ip}
			rows, err := model.GetIPSources(t.Context(), filter, 0)
			require.NoError(t, err)
			require.Len(t, rows, 1)
			assert.Equal(t, model.IPSourceBucket{IP: ip, Username: "alice", UserID: 1, ModelName: "alpha", Hour: 3600, FirstSeen: 3601, LastSeen: 3602, Count: 1, Errors: 1, TokenUsed: 5, Quota: 10}, rows[0])
			logs, total, err := model.GetUserLogs(2, filter, 0, 10)
			require.NoError(t, err)
			assert.Empty(t, logs)
			assert.Zero(t, total)
			filter.IP = ""
			filter.EndTimestamp = 7200
			rows, err = model.GetIPSources(t.Context(), filter, 0)
			require.NoError(t, err)
			assert.Len(t, rows, 3)
			personal, err := model.GetIPSources(t.Context(), filter, 2)
			require.NoError(t, err)
			require.Len(t, personal, 1)
			assert.Equal(t, "bob", personal[0].Username)
			assert.Empty(t, personal[0].IP)
		})
	}
}

func TestIPSourceAccess(t *testing.T) {
	setupAccessTokenAudit(t)
	router := gin.New()
	router.Use(middleware.RequestId(), middleware.AccessTokenAudit())
	router.GET("/api/data/ip-sources", middleware.AdminAuth(), GetIPSources)
	router.GET("/api/data/ip-sources/self", middleware.UserAuth(), GetSelfIPSources)
	const self = "/api/data/ip-sources/self?start_timestamp=1&end_timestamp=7200"
	assert.Equal(t, http.StatusUnauthorized, auditRequest(router, http.MethodGet, self, "").Code)
	const url = "/api/data/ip-sources?start_timestamp=1&end_timestamp=7200"
	t.Setenv("GEOIP_CITY_DB", os.Getenv("TEST_GEOIP_CITY_DB"))
	require.NoError(t, model.LOG_DB.Create(&model.Log{UserId: 1, Type: model.LogTypeConsume, CreatedAt: 3601, Ip: "81.2.69.160", Content: "private request content"}).Error)
	for _, role := range []int{common.RoleCommonUser, common.RoleAdminUser} {
		name := fmt.Sprintf("fixture-user-%d", role)
		user := model.User{Username: name, AffCode: strconv.Itoa(role), Role: role, Status: common.UserStatusEnabled, AuthVersion: 1}
		require.NoError(t, model.DB.Create(&user).Error)
		credential, _ := createScopedAccessToken(t, user.Id, time.Now().Unix()+300, "log:read")
		require.NoError(t, model.LOG_DB.Create(&model.Log{UserId: user.Id, Username: name, Type: model.LogTypeError, CreatedAt: 3602, Ip: "192.0.2.23", TokenName: name}).Error)
		personal, _ := createScopedAccessToken(t, user.Id, time.Now().Unix()+300, "usage:read")
		assert.Equal(t, http.StatusForbidden, auditRequest(router, http.MethodGet, self, credential).Code)
		response := auditRequest(router, http.MethodGet, self+"&username=other&user_id=1&role=100", personal)
		require.Equal(t, http.StatusOK, response.Code)
		var result struct {
			Success bool `json:"success"`
			Data    struct {
				Rows []model.IPSourceBucket `json:"rows"`
			} `json:"data"`
		}
		require.NoError(t, common.Unmarshal(response.Body.Bytes(), &result))
		require.True(t, result.Success)
		require.Len(t, result.Data.Rows, 1)
		assert.Equal(t, user.Id, result.Data.Rows[0].UserID)
		assert.Equal(t, name, result.Data.Rows[0].TokenName)
		assert.NotContains(t, response.Body.String(), "81.2.69.160")
		assert.Contains(t, auditRequest(router, http.MethodGet, self+"&ip=81.2.69.160", personal).Body.String(), `"rows":[]`)
		if role == common.RoleAdminUser {
			limited, _ := createScopedAccessToken(t, user.Id, time.Now().Unix()+300, "usage:read")
			assert.Equal(t, http.StatusForbidden, auditRequest(router, http.MethodGet, url, limited).Code)
		}
		for _, path := range []string{url, url + "&ip=invalid", url + "000"} {
			response := auditRequest(router, http.MethodGet, path, credential)
			body := response.Body.String()
			assert.NotContains(t, body, "private request content")
			if role == common.RoleCommonUser {
				assert.Equal(t, http.StatusForbidden, response.Code)
				assert.NotContains(t, body, "81.2.69.160")
				continue
			}
			require.Equal(t, http.StatusOK, response.Code, body)
			if path != url {
				assert.Contains(t, body, `"success":false`)
				continue
			}
			require.Contains(t, body, `"ip":"81.2.69.160"`)
			if os.Getenv("TEST_GEOIP_CITY_DB") != "" {
				assert.Contains(t, body, "London")
			}
		}
	}
}

func TestAdminUserAPIKeyCounts(t *testing.T) {
	for _, d := range []struct{ kind, env string }{{"sqlite", ""}, {"postgres", "TEST_POSTGRES_DSN"}, {"mysql", "TEST_MYSQL_DSN"}} {
		t.Run(d.kind, func(t *testing.T) {
			if d.env != "" && os.Getenv(d.env) == "" {
				t.Skip("missing test DSN")
			}
			db, _ := newAuditTestDatabase(t, d.kind, os.Getenv(d.env))
			previousDB, previousType, previousRedis := model.DB, common.MainDatabaseType(), common.RedisEnabled
			model.DB, common.RedisEnabled = db, false
			common.SetMainDatabaseType(common.DatabaseType(d.kind))
			t.Cleanup(func() {
				model.DB, common.RedisEnabled = previousDB, previousRedis
				common.SetMainDatabaseType(previousType)
			})
			require.NoError(t, db.AutoMigrate(&model.User{}, &model.Token{}, &model.UserSession{}))
			var version string
			query := "SELECT version()"
			if d.kind == "sqlite" {
				query = "SELECT sqlite_version()"
			}
			require.NoError(t, db.Raw(query).Scan(&version).Error)
			t.Logf("database version: %s", version)

			users := []model.User{
				{Username: "operator", Role: common.RoleAdminUser, AffCode: "op"},
				{Username: "alice", AffCode: "a", Password: common.GetUUID()},
				{Username: "bob", AffCode: "b"},
			}
			require.NoError(t, db.Create(&users).Error)
			keys := []model.Token{
				{UserId: users[1].Id, Status: common.TokenStatusEnabled},
				{UserId: users[1].Id, Status: common.TokenStatusDisabled},
				{UserId: users[1].Id, Status: common.TokenStatusExpired},
				{UserId: users[1].Id, Status: common.TokenStatusExhausted},
				{UserId: users[1].Id, Status: common.TokenStatusEnabled},
				{UserId: users[0].Id, Status: common.TokenStatusEnabled},
			}
			for i := range keys {
				keys[i].Key = fmt.Sprintf("private-key-%d", i)
			}
			require.NoError(t, db.Create(&keys).Error)
			require.NoError(t, db.Delete(&keys[4]).Error)

			router := gin.New()
			router.GET("/api/user/", middleware.AdminAuth(), GetAllUsers)
			router.GET("/api/user/search", middleware.AdminAuth(), SearchUsers)
			_, admin := createAccessTokenTestSession(t, users[0].Id, "admin-key-count")
			_, member := createAccessTokenTestSession(t, users[1].Id, "member-key-count")
			for _, tc := range []struct {
				path  string
				total int
				want  map[string]int
			}{
				{"/api/user/?page_size=2", 3, map[string]int{"alice": 4, "bob": 0}},
				{"/api/user/?page_size=2&p=2", 3, map[string]int{"operator": 1}},
				{"/api/user/search?keyword=alice", 1, map[string]int{"alice": 4}},
				{"/api/user/search?keyword=unknown", 0, map[string]int{}},
			} {
				response := accessTokenRequest(router, http.MethodGet, tc.path, admin, "", "")
				require.Equal(t, http.StatusOK, response.Code)
				assert.NotContains(t, response.Body.String(), "private-key-")
				assert.NotContains(t, response.Body.String(), users[1].Password)
				var result struct {
					Success bool `json:"success"`
					Data    struct {
						Total int `json:"total"`
						Items []struct {
							Username string `json:"username"`
							Count    *int   `json:"api_key_count"`
						} `json:"items"`
					} `json:"data"`
				}
				require.NoError(t, common.Unmarshal(response.Body.Bytes(), &result))
				require.True(t, result.Success, tc.path)
				assert.Equal(t, tc.total, result.Data.Total)
				got := make(map[string]int)
				for _, item := range result.Data.Items {
					require.NotNil(t, item.Count)
					got[item.Username] = *item.Count
				}
				assert.Equal(t, tc.want, got)
				denied := accessTokenRequest(router, http.MethodGet, tc.path, member, "", "")
				assert.Equal(t, http.StatusForbidden, denied.Code)
				assert.NotContains(t, denied.Body.String(), "api_key_count")
			}
		})
	}
}

func TestAdminEmailFirstKey(t *testing.T) {
	root, identity, target := setupAdminUserTest(t)
	require.NoError(t, model.DB.AutoMigrate(&model.Token{}))
	previousURL, previousPassword := system_setting.ServerAddress, common.PasswordLoginEnabled
	system_setting.ServerAddress, common.PasswordLoginEnabled = "https://gateway.example.com/", true
	t.Cleanup(func() { system_setting.ServerAddress, common.PasswordLoginEnabled = previousURL, previousPassword })
	const email = "recipient@example.com"
	require.NoError(t, model.DB.Model(target).Updates(map[string]any{"email": email, "username": "<recipient>"}).Error)
	configureEmailDelivery(t, map[string]string{"EmailProvider": "resend", "ResendApiKey": common.GetUUID(), "ResendFrom": "sender@example.com"})
	var deliveries atomic.Int32
	var message struct {
		To      []string `json:"to"`
		Subject string   `json:"subject"`
		HTML    string   `json:"html"`
	}
	http.DefaultTransport = emailHTTPTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.String() != "https://api.resend.com/emails" {
			return nil, fmt.Errorf("unexpected destination")
		}
		if deliveries.Add(1) == 1 {
			return &http.Response{StatusCode: 503, Body: io.NopCloser(strings.NewReader("{}"))}, nil
		}
		if err := common.DecodeJson(req.Body, &message); err != nil {
			return nil, err
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"id":"delivered"}`))}, nil
	})
	router := gin.New()
	router.Use(middleware.RequestId())
	router.POST("/api/user/:id/first-key", middleware.RootAuth(), AdminEmailFirstKey)
	session, _, err := service.IssueAccessToken(identity)
	require.NoError(t, err)
	path := fmt.Sprintf("/api/user/%d/first-key", target.Id)
	request := func(auth, proof, recipient string) *httptest.ResponseRecorder {
		payload, _ := common.Marshal(map[string]string{"expected_email": recipient})
		return accessTokenRequest(router, http.MethodPost, path, auth, proof, string(payload))
	}
	issue := func() string {
		t.Helper()
		payload, err := common.Marshal(service.AdminEmailFirstKeyContext{UserID: target.Id, Email: email})
		require.NoError(t, err)
		return issueSecurityEnrollmentProof(t, identity, service.VerificationOperation{Scope: service.VerificationScopeAdminEmailFirstKey, Context: payload}, service.VerificationMethodPassword)
	}
	_, ordinary := createAccessTokenTestSession(t, target.Id, "target-session")
	pat, _ := createScopedAccessToken(t, root.Id, common.GetTimestamp()+600, "user:write")
	for _, auth := range []string{ordinary, pat, session} {
		assert.Equal(t, http.StatusForbidden, request(auth, "", email).Code)
	}
	admin := &model.User{Username: "other-admin", Role: common.RoleAdminUser, Status: common.UserStatusEnabled, AuthVersion: 1, AffCode: "other-admin"}
	require.NoError(t, model.DB.Create(admin).Error)
	adminIdentity, adminSession := createAccessTokenTestSession(t, admin.Id, "admin-session")
	_, err = service.GetVerificationRequirements(adminIdentity, service.VerificationScopeAdminEmailFirstKey)
	assert.ErrorIs(t, err, service.ErrVerificationForbidden)
	assert.Equal(t, http.StatusForbidden, request(adminSession, "", email).Code)
	system_setting.ServerAddress = "http://gateway.example.com"
	assert.Contains(t, request(session, issue(), email).Body.String(), "HTTPS")
	system_setting.ServerAddress = "https://gateway.example.com/"
	for _, invalid := range []string{"", "not-an-address", "a@example.com;b@example.com", "bob@example.com\r\nBcc: other@example.com"} {
		assert.Contains(t, request(session, "", invalid).Body.String(), `"success":false`)
	}
	expired := issue()
	require.NoError(t, model.DB.Model(&model.AuthFlow{}).Where("purpose = ?", model.AuthFlowPurposeSecurityProof).Update("expires_at", time.Now().Add(-time.Minute)).Error)
	assert.Contains(t, request(session, expired, email).Body.String(), "SECURITY_PROOF_EXPIRED")
	proof := issue()
	assert.Contains(t, request(session, proof, "other@example.com").Body.String(), "SECURITY_PROOF_CONTEXT_MISMATCH")
	require.NoError(t, model.DB.Model(target).Update("email", "new@example.com").Error)
	assert.Contains(t, request(session, proof, email).Body.String(), `"success":false`)
	require.NoError(t, model.DB.Model(target).Updates(map[string]any{"email": email, "status": common.UserStatusDisabled}).Error)
	assert.Contains(t, request(session, issue(), email).Body.String(), `"success":false`)
	require.NoError(t, model.DB.Model(target).Update("status", common.UserStatusEnabled).Error)
	assert.Zero(t, deliveries.Load())
	failedProof := issue()
	failed := request(session, failedProof, email)
	require.Contains(t, failed.Body.String(), `"success":false`)
	require.EqualValues(t, 1, deliveries.Load())
	assert.Contains(t, request(session, failedProof, email).Body.String(), "SECURITY_PROOF_CONSUMED")
	count, err := model.CountUserTokens(target.Id)
	require.NoError(t, err)
	require.Zero(t, count)

	proofs := []string{issue(), issue()}
	results := make([]*httptest.ResponseRecorder, len(proofs))
	var wg sync.WaitGroup
	for i := range proofs {
		wg.Go(func() { results[i] = request(session, proofs[i], email) })
	}
	wg.Wait()
	var keys []model.Token
	require.NoError(t, model.DB.Find(&keys).Error)
	require.Len(t, keys, 1)
	key := keys[0]
	assert.Equal(t, target.Id, key.UserId)
	assert.Equal(t, "default", key.Group)
	assert.Equal(t, common.TokenStatusEnabled, key.Status)
	assert.EqualValues(t, -1, key.ExpiredTime)
	assert.True(t, key.UnlimitedQuota)
	require.EqualValues(t, 2, deliveries.Load())
	assert.Equal(t, []string{email}, message.To)
	assert.Contains(t, message.HTML, "OpenAI (Chat Completions / Responses) · Base URL</strong><br><code>https://gateway.example.com/v1</code>")
	assert.Contains(t, message.HTML, "Anthropic (Messages) · Base URL</strong><br><code>https://gateway.example.com</code>")
	assert.Contains(t, message.HTML, "&lt;recipient&gt;")
	assert.Contains(t, message.HTML, "密钥")
	assert.True(t, strings.Contains(message.HTML, "sk-"+key.Key))
	assert.False(t, strings.Contains(message.Subject, key.Key))
	success := 0
	for _, res := range results {
		assert.False(t, strings.Contains(res.Body.String(), key.Key))
		if strings.Contains(res.Body.String(), `"success":true`) {
			success++
		}
	}
	assert.Equal(t, 1, success)
	require.NoError(t, model.DB.Model(&key).Update("status", common.TokenStatusDisabled).Error)
	assert.Contains(t, request(session, issue(), email).Body.String(), `"success":false`)
	assert.EqualValues(t, 2, deliveries.Load())
	var audits []model.AuditLog
	require.NoError(t, model.LOG_DB.Where("action = ? AND success = ?", "user.email_first_key", true).Find(&audits).Error)
	require.Len(t, audits, 1)
	assert.Equal(t, root.Id, audits[0].UserId)
	assert.Contains(t, audits[0].Content, fmt.Sprintf("user #%d", target.Id))
	require.NoError(t, model.LOG_DB.Find(&audits).Error)
	encoded, err := common.Marshal(audits)
	require.NoError(t, err)
	assert.False(t, strings.Contains(string(encoded), key.Key))
	assert.NotContains(t, string(encoded), email)
}
