package main

import (
	"os"
	"syscall"
)

// attachConsole connects a -H windowsgui binary to the parent terminal so CLI
// subcommands can print output.
func attachConsole() {
	const attachParentProcess = ^uint32(0) // (DWORD)-1
	k := syscall.NewLazyDLL("kernel32.dll")
	if r, _, _ := k.NewProc("AttachConsole").Call(uintptr(attachParentProcess)); r == 0 {
		return
	}
	if f, err := os.OpenFile("CONOUT$", os.O_RDWR, 0); err == nil {
		os.Stdout, os.Stderr = f, f
	}
	if f, err := os.OpenFile("CONIN$", os.O_RDWR, 0); err == nil {
		os.Stdin = f
	}
}
