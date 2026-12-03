package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
)

const usage = `FileFeed 会话归档
  ff save <agent|all> <YYYYMMDD> [--output <目录>]
  ff ff-cindy-20261122 [--output <目录>]
  ff projects
  ff export --output <ZIP> [--project <完整目录>] [--agent <ID>] [--days <天数> | --from <YYYY-MM-DD> --to <YYYY-MM-DD>]
  ff ff-claude-1 | ff ff-all-1 | ff ff-all-1-nocindy
  ff install
默认保存到 %LOCALAPPDATA%\FileFeed\AgentArchives。`

var agentID = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		fmt.Println(usage)
		return nil
	}
	if args[0] == "--filefeed" {
		return desktop(args[1:])
	}
	if args[0] == "install" && len(args) == 1 {
		path, err := installCLI()
		if err == nil {
			fmt.Println(path)
		}
		return err
	}
	if args[0] == "projects" || args[0] == "export" {
		return runCleanCommand(args)
	}
	if shortcut := projectShortcutPattern.FindStringSubmatch(args[0]); shortcut != nil {
		return runProjectShortcut(shortcut, args[1:])
	}
	if shortcut := strings.TrimPrefix(args[0], "ff-"); shortcut != args[0] {
		if separator := strings.LastIndexByte(shortcut, '-'); separator > 0 {
			args = append([]string{"save", shortcut[:separator], shortcut[separator+1:]}, args[1:]...)
		}
	}
	if len(args) < 3 || args[0] != "save" {
		return errors.New(usage)
	}
	flags := flag.NewFlagSet("ff save", flag.ContinueOnError)
	output := flags.String("output", "", "归档目录")
	if err := flags.Parse(args[3:]); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New(usage)
	}
	result, err := saveDay(args[1], args[2], *output)
	if err != nil {
		return err
	}
	if result.Matched == 0 {
		fmt.Println("当天没有匹配的会话。")
		return nil
	}
	fmt.Printf("%s\n已保存 %d/%d 个会话的 Markdown。\n", result.Path, result.Exported, result.Matched)
	if result.Exported < result.Matched {
		return errors.New("部分会话只有元数据或读取失败，详情见归档内的 manifest.json。")
	}
	return nil
}

func appData() (string, error) {
	root, err := os.UserCacheDir()
	return filepath.Join(root, "FileFeed"), err
}

// loadTopicNames reads optional "<chat_id>#<topic_id>" names so topics whose
// name only exists in the Telegram UI can still be shown.
func loadTopicNames() map[string]string {
	names := map[string]string{}
	root, err := appData()
	if err != nil {
		return names
	}
	data, err := os.ReadFile(filepath.Join(root, "AgentTopics.json"))
	if err != nil {
		return names
	}
	_ = json.Unmarshal(data, &names)
	return names
}

func openEngine() error {
	root, err := appData()
	if err != nil {
		return err
	}
	engine := filepath.Join(root, "session-engine")
	if err := os.MkdirAll(filepath.Join(engine, "data"), 0700); err != nil {
		return err
	}
	// Keep upstream caches and settings under FileFeed while preserving the
	// actual agent locations, including the user's XDG settings and AppData.
	appdir.UseExecutable(filepath.Join(engine, "ff.exe"))
	if reads := settings.Shared().SessionReads; reads != nil && reads.All {
		return nil
	}
	return settings.SetSessionReads(func(*settings.SessionReads) *settings.SessionReads {
		return &settings.SessionReads{Asked: true, All: true}
	})
}

type sessionRow struct {
	Key       string   `json:"key"`
	Agent     string   `json:"agent"`
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	Folder    string   `json:"folder"`
	Path      string   `json:"path"`
	Started   string   `json:"started"`
	Updated   string   `json:"updated"`
	RangeLast string   `json:"rangeLast,omitempty"`
	Models    []string `json:"models"`
	Size      int64    `json:"size"`
	Messages  int      `json:"messages"`
	Prompts   int      `json:"prompts,omitempty"`
	Replies   int      `json:"replies,omitempty"`
	Input     int      `json:"input"`
	Output    int      `json:"output"`
	Cache     int      `json:"cache"`
	Readable  bool     `json:"readable"`
	Channel   string   `json:"channel,omitempty"`
	TopicID   string   `json:"topicId,omitempty"`
	Topic     string   `json:"topic,omitempty"`
	Project   string   `json:"project,omitempty"`
	Scheduled bool     `json:"scheduled,omitempty"`
}

