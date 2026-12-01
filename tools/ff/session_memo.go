package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Memoize derived metadata only, and skip the cache for small files and sources
// that can change through a different file, such as a database and its WAL.
func readSessionMemo[T any](kind, path string, read func() (T, error)) (T, error) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() < 64<<10 {
		return read()
	}
	root, err := appData()
	if err != nil {
		return read()
	}
	dir := filepath.Join(root, "session-memo-v1")
	key := sha256.Sum256([]byte(kind + "\x00" + path))
	dest := filepath.Join(dir, fmt.Sprintf("%x.json", key))
	var entry struct {
		Size     int64
		Modified int64
		Value    T
	}
	if b, err := os.ReadFile(dest); err == nil && json.Unmarshal(b, &entry) == nil &&
		entry.Size == info.Size() && entry.Modified == info.ModTime().UnixNano() {
		return entry.Value, nil
	}
	value, err := read()
	if err != nil {
		return value, err
	}
	if after, err := os.Stat(path); err == nil && os.SameFile(info, after) &&
		after.Size() == info.Size() && after.ModTime().Equal(info.ModTime()) {
		entry.Size, entry.Modified, entry.Value = info.Size(), info.ModTime().UnixNano(), value
		if os.MkdirAll(dir, 0700) == nil {
			_ = writeAtomic(dest, func(w io.Writer) error { return json.NewEncoder(w).Encode(entry) })
		}
	}
	return value, nil
}
