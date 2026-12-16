//go:build windows

package main

import (
	"os"
	"syscall"
)

// attachConsole gives the command line tool somewhere to write. The Windows
// build is a GUI program, which starts with no console: run from a terminal,
// what it prints would go nowhere. Output a pipe or a file already takes, as
// when the skill runs it, is left alone.
func attachConsole() {
	if validHandle(syscall.Stdout) && validHandle(syscall.Stderr) {
		return
	}
	const attachParentProcess = ^uintptr(0)
	attach := syscall.NewLazyDLL("kernel32.dll").NewProc("AttachConsole")
	if ok, _, _ := attach.Call(attachParentProcess); ok == 0 {
		return // started from Explorer: there is no terminal to write to
	}
	if out, err := os.OpenFile("CONOUT$", os.O_RDWR, 0); err == nil {
		if !validHandle(syscall.Stdout) {
			os.Stdout = out
		}
		if !validHandle(syscall.Stderr) {
			os.Stderr = out
		}
	}
	if !validHandle(syscall.Stdin) {
		if in, err := os.OpenFile("CONIN$", os.O_RDWR, 0); err == nil {
			os.Stdin = in
		}
	}
}

func validHandle(h syscall.Handle) bool {
	return h != 0 && h != syscall.InvalidHandle
}
