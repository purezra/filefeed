package main

import (
	"database/sql"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/sessions"
)

type cindyRecord struct {
	sessions.Managed
	source    string
	project   string
	scheduled bool
}

var cindyRecords = sync.OnceValues(loadCindyRecords)

func cindyDB(path string) (*sql.DB, error) {
	location := filepath.ToSlash(path)
	if !strings.HasPrefix(location, "/") {
		location = "/" + location
	}
	dsn := url.URL{Scheme: "file", Path: location, RawQuery: "mode=ro&_pragma=busy_timeout%281500%29"}
	return sql.Open("sqlite", dsn.String())
}

func loadCindyRecords() (map[string]cindyRecord, map[string]cindyRecord) {
	byPath := map[string]cindyRecord{}
	native := map[string]cindyRecord{}
	for _, dir := range sessions.CindyDirs() {
		paths, _ := filepath.Glob(filepath.Join(dir, "cindy-*.db"))
		for _, path := range paths {
			db, err := cindyDB(path)
			if err != nil {
				continue
			}
			// Older databases may lack project_dir or schedule_runs.
			query := func(project, scheduled string) (*sql.Rows, error) {
				return db.Query(`SELECT id, COALESCE(sdk_session_id,''), COALESCE(agent_kind,''),
					COALESCE(source,''), COALESCE(title,''), COALESCE(working_dir,''), ` + project + `,
					COALESCE(created_at,0), COALESCE(updated_at,0), ` + scheduled + `
					FROM sessions`)
			}
			rows, err := query("COALESCE(project_dir,'')", "COALESCE(id IN (SELECT session_id FROM schedule_runs),0)")
			if err != nil {
				rows, err = query("''", "COALESCE(id IN (SELECT session_id FROM schedule_runs),0)")
			}
			if err != nil {
				rows, err = query("COALESCE(project_dir,'')", "0")
			}
			if err != nil {
				rows, err = query("''", "0")
			}
			if err == nil {
				for rows.Next() {
					var sdk, kind string
					var start, last int64
					var item cindyRecord
					if rows.Scan(&item.ID, &sdk, &kind, &item.source, &item.Title, &item.Cwd, &item.project, &start, &last, &item.scheduled) != nil {
						continue
					}
					item.scheduled = item.scheduled || item.source == "scheduler"
					if strings.EqualFold(filepath.Ext(sdk), ".jsonl") {
						byPath[heatFolderKey(sdk)] = item
						if kind == "pi" {
							continue
						}
					}
					item.Agent, item.Path, item.Transcript = "cindy", path, true
					item.Start, item.Last = millisTime(start), millisTime(last)
					native[item.ID] = item
					if sdk != "" && (kind == "cc" || kind == "codex") {
						agent := kind
						if kind == "cc" {
							agent = "claude"
						}
						byPath[agent+":"+sdk] = item
					}
				}
				rows.Close()
			}
			db.Close()
		}
	}
	return byPath, native
}

func millisTime(at int64) time.Time {
	if at == 0 {
		return time.Time{}
	}
	return time.UnixMilli(at)
}

func isCindyStore(s sessions.Session) bool {
	return s.Agent == "cindy" && strings.EqualFold(filepath.Ext(s.Path), ".db")
}

func cindyStoreParts(s sessions.Session, each func(time.Time, sessions.Part) bool) error {
	db, err := cindyDB(s.Path)
	if err != nil {
		return err
	}
	defer db.Close()
	rows, err := db.Query(`SELECT created_at, role, COALESCE(content,'') FROM messages
		WHERE session_id=? AND (rewind_at IS NULL OR rewind_at=0) ORDER BY created_at,rowid`, s.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var at int64
		var part sessions.Part
		if err := rows.Scan(&at, &part.Role, &part.Text); err != nil {
			return err
		}
		switch part.Role {
		case "user", "assistant":
			part.Kind = "text"
		case "thinking", "tool_use", "tool_result":
			part.Kind = part.Role
		default:
			continue
		}
		if !each(millisTime(at), part) {
			break
		}
	}
	return rows.Err()
}

func sessionParts(s sessions.Session, each func(sessions.Part) bool) error {
	if isCindyStore(s) {
		return cindyStoreParts(s, func(_ time.Time, p sessions.Part) bool { return each(p) })
	}
	return sessions.FileFeedParts(s, each)
}

func datedSessionParts(s sessions.Session, each func(time.Time, sessions.Part) bool) error {
	if isCindyStore(s) {
		return cindyStoreParts(s, each)
	}
	return sessions.FileFeedDatedParts(s, each)
}

func cindyNativeTelegramDM(s sessions.Session) bool {
	db, err := cindyDB(s.Path)
	if err != nil {
		return false
	}
	defer db.Close()
	var found bool
	err = db.QueryRow(`SELECT EXISTS (
		SELECT 1 FROM messages WHERE session_id=? AND role='user' AND
		CASE WHEN json_valid(agent_meta) THEN json_extract(agent_meta,'$.hookSource.channelName') END = 'Telegram DM'
	)`, s.ID).Scan(&found)
	return err == nil && found
}

func cindyOrigin(s sessions.Session, names map[string]string) (cindyLabel, cindyRecord) {
	byPath, native := cindyRecords()
	item := byPath[heatFolderKey(s.Path)]
	label := cindyLabel{Channel: "来源未识别"}
	if isCindyStore(s) {
		item = native[s.ID]
		if item.source == "telegram" && cindyNativeTelegramDM(s) {
			return cindyLabel{Channel: "Telegram Bot · 私聊"}, item
		}
		if item.source == "telegram" || item.source == "discord" || item.source == "bot" {
			var body []byte
			_ = cindyStoreParts(s, func(_ time.Time, part sessions.Part) bool {
				if part.Role == "user" && strings.Contains(part.Text, "[渠道说明]") {
					body = append(body, part.Text...)
					body = append(body, '\n')
				}
				return len(body) < 256<<10
			})
			if len(body) > 0 {
				label = cindyChannel(s.Cwd, body, filepath.Join(filepath.Dir(s.Path), "pi-agent-home", "sessions", "native"), names)
			}
		}
	} else if item.source != "desktop" && item.source != "side-chat" && item.source != "scheduler" {
		label = cindyChannelFile(s.Cwd, s.Path, names)
	}
	if label.Channel == "电脑端" || label.Channel == "来源未识别" {
		switch item.source {
		case "telegram":
			label.Channel = "Telegram · 类型未识别"
		case "bot":
			label.Channel = "Cindy Bot"
		case "desktop", "side-chat", "scheduler":
			label.Channel = "电脑端"
		case "discord":
			label.Channel = "Discord"
		case "":
			if item.ID == "" {
				if f, err := os.Stat(s.Path); err != nil || f.Size() == 0 {
					label.Channel = "来源未识别"
				}
			}
		}
	}
	return label, item
}
