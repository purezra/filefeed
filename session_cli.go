package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

var cachedPortableSessionCLI = sync.OnceValues(func() (string, error) {
	if len(bundledSessionCLIGz) != 0 {
		path, err := unpackSessionCLIGz(dataDir(), bundledSessionCLIGz, bundledSessionCLIMeta)
		if err != nil {
			return "", fmt.Errorf("无法释放会话读取组件：%w", err)
		}
		go cleanupOldSessionCLIs(dataDir(), filepath.Base(path))
		return path, nil
	}
	path, err := unpackSessionCLI(dataDir(), bundledSessionCLI)
	if err != nil {
		return "", fmt.Errorf("无法释放会话读取组件：%w", err)
	}
	go cleanupOldSessionCLIs(dataDir(), filepath.Base(path))
	return path, nil
})

func hasBundledSessionCLI() bool {
	return len(bundledSessionCLIGz) != 0 || len(bundledSessionCLI) != 0
}

func unpackSessionCLIGz(dir string, gz []byte, meta string) (string, error) {
	shaHex, sizeStr, ok := strings.Cut(strings.TrimSpace(meta), ":")
	if ok && len(shaHex) >= 16 {
		if wantSize, err := strconv.ParseInt(sizeStr, 10, 64); err == nil && wantSize > 0 {
			path, err := filepath.Abs(filepath.Join(dir, "ff-"+shaHex+".exe"))
			if err != nil {
				return "", err
			}
			// Fast path: verify filename hash + exact byte size with a single stat (<0.1ms).
			if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && info.Size() == wantSize {
				return path, nil
			}
			raw, err := inflateRuntimeAsset(gz)
			if err != nil {
				return "", err
			}
			if err := writeRuntimeAsset(path, raw); err != nil {
				return "", err
			}
			return path, nil
		}
	}
	raw, err := inflateRuntimeAsset(gz)
	if err != nil {
		return "", err
	}
	return unpackSessionCLI(dir, raw)
}

func unpackSessionCLI(dir string, contents []byte) (string, error) {
	sum := sha256.Sum256(contents)
	path, err := filepath.Abs(filepath.Join(dir, fmt.Sprintf("ff-%x.exe", sum[:8])))
	if err != nil {
		return "", err
	}
	if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && info.Size() == int64(len(contents)) {
		if disk, _ := os.ReadFile(path); bytes.Equal(disk, contents) {
			return path, nil
		}
	}
	if err := writeRuntimeAsset(path, contents); err != nil {
		return "", err
	}
	return path, nil
}

func cleanupOldSessionCLIs(dir, keepBase string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if name == keepBase || !strings.HasPrefix(name, "ff-") || !strings.HasSuffix(name, ".exe") {
			continue
		}
		_ = os.Remove(filepath.Join(dir, name))
	}
}
