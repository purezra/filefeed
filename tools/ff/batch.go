package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/sessions"
)

type batchEntry struct {
	Key        string   `json:"key"`
	Name       string   `json:"name"`
	Folder     string   `json:"folder"`
	Groups     []string `json:"-"`
	FilePrefix string   `json:"-"`
}

type batchManifest struct {
	Output  string       `json:"output"`
	Zip     bool         `json:"zip"`
	Merge   bool         `json:"merge"`
	Clean   bool         `json:"clean"`
	Name    string       `json:"name"`
	From    string       `json:"from"`
	To      string       `json:"to"`
	Entries []batchEntry `json:"entries"`
}

type batchResult struct {
	Path     string   `json:"path"`
	Matched  int      `json:"matched"`
	Exported int      `json:"exported"`
	Skipped  int      `json:"skipped"`
	Empty    int      `json:"empty"`
	Errors   []string `json:"errors,omitempty"`
}

// Stage each conversation so a reader error can't leave a partial entry.
func exportBatch(manifestPath string) (batchResult, error) {
	var result batchResult
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return result, err
	}
	var manifest batchManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return result, fmt.Errorf("无效的批量导出清单：%w", err)
	}
	if manifest.Output == "" {
		return result, fmt.Errorf("缺少导出位置")
	}
	if len(manifest.Entries) == 0 {
		return result, fmt.Errorf("没有可导出的会话")
	}
	dates, err := parseDateRange(manifest.From, manifest.To)
	if err != nil {
		return result, err
	}
	list := make(map[string]sessions.Session)
	for _, s := range localSessions("all") {
		list[sessions.SessionRef(s.Session)] = s.Session
	}
	return writeBatch(manifest, dates, func(key string) (sessions.Session, bool) {
		if s, ok := list[key]; ok {
			return s, true
		}
		return findBatchSession(key)
	})
}

func writeBatch(manifest batchManifest, dates dateRange, find func(string) (sessions.Session, bool)) (batchResult, error) {
	var result batchResult
	result.Matched = len(manifest.Entries)
	if result.Matched == 0 {
		return result, nil
	}
	var err error
	if manifest.Zip || manifest.Merge {
		err = writeAtomic(manifest.Output, func(w io.Writer) error {
			var archive *zip.Writer
			if manifest.Zip {
				archive = zip.NewWriter(w)
			} else if _, err := fmt.Fprintf(w, "# %s\n", safeBatchName(manifest.Name)); err != nil {
				return err
			}
			for i, entry := range manifest.Entries {
				s, ok := find(entry.Key)
				if !ok {
					result.skip(entry, "找不到该会话")
					continue
				}
				if !s.Transcript {
					result.skip(entry, "当前读取器仅支持该会话的元数据")
					continue
				}
				if manifest.Merge && entry.Name != "" {
					s.Title = entry.Name
					if entry.Folder != "" {
						s.Title = entry.Folder + " · " + s.Title
					}
				}
				var body bytes.Buffer
				if err := writeMarkdown(&body, s, manifest.Clean, dates); err != nil {
					result.skipWrite(entry, err)
					continue
				}
				out := w
				if archive != nil {
					if exportByMessage(s, dates) {
						s.Last = time.Time{}
						if dates.messageTimes {
							s.Title = ""
						}
					}
					var err error
					entryPath := zipEntryName(manifest.Name, entry.Folder, batchFilename(i, entry, s))
					if len(entry.Groups) > 0 {
						segments := []string{path.Dir(entryPath)}
						for _, group := range entry.Groups {
							if name := safeBatchName(group); name != "" {
								segments = append(segments, name)
							}
						}
						entryPath = path.Join(append(segments, path.Base(entryPath))...)
					}
					out, err = archive.Create(entryPath)
					if err != nil {
						return err
					}
				} else if _, err := io.WriteString(w, "\n---\n\n"); err != nil {
					return err
				}
				if _, err := out.Write(body.Bytes()); err != nil {
					return err
				}
				result.Exported++
			}
			if result.Exported == 0 {
				return errNoDatedContent
			}
			if archive != nil {
				return archive.Close()
			}
			return nil
		})
	} else {
		if err := os.MkdirAll(manifest.Output, 0o700); err != nil {
			return result, err
		}
		for i, entry := range manifest.Entries {
			s, ok := find(entry.Key)
			if !ok {
				result.skip(entry, "找不到该会话")
				continue
			}
			if !s.Transcript {
				result.skip(entry, "当前读取器仅支持该会话的元数据")
				continue
			}
			dir := manifest.Output
			if folder := safeBatchName(entry.Folder); folder != "" {
				dir = filepath.Join(dir, folder)
			}
			if err := os.MkdirAll(dir, 0o700); err != nil {
				result.skip(entry, err.Error())
				continue
			}
			filenameSession := s
			if exportByMessage(s, dates) {
				filenameSession.Title = ""
				filenameSession.Last = time.Time{}
			}
			if err := writeAtomic(filepath.Join(dir, batchFilename(i, entry, filenameSession)), func(w io.Writer) error {
				return writeMarkdown(w, s, manifest.Clean, dates)
			}); err != nil {
				result.skipWrite(entry, err)
				continue
			}
			result.Exported++
		}
	}
	if errors.Is(err, errNoDatedContent) {
		return result, nil
	}
	if err == nil && (!dates.active() || result.Exported > 0) {
		result.Path = manifest.Output
	}
	return result, err
}

