package main

import (
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
)

func inflateRuntimeAsset(data []byte) ([]byte, error) {
	reader, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	return io.ReadAll(reader)
}

func writeRuntimeAsset(path string, contents []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".filefeed-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, writeErr := tmp.Write(contents)
	closeErr := tmp.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		// A concurrent launch may have installed and opened the same file.
		if disk, _ := os.ReadFile(path); !bytes.Equal(disk, contents) {
			return err
		}
	}
	return nil
}
