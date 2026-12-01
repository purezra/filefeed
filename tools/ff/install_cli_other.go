//go:build !windows

package main

import "errors"

func installCLI() (string, error) {
	return "", errors.New("终端命令安装仅支持 Windows")
}
