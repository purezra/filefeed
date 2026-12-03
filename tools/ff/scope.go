package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/sessions"
)

type sessionProject struct {
	Name    string `json:"name"`
	Folder  string `json:"folder"`
	Updated string `json:"updated"`
	Count   int    `json:"count"`
	Created string `json:"created,omitempty"`
	Chars   int    `json:"chars"`
}

type quickIndex struct {
	Agents   map[string]int   `json:"agents"`
	Projects []sessionProject `json:"projects"`
}

func projectFolder(s sessions.Session) string {
	if s.Agent == "cindy" {
		byPath, native := cindyRecords()
		item := byPath[heatFolderKey(s.Path)]
		if isCindyStore(s) {
			item = native[s.ID]
		}
		if item.project != "" {
			return item.project
		}
	}
	return s.Cwd
}

func inProject(folder, project string) bool {
	if project == "" {
		return true
	}
	if folder == "" {
		return false
	}
	folder, project = heatFolderKey(folder), heatFolderKey(project)
	return folder == project || strings.HasPrefix(folder, strings.TrimRight(project, "/")+"/")
}

func projects(match string) []sessionProject {
	return collectQuickIndex(localSessions("all"), match).Projects
}

func collectQuickIndex(all []sessions.Managed, match string) quickIndex {
	index := make(map[string]int)
	var latest []time.Time
	result := quickIndex{Agents: map[string]int{}, Projects: []sessionProject{}}
	match = strings.ToLower(match)
	for _, s := range all {
		result.Agents[rowAgent(s.Session)]++
		folder := projectFolder(s.Session)
		if folder == "" || !strings.Contains(strings.ToLower(folder), match) {
			continue
		}
		key := heatFolderKey(folder)
		updated := s.Last
		if updated.IsZero() {
			updated = s.Start
		}
		stamp := ""
		if !updated.IsZero() {
			stamp = updated.Local().Format(time.RFC3339)
		}
		if i, ok := index[key]; ok {
			result.Projects[i].Count++
			if updated.After(latest[i]) {
				latest[i] = updated
				result.Projects[i].Updated = stamp
			}
			continue
		}
		index[key] = len(result.Projects)
		latest = append(latest, updated)
		result.Projects = append(result.Projects, sessionProject{Name: projectName(folder), Folder: folder, Updated: stamp, Count: 1})
	}
	return result
}

// The desktop export includes descendants, so its sort values cover that same scope.
func projectQuickIndex(all []sessions.Managed) quickIndex {
	result := collectQuickIndex(all, "")
	index := make(map[string]int, len(result.Projects))
	for i, p := range result.Projects {
		index[heatFolderKey(p.Folder)] = i
	}
	totals := make([]projectDialogue, len(result.Projects))
	stats := scanSessions(all, func(s sessions.Session) projectDialogue {
		if projectFolder(s) == "" {
			return projectDialogue{}
		}
		return scanProjectDialogue(s)
	})
	for i, s := range all {
		key := heatFolderKey(projectFolder(s.Session))
		for key != "" {
			if j, ok := index[key]; ok {
				totals[j].merge(stats[i])
			}
			at := strings.LastIndexByte(key, '/')
			if at < 0 || key == "/" {
				break
			}
			key = key[:max(1, at)]
		}
	}
	for i, stat := range totals {
		const timestamp = "2006-01-02T15:04:05.000000000Z"
		p := &result.Projects[i]
		p.Chars, p.Updated = stat.Chars, ""
		if !stat.Created.IsZero() {
			p.Created = stat.Created.UTC().Format(timestamp)
		}
		if !stat.Updated.IsZero() {
			p.Updated = stat.Updated.UTC().Format(timestamp)
		}
	}
	return result
}

func exportScope(project, agent, from, to, output, layout string) (batchResult, error) {
	dates, err := parseDateRange(from, to)
	if err != nil {
		return batchResult{}, err
	}
	if agent == "" {
		agent = "all"
	}
	if !agentID.MatchString(agent) {
		return batchResult{}, errors.New("无效的 Agent ID")
	}
	if project == "" && !dates.active() {
		return batchResult{}, errors.New("请选择项目或日期范围")
	}
	if layout != "" && (project == "" || (layout != "agent" && layout != "flat")) {
		return batchResult{}, errors.New("无效的项目 ZIP 布局")
	}
	if output == "" || !strings.EqualFold(filepath.Ext(output), ".zip") {
		return batchResult{}, errors.New("请选择 ZIP 导出位置")
	}
	output, err = filepath.Abs(output)
	if err != nil {
		return batchResult{}, err
	}
	return exportSelection(project, agent, output, dates, true, false, layout)
}

