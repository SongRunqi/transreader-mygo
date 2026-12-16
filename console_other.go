//go:build !windows

package main

// attachConsole does nothing here: the program has the terminal it ran in.
func attachConsole() {}
