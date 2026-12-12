package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"os"
	"testing"
	"time"
)

func TestUnpackSessionCLIGzFastPath(t *testing.T) {
	dir := t.TempDir()
	raw := []byte("portable session cli payload")
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	meta := fmt.Sprintf("%x:%d\n", sum[:8], len(raw))

	path, err := unpackSessionCLIGz(dir, buf.Bytes(), meta)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, raw) {
		t.Fatalf("unpacked = %q, err = %v", got, err)
	}
	// Second call hits stat-only fast path even without decompressing.
	path2, err := unpackSessionCLIGz(dir, nil, meta)
	if err != nil || path2 != path {
		t.Fatalf("fast path returned %q, %v", path2, err)
	}
}

func TestUnpackSessionCLI(t *testing.T) {
	dir := t.TempDir()
	bin := []byte("session reader version one")
	path, err := unpackSessionCLI(dir, bin)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("damaged file"), 0600); err != nil {
		t.Fatal(err)
	}
	gotPath, err := unpackSessionCLI(dir, bin)
	if err != nil || gotPath != path {
		t.Fatalf("unpack returned %q, %v", gotPath, err)
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, bin) {
		t.Fatalf("cache contains %q, %v", got, err)
	}
	nextPath, err := unpackSessionCLI(dir, []byte("session reader version two"))
	if err != nil || nextPath == path {
		t.Fatalf("new version returned %q, %v", nextPath, err)
	}
}

func TestBatchExportFilename(t *testing.T) {
	local := time.FixedZone("UTC+8", 8*60*60)
	at := time.Date(2026, 11, 22, 15, 30, 0, 0, local)
	if got, want := batchExportFilename("Telegram 群 · forcindy", at, "zip"), "Telegram 群 - forcindy_202611221530.zip"; got != want {
		t.Errorf("filename = %q, want %q", got, want)
	}
	if got, want := batchExportFilename("///", at, "md"), "filefeed_202611221530.md"; got != want {
		t.Errorf("empty filename = %q, want %q", got, want)
	}
}

func TestSessionExportFilename(t *testing.T) {
	local := time.FixedZone("UTC+8", 8*60*60)
	for _, test := range []struct {
		agent string
		at    time.Time
		clean bool
		want  string
	}{
		{"Pi", time.Date(2026, 11, 21, 15, 23, 42, 0, local), true, "pi_202611211523_filefeed_clean.md"},
		{"Claude Code", time.Date(2026, 11, 11, 0, 21, 0, 0, local), false, "claudecode_202611110021_filefeed.md"},
	} {
		if got := sessionExportFilename(test.agent, test.at, test.clean); got != test.want {
			t.Errorf("filename for %q = %q, want %q", test.agent, got, test.want)
		}
	}
}
