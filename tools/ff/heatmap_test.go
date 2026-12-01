package main

import (
	"bytes"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
)

func TestPiHeatMemoFollowsBranchAndFileChanges(t *testing.T) {
	root := t.TempDir()
	if runtime.GOOS == "windows" {
		t.Setenv("LOCALAPPDATA", root)
	} else {
		t.Setenv("XDG_CACHE_HOME", root)
	}
	at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.Local)
	path := filepath.Join(root, "session.jsonl")
	message := func(id, parent, role, text string) string {
		return fmt.Sprintf(`{"type":"message","id":%q,"parentId":%q,"timestamp":%q,"message":{"role":%q,"content":%q}}`+"\n",
			id, parent, at.Format(time.RFC3339), role, text)
	}
	data := message("a", "", "user", "问") + message("b", "a", "assistant", "旧答案") +
		message("c", "a", "assistant", "答") + message("d", "c", "toolResult", strings.Repeat("x", 70<<10))
	s := sessions.Session{Agent: "pi", Path: path, Start: at, Last: at}
	dates := dateRange{start: at, end: at.Add(time.Second)}
	for i, count := range []int{2, 2, 5} {
		if i == 2 {
			data += message("e", "b", "user", "续")
		}
		if i != 1 {
			if err := os.WriteFile(path, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
		}
		got, err := heatSession(s, dates)
		if err != nil || got[at.Format(time.DateOnly)] != count {
			t.Fatalf("iteration %d: got %v, want %d, err %v", i, got, count, err)
		}
	}
}

func TestFinishHeatRanksTheDaysFocus(t *testing.T) {
	got := finishHeat("2026-11-30", "2026-11-30", map[heatKey]heatCount{
		{"2026-11-30", "clashyaml", "codex"}: {chars: 10, keys: []string{"codex:1"}},
		{"2026-11-30", "clashyaml", "agy"}:   {chars: 30, keys: []string{"agy:1"}},
		{"2026-11-30", "filefeed", "pi"}:     {chars: 5, keys: []string{"pi:1"}},
	}, map[string]string{"clashyaml": `D:\work\clashyaml`, "filefeed": `D:\work\filefeed`},
		[]string{"agy", "codex", "pi"}, map[string]int{"pi": 1})
	day := got.Days["2026-11-30"]
	if got.Skipped["pi"] != 1 || day.Chars != 45 || len(day.Projects) != 2 {
		t.Fatalf("%+v", got)
	}
	if day.Projects[0].Name != "clashyaml" || day.Projects[0].Chars != 40 || day.Projects[0].Agents[0].Agent != "agy" {
		t.Fatalf("focus = %+v", day.Projects[0])
	}
	if day.Projects[1].Name != "filefeed" || day.Projects[1].Agents[0].Sessions[0] != "pi:1" {
		t.Fatalf("second = %+v", day.Projects[1])
	}
}

func TestGrokHeatAndMarkdown(t *testing.T) {
	root := t.TempDir()
	if runtime.GOOS == "windows" {
		t.Setenv("LOCALAPPDATA", root)
	} else {
		t.Setenv("XDG_CACHE_HOME", root)
	}
	if err := openEngine(); err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 11, 30, 23, 0, 0, 0, time.Local)
	path := filepath.Join(t.TempDir(), "updates.jsonl")
	shifted := start.Add(90 * time.Minute)
	update := func(at time.Time, kind, body string) string {
		return `{"timestamp":` + strconv.FormatInt(at.Unix(), 10) + `,"params":{"update":{"sessionUpdate":"` + kind + `","content":{"type":"text","text":"` + body + `"}}}}` + "\n"
	}
	data := update(start, "user_message_chunk", "Earlier") +
		update(shifted, "user_message_chunk", "你好") +
		update(shifted, "agent_thought_chunk", "Hidden reasoning") +
		update(shifted, "agent_message_chunk", "再见") +
		update(shifted.Add(time.Hour), "agent_message_chunk", "At exclusive end")
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	s := sessions.Session{Agent: "grok", ID: "fixture", Path: path, Start: start, Last: shifted}
	dates, err := parseHeatRange(shifted.Format(time.RFC3339), shifted.Add(time.Hour).Format(time.RFC3339))
	if err != nil {
		t.Fatal(err)
	}
	days, err := heatSession(s, dates)
	if err != nil || len(days) != 1 || days[shifted.Format(time.DateOnly)] != 4 {
		t.Fatalf("days = %v, err = %v", days, err)
	}
	for _, clean := range []bool{true, false} {
		var out bytes.Buffer
		if err := writeMarkdown(&out, s, clean, dateRange{}); err != nil {
			t.Fatal(err)
		}
		got := out.String()
		if !strings.Contains(got, "你好") || !strings.Contains(got, "再见") || strings.Contains(got, "Hidden reasoning") == clean {
			t.Fatalf("clean=%v, markdown = %q", clean, got)
		}
	}
}

func TestHermesHeatUsesMessageTime(t *testing.T) {
	start := time.Date(2026, 11, 30, 23, 0, 0, 0, time.Local)
	replied := start.Add(2 * time.Hour)
	path := filepath.Join(t.TempDir(), "state.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`
		CREATE TABLE messages (id INTEGER PRIMARY KEY, session_id TEXT, role TEXT, content TEXT, timestamp REAL);
		INSERT INTO messages (session_id, role, content, timestamp) VALUES
			('local session', 'user', '问', ?), ('local session', 'assistant', '回答', ?),
			('local session', 'tool', 'not dialogue', ?), ('other', 'assistant', 'not this session', ?)
	`, start.Unix(), replied.Unix(), replied.Unix(), replied.Unix())
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	s := sessions.Session{Agent: "hermes", Path: path + "#local+session", Start: start, Last: replied}
	dates := dateRange{start: replied.Add(-time.Hour), end: replied.Add(time.Hour)}
	days, err := heatSession(s, dates)
	if err != nil || len(days) != 1 || days[replied.Format(time.DateOnly)] != 2 {
		t.Fatalf("days = %v, err = %v", days, err)
	}
}