func (r *batchResult) skipWrite(entry batchEntry, err error) {
	if errors.Is(err, errNoDatedContent) {
		r.Empty++
		return
	}
	r.skip(entry, err.Error())
}

func (r *batchResult) skip(entry batchEntry, reason string) {
	r.Skipped++
	name := entry.Name
	if name == "" {
		name = entry.Key
	}
	r.Errors = append(r.Errors, name+": "+reason)
}

func findBatchSession(key string) (sessions.Session, bool) {
	agent, id, ok := strings.Cut(key, ":")
	if !ok {
		return sessions.Session{}, false
	}
	if agent == "cindy" {
		_, native := cindyRecords()
		if item, ok := native[id]; ok {
			return item.Session, true
		}
	}
	return sessions.Find(agent, id)
}

func batchFilename(n int, entry batchEntry, s sessions.Session) string {
	name := batchStem(entry, s)
	prefix := fmt.Sprintf("%03d", n+1)
	if agent := safeBatchName(entry.FilePrefix); agent != "" {
		prefix = agent + "-" + prefix
	}
	if !s.Last.IsZero() {
		prefix += "-" + s.Last.Local().Format("20060102")
	}
	id := safeBatchName(s.ID)
	if name == "" || name == id {
		return prefix + "-" + id + ".md"
	}
	if len(id) > 8 {
		id = id[:8]
	}
	return prefix + "-" + name + "-" + id + ".md"
}

// batchStem prefers the name the caller gave, then the topic, then the
// session title. Cindy's channel note is a prompt prefix rather than a title,
// so it is not useful as a file name.
func batchStem(entry batchEntry, s sessions.Session) string {
	name := safeBatchName(entry.Name)
	if boilerplateBatchName(name) {
		name = safeBatchName(entry.Folder)
	}
	if name == "" {
		name = safeBatchName(s.Title)
	}
	if boilerplateBatchName(name) {
		name = ""
	}
	if name == "" {
		name = safeBatchName(s.ID)
	}
	if runes := []rune(name); len(runes) > 40 {
		name = string(runes[:40])
	}
	return name
}

func boilerplateBatchName(name string) bool {
	return strings.HasPrefix(name, "[渠道说明]") || strings.Contains(name, "本条来自 Telegram") || strings.Contains(name, "本条来自 Discord")
}

func zipEntryName(root, folder, file string) string {
	parts := []string{safeBatchName(root)}
	if parts[0] == "" {
		parts[0] = "filefeed"
	}
	if folder = safeBatchName(folder); folder != "" {
		parts = append(parts, folder)
	}
	return path.Join(append(parts, file)...)
}

// safeBatchName keeps a display name usable as one file or folder name.
func safeBatchName(name string) string {
	name = strings.Map(func(r rune) rune {
		if r < 32 {
			return ' '
		}
		if strings.ContainsRune(`<>:"/\|?*`, r) {
			return '-'
		}
		return r
	}, name)
	name = strings.Join(strings.Fields(name), " ")
	runes := []rune(strings.Trim(name, " .-"))
	if len(runes) > 60 {
		runes = runes[:60]
	}
	return strings.TrimSpace(string(runes))
}
