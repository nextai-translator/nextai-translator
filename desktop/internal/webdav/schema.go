package webdav

import (
	"math"
	"slices"
	"strings"

	"github.com/nextai-translator/nextai-translator/desktop/internal/settings"
)

// settingKeys are the settings that sync, in webdav-merge.ts's order:
// those that can safely be applied on another device.
var settingKeys = []string{
	"automaticCheckForUpdates", "apiKeys", "apiURL", "apiURLPath", "apiModel", "provider", "chatgptModel",
	"azureAPIKeys", "azureAPIURL", "azureAPIURLPath", "azureAPIModel", "azMaxWords",
	"miniMaxGroupID", "miniMaxAPIKey", "miniMaxAPIModel", "miniMaxM4ThinkingLevel", "miniMaxAPIURL",
	"moonshotAPIKey", "moonshotAPIModel",
	"geminiAPIURL", "geminiAPIKey", "geminiAPIModel", "autoTranslate", "defaultTargetLanguage",
	"writingTargetLanguage", "themeType", "i18n", "selectInputElementsText", "readSelectedWordsFromInputElementsText",
	"disableCollectingStatistics", "autoCollect", "languageDetectionEngine", "customModelName", "thinkingEnabled",
	"groqAPIURL", "groqAPIURLPath", "groqAPIModel", "groqAPIKey", "groqCustomModelName",
	"claudeAPIURL", "claudeAPIURLPath", "claudeAPIModel", "claudeAPIKey", "claudeCustomModelName",
	"cohereAPIKey", "cohereAPIModel", "deepSeekAPIKey", "deepSeekAPIModel", "cerebrasAPIKey", "cerebrasAPIModel",
	"teamoRouterAPIKey", "teamoRouterAPIModel", "openRouterAPIKey", "openRouterAPIModel",
	"fontSize", "uiFontSize", "iconSize", "noModelsAPISupport", "claudeThinking", "claudeThinkingLevel",
	"useCompactLookup",
}

// providers are the providers a synced setting or action may name
// (providers in src/common/constants.ts).
var providers = []string{
	"OpenAI", "ChatGPT", "Azure", "MiniMax", "Moonshot", "Gemini", "Ollama", "Groq", "Claude", "Kimi",
	"ChatGLM", "Cohere", "DeepSeek", "Cerebras", "TeamoRouter", "OpenRouter", "LiteLLM",
}

var builtinModes = []string{"translate", "polishing", "summarize", "analyze", "explain-code"}

// field checks a value the way settings-schema.ts does.
type field func(any) bool

func isString(v any) bool { _, ok := v.(string); return ok }
func isBool(v any) bool   { _, ok := v.(bool); return ok }
func isNumber(v any) bool {
	f, ok := v.(float64)
	return ok && !math.IsNaN(f) && !math.IsInf(f, 0)
}

func oneOf(choices ...string) field {
	return func(v any) bool { s, ok := v.(string); return ok && slices.Contains(choices, s) }
}

// record accepts an object whose listed fields are absent, null or valid.
func record(fields map[string]field) field {
	return func(v any) bool {
		m, ok := v.(map[string]any)
		if !ok {
			return false
		}
		for k, f := range fields {
			if x, ok := m[k]; ok && x != nil && !f(x) {
				return false
			}
		}
		return true
	}
}

