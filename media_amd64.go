//go:build !filefeed_portable

package main

import _ "embed"

//go:embed assets/mediainfo-amd64.dll.gz
var compressedMediaDLL []byte

func mediaDLLContents() ([]byte, error) {
	return inflateRuntimeAsset(compressedMediaDLL)
}
