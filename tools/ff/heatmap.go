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

// A day's dialogue is measured in characters of what was said, plus per-model
// token usage and estimated USD cost, grouped by project and then by agent.
type heatAgent struct {
	Agent        string          `json:"agent"`
	Chars        int             `json:"chars"`
	Sessions     []string        `json:"sessions"`
	Input        int             `json:"input,omitempty"`
	Output       int             `json:"output,omitempty"`
	CacheRead    int             `json:"cacheRead,omitempty"`
	CacheWrite   int             `json:"cacheWrite,omitempty"`
	CacheWrite1h int             `json:"cacheWrite1h,omitempty"`
	CostUSD      float64         `json:"costUsd,omitempty"`
	Unpriced     int             `json:"unpriced,omitempty"`
	Models       []modelUsageRow `json:"models,omitempty"`
}

type heatProject struct {
	Name       string      `json:"name"`
	Folder     string      `json:"folder"`
	Chars      int         `json:"chars"`
	Input      int         `json:"input,omitempty"`
	Output     int         `json:"output,omitempty"`
	CacheRead  int         `json:"cacheRead,omitempty"`
	CacheWrite int         `json:"cacheWrite,omitempty"`
	CostUSD    float64     `json:"costUsd,omitempty"`
	Unpriced   int         `json:"unpriced,omitempty"`
	Agents     []heatAgent `json:"agents"`
}