func exportSelection(project, agent, output string, dates dateRange, zip, noCindy bool, layout string) (batchResult, error) {
	label := "Agent 会话"
	if project != "" {
		label = projectName(project)
	}
	dates.messageTimes = true
	manifest := batchManifest{Output: output, Zip: zip, Clean: true, Name: label}
	candidates := map[string]sessions.Session{}
	names := loadTopicNames()
	projectGroups := map[string]string{}
	usedNames := map[string]bool{}
	for _, s := range localSessions(agent) {
		if noCindy && rowAgent(s.Session) == "cindy" {
			continue
		}
		folder := projectFolder(s.Session)
		if !inProject(folder, project) {
			continue
		}
		if dates.active() {
			if exportByMessage(s.Session, dates) {
				if !overlapsDates(s.Session, dates) {
					continue
				}
			} else if !dates.includes(s.Start) {
				continue
			}
		}
		key := sessions.SessionRef(s.Session)
		candidates[key] = s.Session
		entry := batchEntry{Key: key, Groups: []string{rowAgent(s.Session)}}
		if layout != "" {
			name := rowAgent(s.Session)
			if name == "claude" {
				name = "claudecode"
			}
			entry.Groups[0] = name
			if layout == "flat" {
				entry.Groups = nil
				entry.FilePrefix = name
			}
		}
		if project == "" {
			folderKey := heatFolderKey(folder)
			group := projectGroups[folderKey]
			if group == "" {
				base := safeBatchName(projectName(folder))
				if base == "" {
					base = "项目"
				}
				group = base
				for n := 2; usedNames[strings.ToLower(group)]; n++ {
					stem := []rune(base)
					if len(stem) > 48 {
						stem = stem[:48]
					}
					group = fmt.Sprintf("%s (%d)", string(stem), n)
				}
				projectGroups[folderKey], usedNames[strings.ToLower(group)] = group, true
			}
			entry.Groups = append([]string{group}, entry.Groups...)
		}
		if s.Agent == "cindy" && zip {
			origin, record := cindyOrigin(s.Session, names)
			var groups []string
			if record.scheduled {
				groups = append(groups, "自动化")
			}
			groups = append(groups, origin.Channel, origin.Topic)
			if layout == "" {
				entry.Groups = append(entry.Groups, groups...)
				entry.Name = origin.Topic
			} else {
				if origin.Topic == "" {
					groups[len(groups)-1] = batchStem(batchEntry{}, s.Session)
				}
				entry.Name = strings.Join(groups, " · ")
			}
		}
		if !zip {
			entry.Name = rowAgent(s.Session)
		}
		manifest.Entries = append(manifest.Entries, entry)
	}
	return writeBatch(manifest, dates, func(key string) (sessions.Session, bool) {
		s, ok := candidates[key]
		return s, ok
	})
}

func runCleanCommand(args []string) error {
	flags := flag.NewFlagSet("ff "+args[0], flag.ContinueOnError)
	var run func() error
	encode := json.NewEncoder(os.Stdout).Encode
	if args[0] == "projects" {
		match := flags.String("match", "", "项目路径名称关键字")
		run = func() error { return encode(projects(*match)) }
	} else {
		project := flags.String("project", "", "项目完整目录")
		agent := flags.String("agent", "all", "Agent ID")
		from := flags.String("from", "", "起始日期，含当天")
		to := flags.String("to", "", "结束日期，含当天")
		days := flags.Int("days", 0, "最近 N 个本地自然日，含今天")
		output := flags.String("output", "", "ZIP 文件")
		run = func() error {
			if *days < 0 || *days > 36500 || (*days != 0 && (*from != "" || *to != "")) {
				return errors.New("--days 必须为有效天数且不能与 --from 或 --to 一起使用")
			}
			if *days > 0 {
				now := time.Now()
				*from, *to = now.AddDate(0, 0, 1-*days).Format(time.DateOnly), now.Format(time.DateOnly)
			}
			result, err := exportScope(*project, *agent, *from, *to, *output, "")
			if err != nil {
				return err
			}
			return encode(result)
		}
	}
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("存在多余参数")
	}
	if err := openEngine(); err != nil {
		return err
	}
	defer sessions.Saved()
	defer sessions.OneListing()()
	return run()
}