var schema = func() map[string]field {
	s, b, n := field(isString), field(isBool), field(isNumber)
	proxy := record(map[string]field{
		"enabled": b, "protocol": oneOf("HTTP", "HTTPS"), "server": s, "port": s,
		"basicAuth": record(map[string]field{"username": s, "password": s}), "noProxy": s,
	})
	tts := record(map[string]field{
		"voices": func(v any) bool {
			list, ok := v.([]any)
			if !ok {
				return false
			}
			for _, voice := range list {
				m, ok := voice.(map[string]any)
				if !ok || !isString(m["lang"]) || !isString(m["voice"]) {
					return false
				}
			}
			return true
		},
		"provider": oneOf("LocalTTS", "WebSpeech", "EdgeTTS"), "volume": n, "rate": n,
	})
	m := map[string]field{
		"automaticCheckForUpdates": b, "apiKeys": s, "apiURL": s, "apiURLPath": s, "apiModel": s,
		"provider": oneOf(providers...), "chatgptModel": s, "azureAPIKeys": s, "azureAPIURL": s,
		"azureAPIURLPath": s, "azureAPIModel": s, "azMaxWords": n, "enableMica": b, "enableBackgroundBlur": b,
		"miniMaxGroupID": s, "miniMaxAPIKey": s, "miniMaxAPIModel": s, "miniMaxAPIURL": s, "moonshotAPIKey": s,
		"moonshotAPIModel": s, "geminiAPIURL": s, "geminiAPIKey": s, "geminiAPIModel": s, "autoTranslate": b,
		"defaultTranslateMode": s, "defaultTargetLanguage": s, "alwaysShowIcons": b, "hotkey": s,
		"displayWindowHotkey": s, "ocrHotkey": s, "quickTranslatorHotkey": s, "writingTargetLanguage": s,
		"writingHotkey": s, "writingNewlineHotkey": s, "themeType": oneOf("light", "dark", "followTheSystem"),
		"i18n": s, "tts": tts, "restorePreviousPosition": b, "runAtStartup": b, "selectInputElementsText": b,
		"readSelectedWordsFromInputElementsText": b, "disableCollectingStatistics": b,
		"allowUsingClipboardWhenSelectedTextNotAvailable": b, "pinned": b, "autoCollect": b,
		"hideTheIconInTheDock": b, "languageDetectionEngine": oneOf("google", "baidu", "bing", "local"),
		"autoHideWindowWhenOutOfFocus": b, "proxy": proxy, "customModelName": s, "ollamaAPIURL": s,
		"ollamaAPIModel": s, "ollamaCustomModelName": s, "ollamaModelLifetimeInMemory": s, "thinkingEnabled": b,
		"groqAPIURL": s, "groqAPIURLPath": s, "groqAPIModel": s, "groqAPIKey": s, "groqCustomModelName": s,
		"claudeAPIURL": s, "claudeAPIURLPath": s, "claudeAPIModel": s, "claudeAPIKey": s,
		"claudeCustomModelName": s, "kimiRefreshToken": s, "kimiAccessToken": s, "chatglmAccessToken": s,
		"chatglmRefreshToken": s, "cohereAPIKey": s, "cohereAPIModel": s, "deepSeekAPIKey": s,
		"deepSeekAPIModel": s, "cerebrasAPIKey": s, "cerebrasAPIModel": s, "teamoRouterAPIKey": s,
		"teamoRouterAPIModel": s, "openRouterAPIKey": s, "openRouterAPIModel": s, "liteLLMAPIURL": s,
		"liteLLMAPIKey": s, "liteLLMAPIModel": s, "fontSize": n, "uiFontSize": n, "iconSize": n,
		"noModelsAPISupport": b, "claudeThinking": b, "claudeThinkingLevel": oneOf("low", "medium", "high"),
		"useCompactLookup": b,
	}
	m["miniMaxM4ThinkingLevel"] = oneOf(append([]string{"auto"}, settings.MiniMaxM4ThinkingLevels...)...)
	return m
}()

// deviceKeys are the settings that stay on each device; an earlier build
// could have uploaded them, so they are removed from the file.
var deviceKeys = func() []string {
	var keys []string
	for k := range schema {
		if !slices.Contains(settingKeys, k) {
			keys = append(keys, k)
		}
	}
	return keys
}()

func isSettingValue(key string, v any) bool {
	return v == nil || schema[key](v)
}

var actionFields = []string{
	"syncId", "mode", "name", "icon", "rolePrompt", "commandPrompt", "apiModel", "provider",
	"outputRenderingFormat", "thinking", "thinkingLevel",
}

// builtinActions are the built-in actions as sync carries them
// (defaultActionSettings), by sync id.
var builtinActions = map[string]map[string]any{
	"mode:translate":    {"name": "Translate", "mode": "translate", "icon": "MdOutlineGTranslate", "syncId": "mode:translate"},
	"mode:polishing":    {"name": "Polishing", "mode": "polishing", "icon": "MdPalette", "syncId": "mode:polishing"},
	"mode:summarize":    {"name": "Summarize", "mode": "summarize", "icon": "MdOutlineSummarize", "syncId": "mode:summarize"},
	"mode:analyze":      {"name": "Analyze", "mode": "analyze", "icon": "MdOutlineAnalytics", "syncId": "mode:analyze"},
	"mode:explain-code": {"name": "Explain Code", "mode": "explain-code", "icon": "MdCode", "syncId": "mode:explain-code"},
}

const defaultActionID = "mode:translate"

// isSyncedAction is isSyncedAction in webdav-action-settings.ts.
func isSyncedAction(v any) bool {
	m, ok := v.(map[string]any)
	if !ok || !isString(m["name"]) || !isString(m["syncId"]) {
		return false
	}
	id := m["syncId"].(string)
	if mode, ok := m["mode"]; !ok {
		if !strings.HasPrefix(id, "custom:") {
			return false
		}
	} else if s, ok := mode.(string); !ok || !slices.Contains(builtinModes, s) || id != "mode:"+s {
		return false
	}
	for k, v := range m {
		if !slices.Contains(actionFields, k) {
			return false
		}
		var ok bool
		switch k {
		case "icon", "rolePrompt", "commandPrompt", "apiModel":
			ok = isString(v)
		case "provider":
			ok = oneOf(providers...)(v)
		case "outputRenderingFormat":
			ok = oneOf("text", "markdown", "latex")(v)
		case "thinking":
			ok = isBool(v)
		case "thinkingLevel":
			ok = oneOf("low", "medium", "high")(v)
		default:
			ok = true
		}
		if !ok {
			return false
		}
	}
	return true
}