type heatDay struct {
	Chars      int           `json:"chars"`
	Input      int           `json:"input,omitempty"`
	Output     int           `json:"output,omitempty"`
	CacheRead  int           `json:"cacheRead,omitempty"`
	CacheWrite int           `json:"cacheWrite,omitempty"`
	CostUSD    float64       `json:"costUsd,omitempty"`
	Unpriced   int           `json:"unpriced,omitempty"`
	Projects   []heatProject `json:"projects"`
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
	chars  int
	keys   []string
	models map[string]sessions.Tokens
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
	cfg := loadPricingConfig()
	type proj struct {
		folder     string
		agents     []heatAgent
		chars      int
		input      int
		output     int
		cacheRead  int
		cacheWrite int
		costUSD    float64
		unpriced   int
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
		ha := heatAgent{Agent: key.agent, Chars: n.chars, Sessions: n.keys}
		if len(n.models) > 0 {
			mNames := make([]string, 0, len(n.models))
			for m := range n.models {
				mNames = append(mNames, m)
			}
			sort.Strings(mNames)
			for _, m := range mNames {
				t := n.models[m]
				if t.Input == 0 && t.Output == 0 && t.CacheRead == 0 && t.CacheWrite == 0 {
					continue
				}
				p := resolveModelPrice(cfg, m)
				cost := computeTokenCostUSD(cfg, p, t)
				ha.Input += t.Input
				ha.Output += t.Output
				ha.CacheRead += t.CacheRead
				ha.CacheWrite += t.CacheWrite
				ha.CacheWrite1h += t.CacheWrite1h
				if p.Priced {
					ha.CostUSD += cost
				} else {
					ha.Unpriced++
				}
				ha.Models = append(ha.Models, modelUsageRow{
					Model:        m,
					Input:        t.Input,
					Output:       t.Output,
					CacheRead:    t.CacheRead,
					CacheWrite:   t.CacheWrite,
					CacheWrite1h: t.CacheWrite1h,
					CostUSD:      cost,
					Priced:       p.Priced,
				})
			}
		}
		item.agents = append(item.agents, ha)
		item.chars += ha.Chars
		item.input += ha.Input
		item.output += ha.Output
		item.cacheRead += ha.CacheRead
		item.cacheWrite += ha.CacheWrite
		item.costUSD += ha.CostUSD
		item.unpriced += ha.Unpriced
	}
	days := map[string]heatDay{}
	for day, projects := range byDay {
		entry := heatDay{}
		for _, item := range projects {
			sortAgents(item.agents)
			entry.Chars += item.chars
			entry.Input += item.input
			entry.Output += item.output
			entry.CacheRead += item.cacheRead
			entry.CacheWrite += item.cacheWrite
			entry.CostUSD += item.costUSD
			entry.Unpriced += item.unpriced
			entry.Projects = append(entry.Projects, heatProject{
				Name:       projectName(item.folder),
				Folder:     item.folder,
				Chars:      item.chars,
				Input:      item.input,
				Output:     item.output,
				CacheRead:  item.cacheRead,
				CacheWrite: item.cacheWrite,
				CostUSD:    item.costUSD,
				Unpriced:   item.unpriced,
				Agents:     item.agents,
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

func mergeModelTokens(dst map[string]sessions.Tokens, model string, add sessions.Tokens) map[string]sessions.Tokens {
	if add.Input == 0 && add.Output == 0 && add.CacheRead == 0 && add.CacheWrite == 0 {
		return dst
	}
	if dst == nil {
		dst = map[string]sessions.Tokens{}
	}
	cur := dst[model]
	cur.Input += add.Input
	cur.Output += add.Output
	cur.CacheRead += add.CacheRead
	cur.CacheWrite += add.CacheWrite
	cur.CacheWrite1h += add.CacheWrite1h
	dst[model] = cur
	return dst
}

func buildHeatmap(from, to string) (heatResult, error) {
	dates, err := parseHeatRange(from, to)
	if err != nil {
		return heatResult{}, err
	}
	fromDay := dates.start.Local().Format(time.DateOnly)
	toDay := dates.end.Add(-time.Nanosecond).Local().Format(time.DateOnly)

	counts := map[heatKey]heatCount{}
	folders := map[string]string{}
	skipped := map[string]int{}
	seen := map[string]bool{}
	installed := make(chan []string, 1)
	go func() { installed <- sessions.FileFeedInstalledAgents() }()
	all := cachedLocalSessions("all", false)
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
		project := projectFolder(s.Session)
		folder := heatFolderKey(project)
		ref := sessions.SessionRef(s.Session)

		if scanned[i].err != nil {
			skipped[agent]++
		} else {
			for day, chars := range scanned[i].days {
				if _, ok := folders[folder]; !ok {
					folders[folder] = project
				}
				key := heatKey{day, folder, agent}
				count := counts[key]
				count.chars += chars
				count.keys = append(count.keys, ref)
				counts[key] = count
			}
		}

		// Attach per-day per-model tokens from Magpie's parsed session cache.
		dayModels := sessions.FileFeedSessionDayTokens(s.Session)
		addedFromDays := false
		for day, byModel := range dayModels {
			if day < fromDay || day > toDay {
				continue
			}
			addedFromDays = true
			if _, ok := folders[folder]; !ok {
				folders[folder] = project
			}
			key := heatKey{day, folder, agent}
			count := counts[key]
			for m, t := range byModel {
				count.models = mergeModelTokens(count.models, m, t)
			}
			if !containsString(count.keys, ref) {
				count.keys = append(count.keys, ref)
			}
			counts[key] = count
		}
		// Fallback for sessions whose parser didn't populate st.Days (e.g. single-day metadata-only sessions like Cline/Antigravity).
		if !addedFromDays && len(s.Models) > 0 {
			fallbackDay := ""
			if !s.Start.IsZero() {
				d := s.Start.Local().Format(time.DateOnly)
				if d >= fromDay && d <= toDay {
					fallbackDay = d
				}
			}
			if fallbackDay == "" && !s.Last.IsZero() {
				d := s.Last.Local().Format(time.DateOnly)
				if d >= fromDay && d <= toDay {
					fallbackDay = d
				}
			}
			if fallbackDay != "" {
				if _, ok := folders[folder]; !ok {
					folders[folder] = project
				}
				key := heatKey{fallbackDay, folder, agent}
				count := counts[key]
				for _, m := range s.Models {
					count.models = mergeModelTokens(count.models, m.Model, m.Tokens)
				}
				if !containsString(count.keys, ref) {
					count.keys = append(count.keys, ref)
				}
				counts[key] = count
			}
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
	return finishHeat(fromDay, toDay, counts, folders, agents, skipped), nil
}

func containsString(list []string, target string) bool {
	for _, item := range list {
		if item == target {
			return true
		}
	}
	return false
}
