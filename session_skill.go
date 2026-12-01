package main

import (
	"bytes"
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

//go:embed skills/filefeed-sessions/SKILL.md
var fileFeedSkill string

type SessionSkillInstall struct {
	Path      string   `json:"path"`
	Installed int      `json:"installed"`
	Errors    []string `json:"errors"`
}

func (s Service) InstallSessionSkill() (SessionSkillInstall, error) {
	var result SessionSkillInstall
	home, err := os.UserHomeDir()
	if err != nil {
		return result, err
	}
	cli, err := s.SessionCLI()
	if err != nil {
		return result, err
	}
	body, err := os.ReadFile(cli)
	if err != nil {
		return result, err
	}
	cliDir := filepath.Join(dataDir(), "bin")
	if err := installSkillFile(filepath.Join(cliDir, "ff.exe"), body); err != nil {
		return result, fmt.Errorf("无法安装 FileFeed CLI：%w", err)
	}
	for i, root := range sessionSkillRoots(home) {
		path, err := filepath.Abs(filepath.Join(root, "filefeed-sessions", "SKILL.md"))
		if err == nil {
			err = installSkillFile(path, []byte(fileFeedSkill))
		}
		if err != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("%s · %v", root, err))
			continue
		}
		result.Installed++
		if i == 0 || result.Path == "" {
			result.Path = path
		}
	}
	return result, nil
}

func sessionSkillRoots(home string) []string {
	config := func(variable, fallback string) string {
		if dir := strings.TrimSpace(os.Getenv(variable)); dir != "" {
			return dir
		}
		return fallback
	}
	xdg := config("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	hermes := filepath.Join(home, ".hermes")
	if runtime.GOOS == "windows" {
		local := config("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
		hermes = filepath.Join(local, "hermes")
	}
	roots := []string{
		filepath.Join(home, ".agents", "skills"),
		filepath.Join(config("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude")), "skills"),
		filepath.Join(config("OPENCODE_CONFIG_DIR", filepath.Join(xdg, "opencode")), "skills"),
		filepath.Join(home, ".omp", "agent", "skills"),
		filepath.Join(config("GROK_HOME", filepath.Join(home, ".grok")), "skills"),
		filepath.Join(config("HERMES_HOME", hermes), "skills"),
	}
	legacyHermes := filepath.Join(home, ".hermes", "skills")
	if info, err := os.Stat(legacyHermes); err == nil && info.IsDir() && !strings.EqualFold(legacyHermes, roots[len(roots)-1]) {
		roots = append(roots, legacyHermes)
	}
	return roots
}

func installSkillFile(path string, body []byte) error {
	existing, err := os.ReadFile(path)
	if err == nil && bytes.Equal(existing, body) {
		return nil
	}
	if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("文件已链接到其他位置：%s", path)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	return writeRuntimeAsset(path, body)
}
