package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
)

// 外观偏好单独存一个文件，避免和文件看板的 config.json 混在一起。
func themePath() string {
	return filepath.Join(dataDir(), "theme.json")
}

func normalizeThemeSource(source string) mygo.ThemeSource {
	switch mygo.ThemeSource(strings.ToLower(strings.TrimSpace(source))) {
	case mygo.ThemeLight:
		return mygo.ThemeLight
	case mygo.ThemeDark:
		return mygo.ThemeDark
	default:
		return mygo.ThemeSystem
	}
}

// loadThemeSource 读取上次选择的外观；文件缺失或损坏时跟随系统。
func loadThemeSource() mygo.ThemeSource {
	b, err := os.ReadFile(themePath())
	if err != nil {
		return mygo.ThemeSystem
	}
	var saved struct {
		Source string `json:"source"`
	}
	if json.Unmarshal(b, &saved) != nil {
		return mygo.ThemeSystem
	}
	return normalizeThemeSource(saved.Source)
}

func saveThemeSource(source mygo.ThemeSource) {
	b, err := json.Marshal(struct {
		Source string `json:"source"`
	}{Source: string(source)})
	if err != nil {
		return
	}
	_ = writeRuntimeAsset(themePath(), append(b, '\n'))
}

// ThemeSource 返回当前外观设置：system / light / dark。
func (Service) ThemeSource() string {
	return string(mygo.Theme.Source())
}

// SetThemeSource 切换外观：窗口、页面与任务栏图标立即跟随，并记住选择。
func (Service) SetThemeSource(source string) string {
	applied := normalizeThemeSource(source)
	mygo.Theme.SetSource(applied)
	saveThemeSource(applied)
	// Theme.SetSource 不走系统主题变更的回调，这里同步一次窗口图标。
	for _, win := range mygo.Windows() {
		applyWindowIcon(win)
	}
	return string(applied)
}
