package main

import (
	"bytes"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
)

func TestProjectScope(t *testing.T) {
	project := filepath.Join(t.TempDir(), "project")
	for _, folder := range []string{project, filepath.Join(project, "src")} {
		if !inProject(folder, project) {
			t.Fatalf("missing %q", folder)
		}
	}
	for _, folder := range []string{"", project + "-other"} {
		if inProject(folder, project) {
			t.Fatalf("included %q", folder)
		}
	}
}

func TestProjectShortcutReplacesOnlyItsOwnFiles(t *testing.T) {
	project := t.TempDir()
	name := "ff-all-1-nocindy"
	write := func(filename string) func(string) (batchResult, error) {
		return func(dir string) (batchResult, error) {
			return batchResult{Exported: 1}, os.WriteFile(filepath.Join(dir, filename), []byte("conversation"), 0600)
		}
	}
	result, err := writeProjectExport(project, name, write("older.md"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writeProjectExport(project, name, write("newer.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(result.Path, "older.md")); !os.IsNotExist(err) {
		t.Fatalf("stale export: %v", err)
	}
	if err := os.WriteFile(filepath.Join(result.Path, "newer.md"), []byte("user edit"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := writeProjectExport(project, name, write("next.md")); err == nil {
		t.Fatal("replaced a user-edited export")
	}
	body, err := os.ReadFile(filepath.Join(result.Path, "newer.md"))
	if err != nil || string(body) != "user edit" {
		t.Fatalf("user edit was lost: %q %v", body, err)
	}
}

func TestCindyDatabaseCleanExportClipsMessages(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cindy-test.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE messages (session_id TEXT, role TEXT, content TEXT, created_at INTEGER, rewind_at INTEGER);
		INSERT INTO messages VALUES ('native','user','old question',9,NULL), ('native','assistant','matching reply',10,NULL),
		('native','user','rewound question',11,1), ('native','user','later question',12,NULL);`)
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	var body bytes.Buffer
	s := sessions.Session{Agent: "cindy", ID: "native", Title: "old question", Path: path, Transcript: true}
	if err := writeMarkdown(&body, s, true, dateRange{start: time.UnixMilli(10), end: time.UnixMilli(12)}); err != nil {
		t.Fatal(err)
	}
	text := body.String()
	if !strings.Contains(text, "matching reply") || strings.Contains(text, "question") {
		t.Fatalf("incorrect conversation slice: %s", text)
	}
}
