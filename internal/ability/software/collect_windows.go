// SPDX-License-Identifier: AGPL-3.0-only
//go:build windows

package software

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const uninstallKey = `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`

func collectInstalled(includeStore bool) (Snapshot, error) {
	snapshot := Snapshot{Items: []Item{}, Warnings: []string{}, Coverage: []string{}}
	readable := false
	for _, view := range []uint32{registry.WOW64_64KEY, registry.WOW64_32KEY} {
		items, err := readRegistry(registry.LOCAL_MACHINE, uninstallKey, view, "machine")
		if err != nil {
			snapshot.Warnings = append(snapshot.Warnings, fmt.Sprintf("无法读取机器级软件注册视图 %d", view))
		} else {
			readable = true
			snapshot.Coverage = append(snapshot.Coverage, "machine")
		}
		snapshot.Items = append(snapshot.Items, items...)
	}
	users, err := registry.USERS.ReadSubKeyNames(-1)
	if err != nil {
		snapshot.Warnings = append(snapshot.Warnings, "无法枚举已加载的用户配置")
	} else {
		for _, sid := range users {
			if !strings.HasPrefix(sid, "S-1-5-21-") && !strings.HasPrefix(sid, "S-1-12-1-") {
				continue
			}
			if strings.HasSuffix(sid, "_Classes") {
				continue
			}
			for _, view := range []uint32{registry.WOW64_64KEY, registry.WOW64_32KEY} {
				items, err := readRegistry(registry.USERS, sid+`\`+uninstallKey, view, "loadedUser")
				if err != nil {
					snapshot.Warnings = append(snapshot.Warnings, "部分已加载用户的软件注册表不可读")
				} else {
					readable = true
					snapshot.Coverage = append(snapshot.Coverage, "loadedUsers")
				}
				snapshot.Items = append(snapshot.Items, items...)
			}
		}
	}
	if !readable && len(snapshot.Items) == 0 {
		return snapshot, errors.New("没有可读取的软件注册表")
	}
	if includeStore {
		items, scope, warning := readStore()
		snapshot.Items = append(snapshot.Items, items...)
		if scope != "" {
			snapshot.Coverage = append(snapshot.Coverage, scope)
		}
		if warning != "" {
			snapshot.Warnings = append(snapshot.Warnings, warning)
		}
	}
	snapshot.Coverage = unique(snapshot.Coverage)
	snapshot.Warnings = unique(snapshot.Warnings)
	return snapshot, nil
}

func readRegistry(root registry.Key, path string, view uint32, scope string) ([]Item, error) {
	key, err := registry.OpenKey(root, path, registry.ENUMERATE_SUB_KEYS|view)
	if errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer key.Close()
	names, err := key.ReadSubKeyNames(-1)
	if err != nil {
		return nil, err
	}
	items := []Item{}
	var firstErr error
	for _, name := range names {
		sub, err := registry.OpenKey(root, path+`\`+name, registry.QUERY_VALUE|view)
		if err != nil {
			if !errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) {
				firstErr = err
			}
			continue
		}
		item, show := registryItem(sub, scope)
		sub.Close()
		if show {
			items = append(items, item)
		}
	}
	return items, firstErr
}
func registryItem(key registry.Key, scope string) (Item, bool) {
	str := func(name string) string { s, _, _ := key.GetStringValue(name); return strings.TrimSpace(s) }
	name := str("DisplayName")
	system, _, _ := key.GetIntegerValue("SystemComponent")
	release := strings.ToLower(str("ReleaseType"))
	if name == "" || system == 1 || str("ParentKeyName") != "" || release == "update" || release == "hotfix" || release == "security update" {
		return Item{}, false
	}
	icon := str("DisplayIcon")
	uninstall := str("UninstallString")
	item := Item{Name: name, Version: str("DisplayVersion"), Publisher: str("Publisher"), Source: "desktop", Scopes: []string{scope}, InstallDate: str("InstallDate"), InstallLocation: str("InstallLocation"), displayIcon: icon, uninstallString: uninstall}
	item.CanOpen = executableFromIcon(icon) != ""
	item.CanUninstall = scope == "machine" && uninstall != ""
	if kb, _, err := key.GetIntegerValue("EstimatedSize"); err == nil && kb <= uint64((1<<63-1)/1024) {
		size := int64(kb) * 1024
		item.EstimatedSizeBytes = &size
	}
	return item, true
}

func openInstalled(item Item) (bool, string, string, map[string]any) {
	if item.Source == "store" && item.aumid != "" && slices.Contains(item.Scopes, "currentUser") {
		if err := startDetached("explorer.exe", "shell:AppsFolder\\"+item.aumid); err != nil {
			return false, "E_FAILED", "启动 Store 应用失败：" + err.Error(), nil
		}
		return true, "", "", map[string]any{"id": item.ID, "name": item.Name, "started": true}
	}
	if item.Source != "desktop" || !item.CanOpen {
		return false, "E_UNSUPPORTED", "此应用没有可验证的桌面启动程序", nil
	}
	path := executableFromIcon(item.displayIcon)
	if path == "" {
		return false, "E_NOT_FOUND", "启动程序不存在，请刷新清单", nil
	}
	if err := startDetached(path); err != nil {
		return false, "E_FAILED", "启动失败：" + err.Error(), nil
	}
	return true, "", "", map[string]any{"id": item.ID, "name": item.Name, "started": true}
}

func uninstallInstalled(item Item) (bool, string, string, map[string]any) {
	if item.Source == "store" && item.PackageName != "" && slices.Contains(item.Scopes, "currentUser") {
		encoded, _ := json.Marshal(item.PackageName)
		const script = `$ErrorActionPreference='Stop'; $package=[Console]::In.ReadToEnd()|ConvertFrom-Json; Remove-AppxPackage -Package $package -ErrorAction Stop; 'started'`
		cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script)
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		cmd.Stdin = strings.NewReader(string(encoded))
		if err := cmd.Start(); err != nil {
			return false, "E_FAILED", "启动 Store 应用卸载失败：" + err.Error(), nil
		}
		_ = cmd.Process.Release()
		return true, "", "", map[string]any{"id": item.ID, "name": item.Name, "started": true}
	}
	if item.Source != "desktop" || !item.CanUninstall || !slices.Contains(item.Scopes, "machine") {
		return false, "E_UNSUPPORTED", "仅支持已验证的整机桌面软件卸载", nil
	}
	line := strings.TrimSpace(item.uninstallString)
	if line == "" || strings.ContainsAny(line, "\r\n\x00") {
		return false, "E_PARAM", "卸载命令无效", nil
	}
	args, err := windows.DecomposeCommandLine(line)
	if err != nil || len(args) < 1 || len(args) > 128 {
		return false, "E_PARAM", "无法解析卸载程序参数", nil
	}
	exe := resolveExecutable(args[0])
	if exe == "" {
		return false, "E_NOT_FOUND", "卸载程序不存在，请刷新清单", nil
	}
	switch strings.ToLower(filepath.Base(exe)) {
	case "cmd.exe", "powershell.exe", "pwsh.exe", "wscript.exe", "cscript.exe", "mshta.exe", "rundll32.exe":
		return false, "E_UNSUPPORTED", "此卸载项使用了命令解释器，已阻止执行", nil
	}
	if strings.EqualFold(filepath.Base(exe), "msiexec.exe") {
		for i := 1; i < len(args); i++ {
			if strings.EqualFold(args[i], "/i") || strings.EqualFold(args[i], "/i/") {
				args[i] = "/x"
				break
			}
		}
	}
	if err := startDetached(exe, args[1:]...); err != nil {
		return false, "E_FAILED", "启动卸载程序失败：" + err.Error(), nil
	}
	return true, "", "", map[string]any{"id": item.ID, "name": item.Name, "started": true}
}

func startDetached(exe string, args ...string) error {
	cmd := exec.Command(exe, args...)
	if err := cmd.Start(); err != nil {
		return err
	}
	_ = cmd.Process.Release()
	return nil
}

func executableFromIcon(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if value[0] == '"' {
		if end := strings.Index(value[1:], "\""); end >= 0 {
			value = value[1 : end+1]
		}
	}
	if comma := strings.LastIndex(value, ","); comma >= 0 {
		value = value[:comma]
	}
	return resolveExecutable(strings.Trim(value, " \""))
}

func resolveExecutable(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if !filepath.IsAbs(value) && strings.EqualFold(filepath.Base(value), "msiexec.exe") {
		value = filepath.Join(os.Getenv("SystemRoot"), "System32", "msiexec.exe")
	}
	p, err := windows.UTF16PtrFromString(value)
	if err != nil {
		return ""
	}
	buffer := make([]uint16, 32768)
	n, err := windows.ExpandEnvironmentStrings(p, &buffer[0], uint32(len(buffer)))
	if err == nil && n > 0 && int(n) <= len(buffer) {
		value = windows.UTF16ToString(buffer[:n-1])
	}
	if !filepath.IsAbs(value) || !strings.EqualFold(filepath.Ext(value), ".exe") {
		return ""
	}
	info, err := os.Stat(value)
	if err != nil || info.IsDir() {
		return ""
	}
	return value
}

func hydrateIcons(items []Item) {
	input := make([]map[string]string, 0, len(items))
	for i := range items {
		path := executableFromIcon(items[i].displayIcon)
		if items[i].Source == "store" {
			path = items[i].InstallLocation
		}
		if path != "" {
			input = append(input, map[string]string{"id": items[i].ID, "path": path})
		}
	}
	if len(input) == 0 {
		return
	}
	data, _ := json.Marshal(input)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", iconScript)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.Stdin = strings.NewReader(string(data))
	out, err := cmd.Output()
	if err != nil {
		return
	}
	var icons map[string]string
	if json.Unmarshal(bytes.TrimPrefix(bytes.TrimSpace(out), []byte{0xef, 0xbb, 0xbf}), &icons) != nil {
		return
	}
	for i := range items {
		if raw := icons[items[i].ID]; raw != "" {
			items[i].IconData = "data:image/png;base64," + raw
		}
	}
}

const iconScript = `$ErrorActionPreference='SilentlyContinue'; [Console]::OutputEncoding=[Text.UTF8Encoding]::new($false); Add-Type -AssemblyName System.Drawing; $rows=@([Console]::In.ReadToEnd()|ConvertFrom-Json); $out=@{}; foreach($row in $rows){if(-not $row.path){continue}; try {if(Test-Path -LiteralPath $row.path -PathType Container){$base=$row.path; $row.path=@((Join-Path $base 'Assets\StoreLogo.png'),(Join-Path $base 'Assets\Square44x44Logo.png'),(Join-Path $base 'StoreLogo.png'))|Where-Object {Test-Path -LiteralPath $_}|Select-Object -First 1}; if(-not $row.path -or -not (Test-Path -LiteralPath $row.path)){continue}; if([IO.Path]::GetExtension($row.path) -eq '.png'){$bmp=[Drawing.Bitmap]::FromFile($row.path)}else{$icon=[Drawing.Icon]::ExtractAssociatedIcon($row.path);if($null -eq $icon){continue};$bmp=New-Object Drawing.Bitmap 32,32;$g=[Drawing.Graphics]::FromImage($bmp);$g.InterpolationMode=[Drawing.Drawing2D.InterpolationMode]::HighQualityBicubic;$g.DrawIcon($icon,0,0);$g.Dispose();$icon.Dispose()}; $scaled=New-Object Drawing.Bitmap 32,32;$g=[Drawing.Graphics]::FromImage($scaled);$g.InterpolationMode=[Drawing.Drawing2D.InterpolationMode]::HighQualityBicubic;$g.DrawImage($bmp,0,0,32,32);$ms=New-Object IO.MemoryStream;$scaled.Save($ms,[Drawing.Imaging.ImageFormat]::Png);$out[$row.id]=[Convert]::ToBase64String($ms.ToArray());$g.Dispose();$bmp.Dispose();$scaled.Dispose();$ms.Dispose()}catch{}}; ConvertTo-Json -InputObject $out -Compress`

// Constant script, no payload interpolation. No Win32_Product enumeration,
// installer invocation, network lookup or arbitrary application execution.
const storeScript = `$ErrorActionPreference='Stop'; [Console]::OutputEncoding=[Text.UTF8Encoding]::new($false); $scope='allUsers'; $warning=''; try {$packages=@(Get-AppxPackage -AllUsers -ErrorAction Stop)} catch { $scope='currentUser'; $warning='无法读取所有用户的 Store 应用，仅返回当前服务账户可见的软件'; $packages=@(Get-AppxPackage -ErrorAction Stop) }; $apps=@($packages | Where-Object {-not $_.IsFramework -and -not $_.IsResourcePackage -and -not $_.NonRemovable} | ForEach-Object {$appId=''; try {$manifest=Get-AppxPackageManifest $_; $app=$manifest.Package.Applications.Application|Select-Object -First 1; if($app){$appId=$_.PackageFamilyName+'!'+[string]$app.Id}}catch{}; [ordered]@{name=[string]$_.Name;version=$_.Version.ToString();publisher=[string]$_.Publisher;source='store';scopes=@($scope);packageName=[string]$_.PackageFullName;installLocation=[string]$_.InstallLocation;aumid=$appId}}); [ordered]@{items=$apps;scope=$scope;warning=$warning} | ConvertTo-Json -Compress -Depth 5`

func readStore() ([]Item, string, string) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", storeScript)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return nil, "", "Store 应用读取超时，桌面软件清单仍可用"
		}
		return nil, "", "Store 应用读取失败，桌面软件清单仍可用"
	}
	var raw struct {
		Items []struct {
			Item
			AUMID string `json:"aumid"`
		} `json:"items"`
		Scope   string `json:"scope"`
		Warning string `json:"warning"`
	}
	if err = json.Unmarshal(bytes.TrimPrefix(bytes.TrimSpace(out), []byte{0xef, 0xbb, 0xbf}), &raw); err != nil {
		return nil, "", "Store 应用返回格式无效"
	}
	items := make([]Item, 0, len(raw.Items))
	for _, entry := range raw.Items {
		item := entry.Item
		item.aumid = entry.AUMID
		item.CanOpen = item.aumid != ""
		item.CanUninstall = raw.Scope == "currentUser" && item.PackageName != ""
		items = append(items, item)
	}
	return items, "store-" + raw.Scope, raw.Warning
}
