package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestChatPresetRestrictions(t *testing.T) {
	previousChats, previousMap := setting.Chats, common.OptionMap
	common.OptionMap = make(map[string]string)
	t.Cleanup(func() { setting.Chats, common.OptionMap = previousChats, previousMap })
	const cherry = `{"Cherry Studio":"cherrystudio://providers/api-keys?v=1&data={cherryConfig}"}`
	const enabled = "[" + cherry + "]"
	const legacy = `[{"Web":"https://example.org/{key}"},` + cherry + "," + cherry + "]"
	const spoof = `[{"Cherry Studio":"https://example.org/{cherryConfig}"}]`
	require.NoError(t, updateOptionMap("Chats", legacy))
	assert.JSONEq(t, enabled, setting.Chats2JsonString())
	assert.JSONEq(t, enabled, common.OptionMap["Chats"])
	require.NoError(t, updateOptionMap("Chats", spoof))
	assert.Empty(t, setting.Chats)
	assert.JSONEq(t, "[]", common.OptionMap["Chats"])
	for _, value := range []string{legacy, spoof, "null", "invalid"} {
		assert.Error(t, validateOptionValue("Chats", value))
	}
	for _, value := range []string{enabled, "[]"} {
		require.NoError(t, validateOptionValue("Chats", value))
		require.NoError(t, updateOptionMap("Chats", value))
		assert.JSONEq(t, value, setting.Chats2JsonString())
	}
}
