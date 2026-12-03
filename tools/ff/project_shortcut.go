package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"time"

	"github.com/yetone/magpie/internal/sessions"
)

var projectShortcutPattern = regexp.MustCompile(`^ff-([a-z][a-z0-9-]*?)-([1-9][0-9]{0,4})(-nocindy)?$`)

const projectExportManifest = ".filefeed-export.json"

func runProjectShortcut(shortcut, args []string) error {
	days, _ := strconv.Atoi(shortcut[2])
	excludeCindy := shortcut[3] != ""
	if len(args) > 0 || days > 36500 || (excludeCindy && shortcut[1] != "all") {
		return errors.New("用法：ff-<agent>-<天数> 或 ff-all-<天数>-nocindy")
	}
	project, err := os.Getwd()
	if err != nil {
		return err
	}
	if err := openEngine(); err != nil {
		return err
	}
	defer sessions.Saved()
	defer sessions.OneListing()()
	now := time.Now()
	dates := dateRange{start: now.Add(-time.Duration(days) * 24 * time.Hour), end: now}
	result, err := writeProjectExport(project, shortcut[0], func(output string) (batchResult, error) {
		return exportSelection(project, shortcut[1], output, dates, false, excludeCindy, "")
	})
	if err != nil {
		return err
	}
	if result.Exported > 0 {
		fmt.Printf("已导出 %d 个纯净 Markdown 到 %s\n", result.Exported, result.Path)
	} else {
		fmt.Println("该目录在所选时间内没有可导出的对话。")
	}
	if result.Skipped > 0 {
		return fmt.Errorf("%d 个会话读取失败或仅有元数据", result.Skipped)
	}
	return nil
}

func writeProjectExport(project, name string, export func(string) (batchResult, error)) (batchResult, error) {
	var result batchResult
	if !filepath.IsAbs(project) || filepath.Base(name) != name || !projectShortcutPattern.MatchString(name) {
		return result, errors.New("无效的项目导出目录")
	}
	output := filepath.Join(project, name)
	stage, err := os.MkdirTemp(project, ".filefeed-export-")
	if err != nil {
		return result, err
	}
	defer func() {
		if stage != "" {
			_ = os.RemoveAll(stage)
		}
	}()
	next := filepath.Join(stage, "new")
	if err := os.Mkdir(next, 0700); err != nil {
		return result, err
	}
	result, err = export(next)
	result.Path = ""
	if err != nil || (result.Exported == 0 && result.Skipped > 0) {
		return result, err
	}
	files, err := projectExportFiles(next)
	if err != nil {
		return result, err
	}
	data, err := json.Marshal(files)
	if err != nil {
		return result, err
	}
	if err := os.WriteFile(filepath.Join(next, projectExportManifest), data, 0600); err != nil {
		return result, err
	}
	old := filepath.Join(stage, "previous")
	info, err := os.Lstat(output)
	switch {
	case err == nil:
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return result, fmt.Errorf("导出位置已被占用：%s", output)
		}
		if err := verifyProjectExport(output); err != nil {
			return result, err
		}
		if err := os.Rename(output, old); err != nil {
			return result, err
		}
	case !os.IsNotExist(err):
		return result, err
	}
	if err := os.Rename(next, output); err != nil {
		if info != nil {
			if rollback := os.Rename(old, output); rollback != nil {
				// Keep the previous export available if another process took the destination.
				recovery := stage
				stage = ""
				return result, fmt.Errorf("无法更新导出；原文件保留在 %s：%w", recovery, err)
			}
		}
		return result, err
	}
	result.Path = output
	return result, nil
}

func verifyProjectExport(dir string) error {
	files, err := projectExportFiles(dir)
	if err != nil {
		return err
	}
	body, err := os.ReadFile(filepath.Join(dir, projectExportManifest))
	if os.IsNotExist(err) && len(files) == 0 {
		return nil
	}
	var previous map[string]string
	if err == nil && json.Unmarshal(body, &previous) == nil && len(previous) == len(files) {
		for file, digest := range files {
			if previous[file] != digest {
				return fmt.Errorf("导出目录包含已修改的文件，请先移走旧目录：%s", dir)
			}
		}
		return nil
	}
	return fmt.Errorf("导出目录包含其他文件，请先移走旧目录：%s", dir)
}

func projectExportFiles(dir string) (map[string]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	files := make(map[string]string)
	for _, entry := range entries {
		if entry.Type() != 0 {
			return nil, fmt.Errorf("导出目录包含其他文件，请先移走旧目录：%s", dir)
		}
		if entry.Name() == projectExportManifest {
			continue
		}
		file, err := os.Open(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		hash := sha256.New()
		_, err = io.Copy(hash, file)
		file.Close()
		if err != nil {
			return nil, err
		}
		files[entry.Name()] = fmt.Sprintf("%x", hash.Sum(nil))
	}
	return files, nil
}