func row(s sessions.Managed, names map[string]string) sessionRow {
	models := make([]string, 0, len(s.Models))
	for _, model := range s.Models {
		models = append(models, model.Model)
	}
	when := func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return t.Local().Format(time.RFC3339)
	}
	prompts, replies := sessions.FileFeedTurns(s.Path)
	out := sessionRow{
		Key: sessions.SessionRef(s.Session), Agent: rowAgent(s.Session), ID: s.ID, Title: s.Title, Folder: s.Cwd,
		Prompts: prompts, Replies: replies,
		Path: s.Path, Started: when(s.Start), Updated: when(s.Last), Models: models, Size: s.Size, Messages: s.Messages,
		Input: s.Input, Output: s.Output, Cache: s.CacheRead + s.CacheWrite, Readable: s.Transcript,
	}
	if out.Agent == "cindy" && s.Path != "" {
		label, record := cindyOrigin(s.Session, names)
		out.Channel, out.TopicID, out.Topic = label.Channel, label.TopicID, label.Topic
		out.Project, out.Scheduled = record.project, record.scheduled
	}
	return out
}

func localSessions(agent string) []sessions.Managed {
	defer sessions.ShareListing()()
	var rows []sessions.Managed
	if agent == "all" || agent == "cindy" {
		_, native := cindyRecords()
		for _, s := range native {
			rows = append(rows, s.Managed)
		}
	}
	byPath, _ := cindyRecords()
	for _, s := range sessions.FileFeedList(agent) {
		if _, duplicate := byPath[sessions.SessionRef(s.Session)]; duplicate {
			continue
		}
		if agent == "all" || agent == rowAgent(s.Session) {
			rows = append(rows, s)
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].Last.Equal(rows[j].Last) {
			return sessions.SessionRef(rows[i].Session) < sessions.SessionRef(rows[j].Session)
		}
		return rows[i].Last.After(rows[j].Last)
	})
	return rows
}

func desktop(args []string) error {
	if len(args) == 0 {
		return errors.New("缺少会话操作")
	}
	if args[0] == "archive" && len(args) == 3 {
		result, err := saveDay(args[1], args[2], "")
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(result)
	}
	if err := openEngine(); err != nil {
		return err
	}
	defer sessions.Saved()
	defer sessions.OneListing()()
	encode := json.NewEncoder(os.Stdout).Encode
	switch {
	case args[0] == "install-cli" && len(args) == 1:
		path, err := installCLI()
		if err != nil {
			return err
		}
		return encode(path)
	case args[0] == "clean-zip" && (len(args) == 6 || len(args) == 7):
		layout := ""
		if len(args) == 7 {
			layout = args[6]
		}
		result, err := exportScope(args[1], args[2], args[3], args[4], args[5], layout)
		if err != nil {
			return err
		}
		return encode(result)
	case args[0] == "quick-index" && len(args) == 1:
		return encode(collectQuickIndex(localSessions("all"), ""))
	case args[0] == "quick-index" && len(args) == 2 && args[1] == "project":
		return encode(projectQuickIndex(localSessions("all")))
	case args[0] == "list" && len(args) == 1:
		all := localSessions("all")
		rows := make([]sessionRow, 0, len(all))
		names := loadTopicNames()
		for _, s := range all {
			rows = append(rows, row(s, names))
		}
		fillOpenCodeTurns(rows)
		savePreviewSources(all)
		return encode(rows)
	case args[0] == "list-range" && len(args) == 4:
		if !agentID.MatchString(args[1]) {
			return errors.New("请选择一个 Agent")
		}
		dates, err := parseDateRange(args[2], args[3])
		if err != nil {
			return err
		}
		if !dates.active() {
			return errors.New("请选择开始日期或结束日期")
		}
		return encode(listDateMatches(args[1], dates))
	case args[0] == "heatmap" && len(args) == 3:
		result, err := buildHeatmap(args[1], args[2])
		if err != nil {
			return err
		}
		return encode(result)
	case args[0] == "calendar" && len(args) == 2:
		result, err := listCalendar(args[1])
		if err != nil {
			return err
		}
		return encode(result)
	case args[0] == "batch" && len(args) == 2:
		result, err := exportBatch(args[1])
		if err != nil {
			return err
		}
		return encode(result)
	case args[0] == "read" && len(args) == 6:
		dates, err := parseDateRange(args[3], args[4])
		if err != nil {
			return err
		}
		before, err := strconv.Atoi(args[5])
		if err != nil || before < 0 {
			return errors.New("无效的预览位置")
		}
		if s, ok := previewSourceFor(args[1]); ok {
			preview, err := readPreview(s, args[2] == "clean", dates, before)
			if err == nil && len(preview.Parts) > 0 {
				return encode(preview)
			}
		}
		s, ok := findBatchSession(args[1])
		if !ok {
			return errors.New("找不到该会话，请刷新列表")
		}
		preview, err := readPreview(s, args[2] == "clean", dates, before)
		if err != nil {
			return err
		}
		return encode(preview)
	case (args[0] == "export" || args[0] == "export-clean") && (len(args) == 3 || len(args) == 5):
		s, ok := findBatchSession(args[1])
		if !ok {
			return errors.New("找不到该会话，请刷新列表")
		}
		var dates dateRange
		if len(args) == 5 {
			var err error
			dates, err = parseDateRange(args[3], args[4])
			if err != nil {
				return err
			}
		}
		return exportMarkdown(s, args[2], args[0] == "export-clean", dates)
	default:
		return errors.New("无效的会话操作")
	}
}
