// Package desktop is the part of TransReader that needs macOS itself: the
// accessibility API that reads and replaces the text a user selects or edits,
// simulated keystrokes, the clipboard, and Vision for reading text off the
// screen. Go does not reach those without cgo, so a Swift module implements
// them (see AGENTS.md).
package desktop

import "github.com/egoist/mygo/native"

// The errors an implementation reports, which Go compares with errors.Is.
var (
	// ErrNoTarget is a call on an app whose focused element holds no text.
	ErrNoTarget = native.NewError("no_target")
	// ErrNoCopy is a Cmd+C that copied nothing.
	ErrNoCopy = native.NewError("no_copy")
	// ErrCaptureCanceled is the user closing the region selection.
	ErrCaptureCanceled = native.NewError("capture_canceled")
)

// Permission is a privacy permission of the system.
type Permission string

const (
	// Accessibility lets the app read and change other apps' elements.
	Accessibility Permission = "accessibility"
	// ScreenRecording lets the app capture the screen.
	ScreenRecording Permission = "screen_recording"
	// InputMonitoring lets the app watch the keyboard and the mouse.
	InputMonitoring Permission = "input_monitoring"
)

// App is an application the system reports as running.
type App struct {
	// PID is the process id.
	PID int
	// Name is the name the user sees, such as "Safari".
	Name string
	// BundleID is the bundle identifier, such as "com.apple.Safari".
	BundleID string
}

// BrowserPage is a page open in a tab of a browser.
type BrowserPage struct {
	// App is the name of the browser, such as "Safari".
	App string
	// Title is the page's title, as the tab shows it.
	Title string
	// URL is the page's address.
	URL string
}

// Bounds is a rectangle on the screen, in points, with its origin at the top
// left corner of the primary display, as the system reports windows.
type Bounds struct {
	X      float64
	Y      float64
	Width  float64
	Height float64
}

// Text is the text of a focused element.
type Text struct {
	// Value is the selection, or the whole value when WholeValue is true.
	Value string
	// WholeValue reports that Value is the element's whole text rather than
	// the part the user selected.
	WholeValue bool
	// Role is the accessibility role, such as "AXTextArea" or "AXWebArea".
	Role string
	// InToolbar reports that the element sits in a toolbar, as a browser's
	// address bar does: its text is the app's own chrome, not the page.
	InToolbar bool
}

// Target is a focused text element of an app, kept between calls: the
// writing assist reads it, then replaces what it holds.
type Target interface {
	// Text returns what to work on: the selection, or the whole value.
	Text() (Text, error)
	// Role returns the accessibility role of the element.
	Role() string
	// Replace replaces the selection, or the whole value when wholeValue is
	// true. It returns an error when the accessibility API refuses, which is
	// what Electron apps do: paste or type instead.
	Replace(text string, wholeValue bool) error
	// SelectAll selects the element's whole text.
	SelectAll() error
}

// System reaches the desktop parts of macOS.
//
//mygo:native
type System interface {
	// Trusted reports whether the app may use a permission.
	Trusted(p Permission) bool
	// RequestAccess asks for a permission, and reports whether it was granted.
	RequestAccess(p Permission) (bool, error)

	// FocusedApp returns the frontmost application.
	FocusedApp() (App, error)
	// RunningApps returns the applications running with a Dock icon, sorted by
	// name: what the settings page offers to monitor or to exclude.
	RunningApps() ([]App, error)
	// FindApp returns a running application by bundle identifier, which is how
	// the permission guide finds System Settings. It returns ErrNoTarget when
	// the app does not run.
	FindApp(bundleID string) (App, error)
	// WindowBounds returns the frame of an app's frontmost window on screen,
	// which is where the guide points.
	WindowBounds(pid int) (Bounds, error)
	// FocusedTarget returns the focused text element of an app. It returns
	// ErrNoTarget when the app has none, as when nothing is focused.
	FocusedTarget(pid int) (Target, error)

	// CopySelection sends Cmd+C to an app and returns what reached the
	// clipboard. It returns ErrNoCopy when the selection did not copy, which
	// is how a selection that is really none shows.
	CopySelection(pid int) (string, error)

	// TypeText types text into the focused app by simulating keystrokes, which
	// replaces the selection with the first character. Works in every app,
	// Electron ones included.
	TypeText(pid int, text string) error
	// PasteText puts text on the clipboard and sends Cmd+V.
	PasteText(pid int, text string) error
	// SelectAll sends Cmd+A to the focused app.
	SelectAll(pid int) error

	// DocumentURL returns the URL of an app's frontmost window, such as the
	// page a browser shows, or "" when it has none.
	DocumentURL(pid int) string
	// BrowserPages returns the pages open in the tabs of the browsers that
	// are running and tell AppleScript their tabs, such as Safari and Chrome.
	// The first call may ask the user to allow controlling each browser.
	BrowserPages() ([]BrowserPage, error)

	// MouseDown reports whether the left mouse button is held, to tell a
	// selection gesture from a bare click.
	MouseDown() bool
	// ModifiersDown reports whether any of Ctrl, Option, Shift or Command is
	// held, to wait for a shortcut's keys to go up before reading the app.
	ModifiersDown() bool
	// CaptureOverlay reports whether the pointer is over a capture tool's
	// overlay rather than the app in front: the system's screenshot
	// crosshair, an OCR or screenshot app's region picker, or another app's
	// window floating above the others. A drag there draws a region; it does
	// not select text, and the tool is about to write the clipboard.
	CaptureOverlay() bool

	// OCRImage reads the text of an image file with Vision.
	OCRImage(path string) (string, error)
	// ScreenCapture shows the system's region selection and saves it as an
	// image at path. It returns ErrCaptureCanceled when the user cancels.
	ScreenCapture(path string) error
}
