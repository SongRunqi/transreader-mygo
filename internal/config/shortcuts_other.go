//go:build !windows

package config

// ShortcutMods are the modifiers the default shortcuts use. Option+Command
// alone clashes with the system and with Finder and Safari (⌥⌘W closes every
// window, ⌥⌘V moves a file, ⌥⌘M minimizes all), so Control joins them.
const ShortcutMods = "ctrl+option+cmd"

// OldShortcutMods are the modifiers earlier versions' defaults used.
const OldShortcutMods = "option+cmd"
