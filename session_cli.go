package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

var cachedPortableSessionCLI = sync.OnceValues(func() (string, error) {
	path, err := unpackSessionCLI(dataDir(), bundledSessionCLI)
	if err != nil {
		return "", fmt.Errorf("无法释放会话读取组件：%w", err)
	}
	return path, nil
})

func unpackSessionCLI(dir string, contents []byte) (string, error) {
	sum := sha256.Sum256(contents)
	path, err := filepath.Abs(filepath.Join(dir, fmt.Sprintf("ff-%x.exe", sum[:8])))
	if err != nil {
		return "", err
	}
	if disk, _ := os.ReadFile(path); !bytes.Equal(disk, contents) {
		if err := writeRuntimeAsset(path, contents); err != nil {
			return "", err
		}
	}
	return path, nil
}
