package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
)

type memoEntry struct {
	Size     int64           `json:"s,omitempty"`
	Modified int64           `json:"m,omitempty"`
	Stamp    string          `json:"t,omitempty"`
	Value    json.RawMessage `json:"v"`
}

var memoState struct {
	mu      sync.RWMutex
	loaded  bool
	dirty   bool
	path    string
	entries map[string]memoEntry
}

func memoStorePath() string {
	root, err := appData()
	if err != nil {
		return ""
	}
	return filepath.Join(root, "session-memo-v2.json")
}

func ensureMemoLoaded() {
	want := memoStorePath()
	memoState.mu.RLock()
	if memoState.loaded && memoState.path == want {
		memoState.mu.RUnlock()
		return
	}
	memoState.mu.RUnlock()

	memoState.mu.Lock()
	defer memoState.mu.Unlock()
	if memoState.loaded && memoState.path == want {
		return
	}
	memoState.path = want
	memoState.dirty = false
	memoState.entries = map[string]memoEntry{}
	if memoState.path != "" {
		if b, err := os.ReadFile(memoState.path); err == nil {
			_ = json.Unmarshal(b, &memoState.entries)
			if memoState.entries == nil {
				memoState.entries = map[string]memoEntry{}
			}
		}
	}
	memoState.loaded = true
}

func flushSessionMemo() {
	memoState.mu.Lock()
	if !memoState.loaded || !memoState.dirty || memoState.path == "" {
		memoState.mu.Unlock()
		return
	}
	snapshot := make(map[string]memoEntry, len(memoState.entries))
	for k, v := range memoState.entries {
		snapshot[k] = v
	}
	path := memoState.path
	memoState.dirty = false
	memoState.mu.Unlock()

	if os.MkdirAll(filepath.Dir(path), 0700) == nil {
		_ = writeAtomic(path, func(w io.Writer) error { return json.NewEncoder(w).Encode(snapshot) })
	}
}

func memoKey(kind, path string) string {
	sum := sha256.Sum256([]byte(kind + "\x00" + path))
	return fmt.Sprintf("%x", sum[:16])
}

// Memoize derived metadata for regular files of any size in a single in-memory
// store backed by session-memo-v2.json, avoiding hundreds of NTFS file opens.
func readSessionMemo[T any](kind, path string, read func() (T, error)) (T, error) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return read()
	}
	ensureMemoLoaded()
	key := memoKey(kind, path)
	size, mod := info.Size(), info.ModTime().UnixNano()

	memoState.mu.RLock()
	entry, ok := memoState.entries[key]
	memoState.mu.RUnlock()
	if ok && entry.Size == size && entry.Modified == mod && len(entry.Value) > 0 {
		var value T
		if json.Unmarshal(entry.Value, &value) == nil {
			return value, nil
		}
	}

	value, err := read()
	if err != nil {
		return value, err
	}
	if after, err := os.Stat(path); err == nil && os.SameFile(info, after) &&
		after.Size() == size && after.ModTime().UnixNano() == mod {
		if raw, merr := json.Marshal(value); merr == nil {
			memoState.mu.Lock()
			memoState.entries[key] = memoEntry{Size: size, Modified: mod, Value: raw}
			memoState.dirty = true
			memoState.mu.Unlock()
		}
	}
	return value, nil
}

// readKeyedMemo caches derived metadata for database-backed sessions keyed by a
// caller-supplied validator stamp (e.g. session updated_at + db mtime/size).
func readKeyedMemo[T any](kind, id, stamp string, read func() (T, error)) (T, error) {
	if stamp == "" {
		return read()
	}
	ensureMemoLoaded()
	key := memoKey(kind, id)

	memoState.mu.RLock()
	entry, ok := memoState.entries[key]
	memoState.mu.RUnlock()
	if ok && entry.Stamp == stamp && len(entry.Value) > 0 {
		var value T
		if json.Unmarshal(entry.Value, &value) == nil {
			return value, nil
		}
	}

	value, err := read()
	if err != nil {
		return value, err
	}
	if raw, merr := json.Marshal(value); merr == nil {
		memoState.mu.Lock()
		memoState.entries[key] = memoEntry{Stamp: stamp, Value: raw}
		memoState.dirty = true
		memoState.mu.Unlock()
	}
	return value, nil
}
