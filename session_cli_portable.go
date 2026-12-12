//go:build filefeed_portable

package main

import _ "embed"

var bundledSessionCLI []byte

//go:embed assets/portable-ff.exe.gz
var bundledSessionCLIGz []byte

//go:embed assets/portable-ff.meta
var bundledSessionCLIMeta string
