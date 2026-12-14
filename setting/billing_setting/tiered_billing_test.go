package billing_setting

import (
	"fmt"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSmokeTestTaskExprValidatesDeclaredUsageVectors(t *testing.T) {
	videoSchema := map[string]jsplugin.UsageFieldSchema{
		"seconds": {Type: "number", Unit: "second"},
		"mode":    {Enum: []string{"std", "pro"}},
		"quality": {Enum: []string{"sd", "hd"}},
	}

	tests := []struct {
		name          string
		schema        map[string]jsplugin.UsageFieldSchema
		expression    string
		expectedError string
	}{
		{
			name:          "fixed prices are not task usage prices",
			schema:        videoSchema,
			expression:    `true ? tier("normal", u("seconds") * 0.4) : tier("fixed", fixed(0.01))`,
			expectedError: "fixed pricing is not supported for task usage expressions",
		},
		{
			// Tasks have no token counts: the expression would bill 0.
			name:          "token counts are not task usage prices",
			schema:        videoSchema,
			expression:    `tier("base", u("seconds") * 0.4 + (len > 1000 ? c * 8 : 0))`,
			expectedError: "task usage expressions cannot read chat request quantities",
		},
		{
			// image_count is the chat request's image count: a task would read 1.
			name:          "image count is not a task usage price",
			schema:        map[string]jsplugin.UsageFieldSchema{"image_count": {Type: "number", Unit: "count"}},
			expression:    `tier("images", image_count * 0.04)`,
			expectedError: "task usage expressions cannot read chat request quantities",
		},
		{
			name:       "task image counts come from usage facts",
			schema:     map[string]jsplugin.UsageFieldSchema{"image_count": {Type: "number", Unit: "count"}},
			expression: `tier("images", u("image_count") * 0.04)`,
		},
		{
			name:       "declared numeric and enum facts",
			schema:     videoSchema,
			expression: `u("mode") == "pro" ? tier("pro", u("seconds") * 0.8) : tier("std", u("seconds") * 0.4)`,
		},
		{
			name:          "undeclared literal key",
			schema:        videoSchema,
			expression:    `tier("base", u("clips") * 0.1)`,
			expectedError: `usage key "clips" is not declared`,
		},
		{
			name:          "negative duration boundary",
			schema:        videoSchema,
			expression:    fmt.Sprintf(`u("seconds") == %d ? -1 : 0`, relaycommon.MaxTaskDurationSeconds),
			expectedError: "result must be finite and non-negative",
		},
		{
			name:          "negative count boundary",
			schema:        map[string]jsplugin.UsageFieldSchema{"clips": {Type: "number", Unit: "count"}},
			expression:    fmt.Sprintf(`u("clips") == %d ? -1 : 0`, dto.MaxImageN),
			expectedError: "result must be finite and non-negative",
		},
		{
			name:          "negative token boundary",
			schema:        map[string]jsplugin.UsageFieldSchema{"tokens": {Type: "number", Unit: "token"}},
			expression:    fmt.Sprintf(`u("tokens") == %d ? -1 : 0`, common.MaxQuota),
			expectedError: "result must be finite and non-negative",
		},
		{
			name:          "negative credit boundary",
			schema:        map[string]jsplugin.UsageFieldSchema{"units": {Type: "number", Unit: "credit"}},
			expression:    fmt.Sprintf(`u("units") == %d ? -1 : 0`, common.MaxQuota),
			expectedError: "result must be finite and non-negative",
		},
		{
			name:          "negative enum combination",
			schema:        videoSchema,
			expression:    `u("mode") == "pro" && u("quality") == "hd" ? -1 : 0`,
			expectedError: "result must be finite and non-negative",
		},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			err := SmokeTestTaskExpr(testCase.expression, testCase.schema)
			if testCase.expectedError == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, testCase.expectedError)
		})
	}
}

