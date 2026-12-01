package main

import (
	"bytes"
	"database/sql"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
)

func TestOpenCodeRuneReplyIsExported(t *testing.T) {
	root := t.TempDir()
	if runtime.GOOS == "windows" {
		t.Setenv("USERPROFILE", root)
		t.Setenv("APPDATA", root)
		t.Setenv("LOCALAPPDATA", root)
	} else {
		t.Setenv("HOME", root)
	}
	t.Setenv("XDG_DATA_HOME", root)
	t.Setenv("XDG_CONFIG_HOME", root)
	t.Setenv("XDG_CACHE_HOME", root)
	dbPath := filepath.Join(root, "opencode", "opencode.db")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	schema := `
		CREATE TABLE session_v2 (id TEXT PRIMARY KEY, parent_id TEXT, directory TEXT, title TEXT, time_created INTEGER, time_updated INTEGER);
		CREATE TABLE session_message (id TEXT PRIMARY KEY, session_id TEXT, type TEXT, seq INTEGER, time_created INTEGER, time_updated INTEGER, data TEXT);
		CREATE TABLE session_part (message_id TEXT, session_id TEXT, ordinal INTEGER, type TEXT, data TEXT);
		INSERT INTO session_v2 (id, directory, title, time_created, time_updated) VALUES ('ses_rune', 'D:/', 'rune', 10, 20);
		INSERT INTO session_message (id, session_id, type, seq, time_created, time_updated, data) VALUES
			('msg_user', 'ses_rune', 'user', 1, 10, 10, '{"text":"看下菜单"}'),
			('msg_reply', 'ses_rune', 'assistant', 2, 11, 12, '{"content":[],"model":{"id":"m"}}');
		INSERT INTO session_part (message_id, session_id, ordinal, type, data) VALUES
			('msg_reply', 'ses_rune', 1, 'reasoning', '{"type":"reasoning","text":"先想一下"}'),
			('msg_reply', 'ses_rune', 2, 'text', '{"type":"text","text":"改好了"}');
	`
	if _, err := db.Exec(schema); err != nil {
		t.Fatal(err)
	}
	db.Close()

	if err := openEngine(); err != nil {
		t.Fatal(err)
	}
	defer sessions.OneListing()()
	var found sessions.Session
	ok := false
	for _, s := range localSessions("opencode") {
		if s.ID == "ses_rune" {
			found = s.Session
			ok = true
		}
	}
	if !ok {
		t.Fatal("rune session was not listed")
	}
	var dated bytes.Buffer
	if err := writeMarkdown(&dated, found, true, dateRange{
		start: time.UnixMilli(11), end: time.UnixMilli(12), messageTimes: true,
	}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(dated.String(), "看下菜单") || !strings.Contains(dated.String(), "改好了") {
		t.Fatal("dated Rune export did not keep just the matching reply")
	}
	var sawQuestion, sawAnswer bool
	if err := sessions.FileFeedParts(found, func(part sessions.Part) bool {
		if part.Role == "user" && strings.Contains(part.Text, "看下菜单") {
			sawQuestion = true
		}
		if part.Role == "assistant" && part.Kind == "text" && part.Text == "改好了" {
			sawAnswer = true
		}
		return true
	}); err != nil {
		t.Fatal(err)
	}
	if !sawQuestion || !sawAnswer {
		t.Fatalf("question %v answer %v", sawQuestion, sawAnswer)
	}
	var buf bytes.Buffer
	if err := writeMarkdown(&buf, found, true, dateRange{}); err != nil {
		t.Fatal(err)
	}
	body := buf.String()
	if !strings.Contains(body, "看下菜单") || !strings.Contains(body, "改好了") || strings.Contains(body, "先想一下") {
		t.Fatalf("clean markdown = %s", body)
	}
	rows := []sessionRow{{Agent: "opencode", ID: "ses_rune", Path: dbPath + "#ses_rune"}}
	fillOpenCodeTurns(rows)
	if rows[0].Prompts != 1 || rows[0].Replies != 1 || rows[0].Messages != 2 {
		t.Fatalf("turns = %+v", rows[0])
	}
}
