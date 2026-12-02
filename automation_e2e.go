//go:build e2e

package main

// The automation plugin lets a test drive the window from outside, as a
// screen reader would: build with -tags e2e and set MYGO_AUTOMATION to the
// socket path.
import _ "github.com/egoist/mygo/plugins/automation"
