package main

import (
	"errors"
	"path"
	"runtime"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/sessions"
)

// A day's dialogue is measured in characters of what was said, grouped by
// project and then by agent, so a day can show where the words went.
type heatAgent struct {
	Agent    string   `json:"agent"`
	Chars    int      `json:"chars"`
	Sessions []string `json:"sessions"`
}

type heatProject struct {
	Name   string      `json:"name"`
	Folder string      `json:"folder"`
	Chars  int         `json:"chars"`
	Agents []heatAgent `json:"agents"`
}

type heatDay struct {
	Chars    int           `json:"chars"`
	Projects []heatProject `json:"projects"`
}

type heatResult struct {
	From    string             `json:"from"`
	To      string             `json:"to"`
	Days    map[string]heatDay `json:"days"`
	Agents  []string           `json:"agents"`
	Skipped map[string]int     `json:"skipped"`
}

type heatKey struct {
	day, folder, agent string
}

type heatCount struct {
	chars int
	keys  []string
}

func dialogueChars(part sessions.Part) int {
	if part.Kind != "text" || (part.Role != "user" && part.Role != "assistant") {
		return 0
	}
	return utf8.RuneCountInString(strings.TrimSpace(part.Text))
}

func projectName(folder string) string {
	name := strings.TrimRight(folder, `/\`)
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	if name == "" {
		if folder != "" {
			return folder
		}
		return "无工作目录"
	}
	return name
}

func heatFolderKey(folder string) string {
	if folder == "" {
		return ""
	}
	folder = strings.ReplaceAll(folder, "\\", "/")
	if runtime.GOOS == "windows" && strings.HasPrefix(folder, "//") {
		return "/" + strings.ToLower(path.Clean(folder))
	}
	if runtime.GOOS == "windows" && len(folder) > 1 && folder[1] == ':' {
		return strings.ToLower(path.Clean(folder))
	}
	return path.Clean(folder)
}

func finishHeat(from, to string, counts map[heatKey]heatCount, folders map[string]string, agents []string, skipped map[string]int) heatResult {
	type proj struct {
		folder string
		agents []heatAgent
		chars  int
	}
	byDay := map[string]map[string]*proj{}
	for key, n := range counts {
		projects := byDay[key.day]
		if projects == nil {
			projects = map[string]*proj{}
			byDay[key.day] = projects
		}
		item := projects[key.folder]
		if item == nil {
			item = &proj{folder: folders[key.folder]}
			projects[key.folder] = item
		}
		item.agents = append(item.agents, heatAgent{Agent: key.agent, Chars: n.chars, Sessions: n.keys})
		item.chars += n.chars
	}
	days := map[string]heatDay{}
	for day, projects := range byDay {
		entry := heatDay{}
		for _, item := range projects {
			sortAgents(item.agents)
			entry.Chars += item.chars
			entry.Projects = append(entry.Projects, heatProject{
				Name: projectName(item.folder), Folder: item.folder, Chars: item.chars, Agents: item.agents,
			})
		}
		sortProjects(entry.Projects)
		days[day] = entry
	}
	return heatResult{From: from, To: to, Days: days, Agents: agents, Skipped: skipped}
}

func sortAgents(agents []heatAgent) {
	for i := 1; i < len(agents); i++ {
		for j := i; j > 0 && agentBefore(agents[j], agents[j-1]); j-- {
			agents[j], agents[j-1] = agents[j-1], agents[j]
		}
	}
}

func agentBefore(a, b heatAgent) bool {
	return a.Chars > b.Chars || (a.Chars == b.Chars && a.Agent < b.Agent)
}

func sortProjects(projects []heatProject) {
	for i := 1; i < len(projects); i++ {
		for j := i; j > 0 && projectBefore(projects[j], projects[j-1]); j-- {
			projects[j], projects[j-1] = projects[j-1], projects[j]
		}
	}
}

func projectBefore(a, b heatProject) bool {
	return a.Chars > b.Chars || (a.Chars == b.Chars && a.Folder < b.Folder)
}

func parseHeatRange(from, to string) (dateRange, error) {
	if len(from) == len(time.DateOnly) && len(to) == len(time.DateOnly) {
		return parseDateRange(from, to)
	}
	start, fromErr := time.Parse(time.RFC3339Nano, from)
	end, toErr := time.Parse(time.RFC3339Nano, to)
	if fromErr != nil || toErr != nil || !start.Before(end) {
		return dateRange{}, errors.New("请选择有效的统计时间范围")
	}
	return dateRange{start: start, end: end}, nil
}

func heatSession(s sessions.Session, dates dateRange) (map[string]int, error) {
	if sessions.FileFeedMessageTimes(s.Agent) {
		if (!s.Last.IsZero() && s.Last.Before(dates.start)) || (!s.Start.IsZero() && !s.Start.Before(dates.end)) {
			return nil, nil
		}
	} else if !dates.includes(s.Start) {
		return nil, nil
	}
	days := map[string]int{}
	err := scanDialogue(s, func(at time.Time, chars int) {
		if dates.includes(at) {
			days[at.Local().Format(time.DateOnly)] += chars
		}
	})
	return days, err
}

func buildHeatmap(from, to string) (heatResult, error) {
	dates, err := parseHeatRange(from, to)
	if err != nil {
		return heatResult{}, err
	}
	counts := map[heatKey]heatCount{}
	folders := map[string]string{}
	skipped := map[string]int{}
	seen := map[string]bool{}
	installed := make(chan []string, 1)
	go func() { installed <- sessions.FileFeedInstalledAgents() }()
	all := localSessions("all")
	type scanResult struct {
		days map[string]int
		err  error
	}
	scanned := scanSessions(all, func(s sessions.Session) scanResult {
		days, err := heatSession(s, dates)
		return scanResult{days, err}
	})
	for i, s := range all {
		agent := rowAgent(s.Session)
		seen[agent] = true
		if scanned[i].err != nil {
			skipped[agent]++
			continue
		}
		project := projectFolder(s.Session)
		folder := heatFolderKey(project)
		for day, chars := range scanned[i].days {
			if _, ok := folders[folder]; !ok {
				folders[folder] = project
			}
			key := heatKey{day, folder, agent}
			count := counts[key]
			count.chars += chars
			count.keys = append(count.keys, sessions.SessionRef(s.Session))
			counts[key] = count
		}
	}
	for _, agent := range <-installed {
		seen[agent] = true
	}
	agents := make([]string, 0, len(seen))
	for agent := range seen {
		agents = append(agents, agent)
	}
	sort.Strings(agents)
	return finishHeat(
		dates.start.Local().Format(time.DateOnly),
		dates.end.Add(-time.Nanosecond).Local().Format(time.DateOnly),
		counts, folders, agents, skipped,
	), nil
}
