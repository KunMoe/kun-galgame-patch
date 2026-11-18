package agentmcp

import "strings"

// Mirrors apps/web/app/constants/resource.ts.
var (
	typeKeys     = []string{"manual", "ai", "machine_polishing", "machine", "save", "crack", "fix", "mod", "r18", "decensor", "image", "other"}
	languageKeys = []string{"zh-Hans", "zh-Hant", "ja", "en", "other"}
	platformKeys = []string{"windows", "android", "macos", "ios", "linux", "other"}

	typeLabels = map[string]string{
		"manual": "人工翻译补丁", "ai": "AI 翻译补丁", "machine_polishing": "机翻润色",
		"machine": "机翻补丁", "save": "全 CG 存档", "crack": "破解补丁", "fix": "修正补丁",
		"mod": "魔改补丁", "r18": "R18 成人内容补丁", "decensor": "去马赛克补丁",
		"image": "修图补丁", "other": "其它补丁",
	}
	languageLabels = map[string]string{
		"zh-Hans": "简体中文", "zh-Hant": "繁體中文", "ja": "日语", "en": "英语", "other": "其它语言",
	}
	platformLabels = map[string]string{
		"windows": "Windows", "android": "Android", "macos": "macOS", "ios": "iOS",
		"linux": "Linux", "other": "其它平台",
	}
)

func labels(keys []string, names map[string]string) string {
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		if n, ok := names[k]; ok {
			out = append(out, n)
		} else if k != "" {
			out = append(out, k)
		}
	}
	return strings.Join(out, "、")
}