func TestSmokeTestTaskExprCapsOversizedEnumProductsAtLastCombination(t *testing.T) {
	schema := make(map[string]jsplugin.UsageFieldSchema, 7)
	condition := ""
	for index := range 7 {
		schema[fmt.Sprintf("enum_%d", index)] = jsplugin.UsageFieldSchema{Enum: []string{"first", "middle", "last"}}
		if condition != "" {
			condition += " && "
		}
		condition += fmt.Sprintf(`u("enum_%d") == "last"`, index)
	}

	err := SmokeTestTaskExpr(condition+" ? -1 : 0", schema)
	require.ErrorContains(t, err, "result must be finite and non-negative")
}

func TestSmokeTestExprRejectsTaskUsageWithoutSchema(t *testing.T) {
	err := SmokeTestExpr(`u("mode") == "std" ? 1 : 2`)
	require.Error(t, err)
	assert.ErrorContains(t, err, "mode")
	assert.ErrorContains(t, err, "no task plugin usage schema")

	require.NoError(t, SmokeTestExpr(`tier("base", p * 2 + c * 8)`))
}

func TestModelCurrency(t *testing.T) {
	previous := billingSetting
	rate := operation_setting.BillingExchangeRate()
	t.Cleanup(func() { billingSetting = previous; operation_setting.SetBillingExchangeRate(rate) })
	operation_setting.SetBillingExchangeRate(7.3)
	for _, tc := range []struct{ usd, cny string }{
		{`v1:len <= 32000 ? tier("短", p * 2 + c * 3) : tier("long", p * 4)`, `v1:len <= 32000 ? tier("短", p * 14.6 + c * 21.9) : tier("long", p * 29.2)`},
		{`tier("photo", fixed(0.1)) * image_count`, `tier("photo", fixed(0.73)) * image_count`},
		{`tier("video", u("tokens") * 2 / 1000000)`, `tier("video", u("tokens") * 14.6 / 1000000)`},
		{`tier("base", p * 2) * (header("x") == "fast" ? 2 : 1)`, `tier("base", p * 14.6) * (header("x") == "fast" ? 2 : 1)`},
	} {
		native, err := billingexpr.ConvertPrices(tc.usd, 7.3, true)
		require.NoError(t, err)
		assert.Equal(t, tc.cny, native)
		usd, err := USDExpression("CNY:" + tc.cny)
		require.NoError(t, err)
		assert.Equal(t, tc.usd, usd)
	}
	billingSetting = BillingSetting{BillingMode: map[string]string{"m": "tiered_expr"}, BillingExpr: map[string]string{"m": `CNY:tier("base", p * 7.3)`, "other": `tier("base", p * 7.3)`}, PluginBillingExpr: map[string]string{"plug::m": `CNY:tier("video", u("seconds") * 14.6)`}}
	frozen, ok := GetBillingExpr("m")
	require.True(t, ok)
	assert.Equal(t, `tier("base", p * 1)`, frozen)
	assert.Equal(t, frozen, GetPricingSyncData(nil)[BillingExprField].(map[string]string)["m"])
	assert.Equal(t, `CNY:tier("base", p * 7.3)`, GetBillingExprCopy()["m"])
	operation_setting.SetBillingExchangeRate(3.65)
	changed, ok := GetBillingExpr("m")
	require.True(t, ok)
	assert.Equal(t, `tier("base", p * 2)`, changed)
	other, _ := GetBillingExpr("other")
	assert.Equal(t, `tier("base", p * 7.3)`, other)
	task, override, ok := ResolveTaskBillingExpr("plug", "m", "")
	require.True(t, ok && override)
	assert.Equal(t, `tier("video", u("seconds") * 4)`, task)
	_, err := USDExpression(`CNY:tier("x",p)`)
	require.Error(t, err)
	operation_setting.SetBillingExchangeRate(0)
	_, ok = GetBillingExpr("m")
	assert.False(t, ok)
}
