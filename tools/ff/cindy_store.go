package main

import (
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/sessions"
)

type cindyRecord struct {
	sessions.Managed
	source      string
	project     string
	scheduled   bool
	telegramDM  bool
	channelNote []byte
}

type cindySnapshot struct {
	sig    string
	byPath map[string]cindyRecord
	native map[string]cindyRecord
}

var cindyCache struct {
	mu   sync.Mutex
	snap cindySnapshot
	dbs  map[string]*cindyPooledDB
}

type cindyPooledDB struct {
	db  *sql.DB
	sig string
}

func fileStamp(path string) string {
	info, err := os.Stat(path)
	if err != nil {
		return ""
	}
	stamp := fmt.Sprintf("%d:%d", info.Size(), info.ModTime().UnixNano())
	if wal, err := os.Stat(path + "-wal"); err == nil {
		stamp += fmt.Sprintf("|%d:%d", wal.Size(), wal.ModTime().UnixNano())
	}
	return stamp
}

func cindyDBSignature() (string, []string) {
	var paths []string
	for _, dir := range sessions.CindyDirs() {
		matches, _ := filepath.Glob(filepath.Join(dir, "cindy-*.db"))
		paths = append(paths, matches...)
	}
	sort.Strings(paths)
	var b strings.Builder
	for _, p := range paths {
		b.WriteString(p)
		b.WriteByte('=')
		b.WriteString(fileStamp(p))
		b.WriteByte(';')
	}
	return b.String(), paths
}

func cindyRecords() (map[string]cindyRecord, map[string]cindyRecord) {
	sig, paths := cindyDBSignature()
	cindyCache.mu.Lock()
	if cindyCache.snap.byPath != nil && cindyCache.snap.sig == sig {
		byPath, native := cindyCache.snap.byPath, cindyCache.snap.native
		cindyCache.mu.Unlock()
		return byPath, native
	}
	cindyCache.mu.Unlock()

	byPath, native := loadCindyRecordsFrom(paths)
	cindyCache.mu.Lock()
	cindyCache.snap = cindySnapshot{sig: sig, byPath: byPath, native: native}
	cindyCache.mu.Unlock()
	return byPath, native
}

func cindyDB(path string) (*sql.DB, error) {
	location := filepath.ToSlash(path)
	if !strings.HasPrefix(location, "/") {
		location = "/" + location
	}
	dsn := url.URL{Scheme: "file", Path: location, RawQuery: "mode=ro&_pragma=busy_timeout%281500%29"}
	return sql.Open("sqlite", dsn.String())
}

func cindyOpenForRead(path string) (*sql.DB, func(), error) {
	if !serving {
		db, err := cindyDB(path)
		if err != nil {
			return nil, func() {}, err
		}
		return db, func() { _ = db.Close() }, nil
	}
	db, err := cindyPooled(path)
	return db, func() {}, err
}

func cindyPooled(path string) (*sql.DB, error) {
	sig := fileStamp(path)
	cindyCache.mu.Lock()
	if cindyCache.dbs == nil {
		cindyCache.dbs = map[string]*cindyPooledDB{}
	}
	if pooled := cindyCache.dbs[path]; pooled != nil {
		if pooled.sig == sig {
			db := pooled.db
			cindyCache.mu.Unlock()
			return db, nil
		}
		_ = pooled.db.Close()
		delete(cindyCache.dbs, path)
	}
	cindyCache.mu.Unlock()

	db, err := cindyDB(path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(2)
	cindyCache.mu.Lock()
	if existing := cindyCache.dbs[path]; existing != nil {
		cindyCache.mu.Unlock()
		_ = db.Close()
		return existing.db, nil
	}
	cindyCache.dbs[path] = &cindyPooledDB{db: db, sig: sig}
	cindyCache.mu.Unlock()
	return db, nil
}

func closeCindyPool() {
	cindyCache.mu.Lock()
	defer cindyCache.mu.Unlock()
	for k, p := range cindyCache.dbs {
		_ = p.db.Close()
		delete(cindyCache.dbs, k)
	}
}

func loadCindyRecordsFrom(paths []string) (map[string]cindyRecord, map[string]cindyRecord) {
	byPath := map[string]cindyRecord{}
	native := map[string]cindyRecord{}
	for _, path := range paths {
		db, closeDB, err := cindyOpenForRead(path)
		if err != nil {
			continue
		}
		func() {
			defer closeDB()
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
			var needMeta []string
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
					if item.source == "telegram" || item.source == "discord" || item.source == "bot" {
						needMeta = append(needMeta, item.ID)
					}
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
			// Batch-load Telegram DM flags and [渠道说明] headers in ONE query per DB
			// instead of opening SQLite and querying per session during listing.
			if len(needMeta) > 0 {
				mrows, merr := db.Query(`SELECT session_id, COALESCE(content,''), COALESCE(agent_meta,'')
					FROM messages
					WHERE role='user' AND (rewind_at IS NULL OR rewind_at=0)
					  AND (instr(content, '[渠道说明]') > 0 OR instr(COALESCE(agent_meta,''), 'Telegram DM') > 0)
					ORDER BY created_at, rowid`)
				if merr == nil {
					for mrows.Next() {
						var sid, content, meta string
						if mrows.Scan(&sid, &content, &meta) != nil {
							continue
						}
						item, ok := native[sid]
						if !ok {
							continue
						}
						if strings.Contains(meta, `"channelName":"Telegram DM"`) || strings.Contains(meta, `"channelName": "Telegram DM"`) {
							item.telegramDM = true
						}
						if strings.Contains(content, "[渠道说明]") && len(item.channelNote) < 256<<10 {
							item.channelNote = append(item.channelNote, content...)
							item.channelNote = append(item.channelNote, '\n')
						}
						native[sid] = item
					}
					mrows.Close()
				}
			}
		}()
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
	db, closeDB, err := cindyOpenForRead(s.Path)
	if err != nil {
		return err
	}
	defer closeDB()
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

func cindyOrigin(s sessions.Session, names map[string]string) (cindyLabel, cindyRecord) {
	byPath, native := cindyRecords()
	item := byPath[heatFolderKey(s.Path)]
	label := cindyLabel{Channel: "来源未识别"}
	if isCindyStore(s) {
		item = native[s.ID]
		if item.source == "telegram" && item.telegramDM {
			return cindyLabel{Channel: "Telegram Bot · 私聊"}, item
		}
		if (item.source == "telegram" || item.source == "discord" || item.source == "bot") && len(item.channelNote) > 0 {
			label = cindyChannel(s.Cwd, item.channelNote, filepath.Join(filepath.Dir(s.Path), "pi-agent-home", "sessions", "native"), names)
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
