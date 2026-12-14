package setting

import "github.com/QuantumNous/new-api/common"

const cherryStudioURL = "cherrystudio://providers/api-keys?v=1&data={cherryConfig}"

var Chats = []map[string]string{{"Cherry Studio": cherryStudioURL}}

// Only the fixed local import may receive an API key. Older installations
// can contain several presets, including web URLs with key placeholders.
func parseChats(value string, allowLegacy bool) ([]map[string]string, error) {
	var entries []map[string]string
	if err := common.UnmarshalJsonStr(value, &entries); err != nil || entries == nil {
		return nil, common.NewMessage("Invalid chat presets")
	}
	chats := make([]map[string]string, 0, 1)
	for _, entry := range entries {
		if len(entry) == 1 && entry["Cherry Studio"] == cherryStudioURL && len(chats) == 0 {
			chats = append(chats, entry)
		} else if !allowLegacy {
			return nil, common.NewMessage("Only the Cherry Studio preset is supported")
		}
	}
	return chats, nil
}

func ValidateChats(value string) error {
	_, err := parseChats(value, false)
	return err
}

func UpdateChatsByJsonString(value string) error {
	chats, err := parseChats(value, true)
	if err != nil {
		Chats = []map[string]string{}
		return err
	}
	Chats = chats
	return nil
}

func Chats2JsonString() string {
	data, err := common.Marshal(Chats)
	if err != nil {
		common.SysLog(common.LogText("error marshalling chats: %s", err.Error()))
		return "[]"
	}
	return string(data)
}
