package service

import (
	"fmt"
	"html"
	"net/url"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/oauth"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
)

func UnbindAccountOAuth(identity AuthIdentity, providerID int) error {
	enabled := model.AccountLoginMethods{
		Password: common.PasswordLoginEnabled,
		Passkey:  system_setting.PasskeySettingsSnapshot().Enabled,
		WeChat:   common.WeChatAuthEnabled,
	}
	for _, provider := range oauth.GetAllProviders() {
		if !provider.IsEnabled() {
			continue
		}
		if custom, ok := provider.(*oauth.GenericOAuthProvider); ok {
			enabled.CustomProviderIDs = append(enabled.CustomProviderIDs, custom.GetProviderId())
		} else {
			enabled.OAuthColumns = append(enabled.OAuthColumns, provider.ProviderUserIDColumn())
		}
	}
	return model.UnbindUserOAuthForSession(identity, providerID, enabled)
}

// AccountMailLanguage is the language of mail about a user's account: the
// language the user saved, else the one the request stated.
func AccountMailLanguage(c *gin.Context, userId int) string {
	if lang := model.GetUserLanguage(userId); lang != "" {
		return lang
	}
	return i18n.StatedLang(c)
}

// NotifyAccountSecurityChange never includes credentials or tokens. The caller
// records delivery failure independently from the already-committed change.
// eventKey names the change; the notice is written in lang (see
// AccountMailLanguage).
func NotifyAccountSecurityChange(lang, email, eventKey string, eventArgs ...map[string]any) error {
	if email == "" {
		return nil
	}
	event := html.EscapeString(i18n.Translate(lang, eventKey, eventArgs...))
	subject := i18n.Translate(lang, i18n.MsgEmailSecurityNoticeSubject, map[string]any{"SystemName": common.SystemName})
	content := fmt.Sprintf("<p>%s</p><p>%s</p>",
		i18n.Translate(lang, i18n.MsgEmailSecurityNoticeChanged, map[string]any{"Event": event}),
		i18n.Translate(lang, i18n.MsgEmailSecurityNoticeAdvice))
	return common.SendEmail(subject, email, content)
}

// SendFirstKeyEmail uses only the address on the locked account. Never include
// the credential in the subject, logs, or an API response.
func SendFirstKeyEmail(user model.User, base *url.URL, key string) error {
	lang := user.GetSetting().Language
	if lang == "" {
		lang = i18n.LangZhCN
	}
	subject := i18n.Translate(lang, i18n.MsgFirstKeySubject, map[string]any{"SystemName": common.SystemName})
	intro := i18n.Translate(lang, i18n.MsgFirstKeyIntro, map[string]any{"Username": user.Username})
	body := fmt.Sprintf(`<div style="max-width:600px;font:16px/1.7 sans-serif;color:#172033">
<p>%s</p><p>%s</p>
<div style="padding:16px;background:#f3f6fb;border-radius:8px">
<strong>API Key</strong><br><code style="word-break:break-all">%s</code><br><br>
<strong>OpenAI (Chat Completions / Responses) · Base URL</strong><br><code>%s</code><br><br>
<strong>Anthropic (Messages) · Base URL</strong><br><code>%s</code>
</div>
<p style="font-size:14px">%s</p></div>`,
		html.EscapeString(intro), html.EscapeString(i18n.Translate(lang, i18n.MsgFirstKeyUsage)),
		html.EscapeString(key), html.EscapeString(base.JoinPath("v1").String()),
		html.EscapeString(strings.TrimRight(base.String(), "/")),
		html.EscapeString(i18n.Translate(lang, i18n.MsgFirstKeySafety)))
	return common.SendCredentialEmail(subject, user.Email, body)
}
