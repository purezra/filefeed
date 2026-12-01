//go:build filefeed_portable

package main

import _ "embed"

//go:embed assets/portable-ff.exe
var bundledSessionCLI []byte
