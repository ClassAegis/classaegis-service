// SPDX-License-Identifier: AGPL-3.0-only
package clean

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var browserProfile = regexp.MustCompile(`^(Default|Profile [0-9]+)$`)
var chromiumCaches = []string{"Cache", "Code Cache", "GPUCache", "DawnGraphiteCache", "DawnWebGPUCache"}

func extraCategories() []Category {
	const local = `%LOCALAPPDATA%\`
	const roaming = `%APPDATA%\`
	rules := []Category{
		{ID: "browser_firefox", Name: "Firefox 缓存", Group: "浏览器缓存", Roots: []string{local + `Mozilla\Firefox\Profiles\*\cache2`}},
		{ID: "browser_chromium", Name: "其他 Chromium 浏览器缓存", Group: "浏览器缓存", Profiles: []string{
			local + `BraveSoftware\Brave-Browser\User Data`, local + `Vivaldi\User Data`, local + `Chromium\User Data`,
			local + `Opera Software\Opera Stable`, local + `Opera Software\Opera GX Stable`,
		}},
		{ID: "system_delivery", Name: "传递优化缓存", Group: "系统缓存", Roots: []string{`%SystemRoot%\ServiceProfiles\NetworkService\AppData\Local\Microsoft\Windows\DeliveryOptimization\Cache`}},
		{ID: "system_icons", Name: "图标缓存", Group: "系统缓存", Roots: []string{local + `Microsoft\Windows\Explorer`}, Match: func(name string) bool {
			name = strings.ToLower(name)
			return strings.HasPrefix(name, "iconcache_") && strings.HasSuffix(name, ".db")
		}},
		{ID: "system_shader", Name: "显卡驱动着色器缓存", Group: "系统缓存", Roots: []string{local + `NVIDIA\DXCache`, local + `NVIDIA\GLCache`, local + `AMD\DxCache`, local + `AMD\GLCache`}},
		{ID: "system_dumps", Name: "应用崩溃转储", Group: "诊断文件", Roots: []string{local + "CrashDumps"}, Match: func(name string) bool { return strings.EqualFold(filepath.Ext(name), ".dmp") }},
		{ID: "office_cache", Name: "Office 网页加载项缓存", Group: "应用缓存", Roots: []string{local + `Microsoft\Office\16.0\Wef\webview2\*\Cache`}},
		{ID: "steam_cache", Name: "Steam 网页缓存", Group: "应用缓存", Roots: []string{local + `Steam\htmlcache\Cache`, local + `Steam\htmlcache\Code Cache`}},
		{ID: "java_cache", Name: "Java 部署缓存", Group: "应用缓存", Roots: []string{roaming + `Sun\Java\Deployment\cache`}},
	}
	apps := []struct {
		id, name, group string
		roots           []string
	}{
		{"vscode", "VS Code", "应用缓存", []string{roaming + "Code", roaming + "Code - Insiders"}},
		{"discord", "Discord", "应用缓存", []string{roaming + "discord", roaming + "discordcanary", roaming + "discordptb"}},
		{"dingtalk", "钉钉", "应用缓存", []string{roaming + "DingTalk", local + "DingTalk"}},
		{"qqnt", "QQ", "应用缓存", []string{roaming + `Tencent\QQNT`, local + `Tencent\QQNT`}},
		{"wechat", "微信", "应用缓存", []string{roaming + `Tencent\WeChat`, local + `Tencent\WeChat`}},
		{"netease", "网易云音乐", "应用缓存", []string{local + `NetEase\CloudMusic`}},
		{"wps", "WPS", "应用缓存", []string{local + `Kingsoft\WPS Office`, roaming + `Kingsoft\WPS Office`}},
		{"zoom", "Zoom", "应用缓存", []string{roaming + "Zoom"}},
		{"teams", "Microsoft Teams", "应用缓存", []string{roaming + `Microsoft\Teams`}},
		{"cursor", "Cursor", "AI 应用缓存", []string{roaming + "Cursor"}},
		{"trae", "Trae", "AI 应用缓存", []string{roaming + "Trae", local + "Trae"}},
		{"windsurf", "Windsurf", "AI 应用缓存", []string{roaming + "Windsurf"}},
		{"doubao", "豆包", "AI 应用缓存", []string{local + `Doubao\User Data`, roaming + "Doubao"}},
		{"kimi", "Kimi", "AI 应用缓存", []string{roaming + "Kimi", local + "Kimi"}},
		{"yuanbao", "腾讯元宝", "AI 应用缓存", []string{roaming + `Tencent\Yuanbao`, local + "Yuanbao"}},
		{"claude", "Claude", "AI 应用缓存", []string{roaming + "Claude", roaming + "AnthropicClaude"}},
		{"chatgpt", "ChatGPT", "AI 应用缓存", []string{roaming + "ChatGPT", local + "ChatGPT"}},
		{"cherry", "Cherry Studio", "AI 应用缓存", []string{roaming + "CherryStudio", local + "CherryStudio"}},
	}
	for _, app := range apps {
		rules = append(rules, Category{ID: "app_" + app.id, Name: app.name, Group: app.group, Profiles: app.roots})
	}
	for i := range rules {
		rules[i].Default = true
		rules[i].Explicit = true
		rules[i].Recommended = rules[i].Group != "诊断文件"
	}
	return rules
}

// Expand only a whole-directory wildcard from the built-in rule, never from an environment variable.
func expandRuleRoots(template string) []string {
	parent, tail, wildcard := strings.Cut(template, `\*\`)
	if !wildcard {
		return []string{expandEnv(template)}
	}
	parent = expandEnv(parent)
	if !safeDirectory(parent) {
		return nil
	}
	entries, _ := os.ReadDir(parent)
	var roots []string
	for _, entry := range entries {
		if entry.IsDir() {
			roots = append(roots, filepath.Join(parent, entry.Name(), tail))
		}
	}
	return roots
}

func categoryRoots(category Category) []string {
	var roots []string
	for _, template := range category.Roots {
		roots = append(roots, expandRuleRoots(template)...)
	}
	for _, template := range category.Profiles {
		base := expandEnv(template)
		if !safeDirectory(base) {
			continue
		}
		dirs := []string{base}
		entries, _ := os.ReadDir(base)
		for _, entry := range entries {
			if entry.IsDir() && browserProfile.MatchString(entry.Name()) {
				dirs = append(dirs, filepath.Join(base, entry.Name()))
			}
		}
		for _, dir := range dirs {
			for _, cache := range chromiumCaches {
				roots = append(roots, filepath.Join(dir, cache))
			}
		}
	}
	return roots
}

func safeDirectory(path string) bool {
	path = filepath.Clean(path)
	if !filepath.IsAbs(path) || filepath.Dir(path) == path {
		return false
	}
	for ; filepath.Dir(path) != path; path = filepath.Dir(path) {
		info, err := os.Lstat(path)
		if err != nil || !info.IsDir() || isLinked(path, info) {
			return false
		}
	}
	return true
}
