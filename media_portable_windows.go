//go:build filefeed_portable

package main

import _ "embed"

//go:embed assets/portable-mediainfo.dll
var bundledMediaDLL []byte

func mediaDLLContents() ([]byte, error) {
	return bundledMediaDLL, nil
}
