// SPDX-License-Identifier: AGPL-3.0-only
// Package software provides installed-app inventory and locally confirmed actions.
package software

import (
	"crypto/sha256"
	"fmt"
	"sort"
	"strings"
	"time"
)

type Item struct {
	ID                 string   `json:"id"`
	Name               string   `json:"name"`
	Version            string   `json:"version,omitempty"`
	Publisher          string   `json:"publisher,omitempty"`
	Source             string   `json:"source"` // desktop | store
	Scopes             []string `json:"scopes"` // machine | loadedUser | allUsers | currentUser
	InstallDate        string   `json:"installDate,omitempty"`
	EstimatedSizeBytes *int64   `json:"estimatedSizeBytes,omitempty"`
	InstallLocation    string   `json:"installLocation,omitempty"`
	PackageName        string   `json:"packageName,omitempty"`
	IconData           string   `json:"iconData,omitempty"`
	CanOpen            bool     `json:"canOpen"`
	CanUninstall       bool     `json:"canUninstall"`
	displayIcon        string
	uninstallString    string
	aumid              string
}

type Snapshot struct {
	Items       []Item   `json:"items"`
	Warnings    []string `json:"warnings"`
	CollectedAt string   `json:"collectedAt"`
	Coverage    []string `json:"coverage"`
	Truncated   bool     `json:"truncated"`
}

type Collector func(includeStore bool) (Snapshot, error)
type Engine struct{ collect Collector }

func New() *Engine             { return &Engine{collect: collectInstalled} }
func (e *Engine) Name() string { return "software" }
func (e *Engine) Types() []string {
	return []string{"SOFTWARE_LIST", "SOFTWARE_OPEN", "SOFTWARE_UNINSTALL"}
}
func (e *Engine) Handle(_ string, kind string, payload map[string]any, _ func(map[string]any)) (bool, string, string, map[string]any) {
	if kind == "SOFTWARE_OPEN" || kind == "SOFTWARE_UNINSTALL" {
		id, _ := payload["id"].(string)
		if len(id) != 28 || !strings.HasPrefix(id, "app-") {
			return false, "E_PARAM", "软件编号无效", nil
		}
		snapshot, err := e.collect(true)
		if err != nil {
			return false, "E_FAILED", "无法重新验证软件清单", nil
		}
		for _, item := range normalize(snapshot.Items) {
			if item.ID != id {
				continue
			}
			if kind == "SOFTWARE_OPEN" {
				return openInstalled(item)
			}
			return uninstallInstalled(item)
		}
		return false, "E_NOT_FOUND", "软件已不存在，请刷新清单", nil
	}
	if kind != "SOFTWARE_LIST" {
		return false, "E_UNSUPPORTED_TYPE", "unknown software command", nil
	}
	includeStore := true
	if value, found := payload["includeStore"]; found {
		var ok bool
		includeStore, ok = value.(bool)
		if !ok {
			return false, "E_PARAM", "includeStore must be boolean", nil
		}
	}
	snapshot, err := e.collect(includeStore)
	if err != nil {
		return false, "E_FAILED", "读取已安装软件失败：" + err.Error(), nil
	}
	snapshot.Items = normalize(snapshot.Items)
	hydrateIcons(snapshot.Items)
	const limit = 4000
	if len(snapshot.Items) > limit {
		snapshot.Items = snapshot.Items[:limit]
		snapshot.Truncated = true
	}
	if snapshot.Warnings == nil {
		snapshot.Warnings = []string{}
	}
	desktop, store := 0, 0
	var knownBytes int64
	sizeKnown := 0
	for _, item := range snapshot.Items {
		if item.Source == "store" {
			store++
		} else {
			desktop++
		}
		if item.EstimatedSizeBytes != nil {
			knownBytes += *item.EstimatedSizeBytes
			sizeKnown++
		}
	}
	if snapshot.CollectedAt == "" {
		snapshot.CollectedAt = time.Now().UTC().Format(time.RFC3339)
	}
	return true, "", "", map[string]any{"items": snapshot.Items, "count": len(snapshot.Items), "desktopCount": desktop, "storeCount": store, "knownSizeBytes": knownBytes, "sizeKnownCount": sizeKnown, "collectedAt": snapshot.CollectedAt, "coverage": snapshot.Coverage, "warnings": snapshot.Warnings, "partial": len(snapshot.Warnings) > 0 || snapshot.Truncated, "truncated": snapshot.Truncated}
}

func normalize(input []Item) []Item {
	items := make([]Item, 0, len(input))
	seen := map[string]int{}
	for _, item := range input {
		item.Name = strings.TrimSpace(item.Name)
		item.Version = strings.TrimSpace(item.Version)
		item.Publisher = strings.TrimSpace(item.Publisher)
		if item.Name == "" {
			continue
		}
		if item.EstimatedSizeBytes != nil && *item.EstimatedSizeBytes < 0 {
			item.EstimatedSizeBytes = nil
		}
		// Merge the same version across registry views and loaded profiles.
		key := strings.ToLower(strings.Join([]string{item.Source, item.Name, item.Version, item.Publisher, item.PackageName}, "\x00"))
		if index, ok := seen[key]; ok {
			existing := &items[index]
			existing.Scopes = unique(append(existing.Scopes, item.Scopes...))
			if existing.EstimatedSizeBytes == nil {
				existing.EstimatedSizeBytes = item.EstimatedSizeBytes
			}
			if existing.InstallDate == "" {
				existing.InstallDate = item.InstallDate
			}
			if existing.InstallLocation == "" {
				existing.InstallLocation = item.InstallLocation
			}
			if existing.displayIcon == "" {
				existing.displayIcon = item.displayIcon
			}
			if existing.uninstallString == "" {
				existing.uninstallString = item.uninstallString
			}
			if existing.aumid == "" {
				existing.aumid = item.aumid
			}
			existing.CanOpen = existing.CanOpen || item.CanOpen
			existing.CanUninstall = existing.CanUninstall || item.CanUninstall
			continue
		}
		item.ID = fmt.Sprintf("app-%x", sha256.Sum256([]byte(key)))[:28]
		item.Scopes = unique(item.Scopes)
		if date, err := time.Parse("20060102", item.InstallDate); err == nil {
			item.InstallDate = date.Format("2006-01-02")
		} else if _, err = time.Parse("2006-01-02", item.InstallDate); err != nil {
			item.InstallDate = ""
		}
		seen[key] = len(items)
		items = append(items, item)
	}
	sort.SliceStable(items, func(i, j int) bool {
		a, b := strings.ToLower(items[i].Name), strings.ToLower(items[j].Name)
		if a == b {
			return items[i].ID < items[j].ID
		}
		return a < b
	})
	return items
}
func unique(input []string) []string {
	set := map[string]bool{}
	for _, s := range input {
		if s != "" {
			set[s] = true
		}
	}
	out := make([]string, 0, len(set))
	for s := range set {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}
