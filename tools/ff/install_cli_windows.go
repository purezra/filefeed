package main

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

func installCLI() (string, error) {
	root, err := appData()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(root, "bin")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	target := filepath.Join(dir, "ff.exe")
	if !strings.EqualFold(exe, target) {
		input, err := os.Open(exe)
		if err != nil {
			return "", err
		}
		defer input.Close()
		if err := writeAtomic(target, func(w io.Writer) error {
			_, err := io.Copy(w, input)
			return err
		}); err != nil {
			return "", err
		}
	}
	for _, agent := range []string{"all", "claude", "claude-desktop", "cindy", "codex", "pi", "omp", "opencode"} {
		for days := 1; days <= 31; days++ {
			name := fmt.Sprintf("ff-%s-%d", agent, days)
			if err := writeCLIShim(dir, name); err != nil {
				return "", err
			}
			if agent == "all" {
				if err := writeCLIShim(dir, name+"-nocindy"); err != nil {
					return "", err
				}
			}
		}
	}
	return target, addToUserPath(dir)
}

func writeCLIShim(dir, name string) error {
	return writeAtomic(filepath.Join(dir, name+".cmd"), func(w io.Writer) error {
		_, err := fmt.Fprintf(w, "@echo off\r\n\"%%~dp0ff.exe\" %s\r\nexit /b %%errorlevel%%\r\n", name)
		return err
	})
}

func addToUserPath(dir string) error {
	const script = `
$ErrorActionPreference = 'Stop'
$key = [Microsoft.Win32.Registry]::CurrentUser.CreateSubKey('Environment')
try {
  $previous = [string]$key.GetValue('Path', '', [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames)
  $bin = $env:FILEFEED_BIN_PATH
  if (-not ($previous.Split(';') | Where-Object { [Environment]::ExpandEnvironmentVariables($_.Trim().Trim('"')).TrimEnd('\') -ieq $bin })) {
    $next = if ($previous -eq '') { $bin } else { $previous.TrimEnd(';') + ';' + $bin }
    $kind = if ($key.GetValueNames() -contains 'Path') { $key.GetValueKind('Path') } else { [Microsoft.Win32.RegistryValueKind]::ExpandString }
    $key.SetValue('Path', $next, $kind)
  }
} finally {
  $key.Dispose()
}
`
	var encoded bytes.Buffer
	for _, char := range utf16.Encode([]rune(script)) {
		_ = binary.Write(&encoded, binary.LittleEndian, char)
	}
	powershell := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	cmd := exec.Command(powershell, "-NoProfile", "-NonInteractive", "-EncodedCommand", base64.StdEncoding.EncodeToString(encoded.Bytes()))
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	cmd.Env = append(os.Environ(), "FILEFEED_BIN_PATH="+dir)
	if _, err := cmd.Output(); err != nil {
		return fmt.Errorf("无法更新当前用户的 PATH：%w", err)
	}
	change, _ := syscall.UTF16PtrFromString("Environment")
	notify := syscall.NewLazyDLL("user32.dll").NewProc("SendMessageTimeoutW")
	var result uintptr
	_, _, _ = notify.Call(0xFFFF, 0x001A, 0, uintptr(unsafe.Pointer(change)), 0x0002, 200, uintptr(unsafe.Pointer(&result)))
	return nil
}
