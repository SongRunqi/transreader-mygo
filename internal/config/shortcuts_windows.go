//go:build windows

package config

// ShortcutMods are the modifiers the default shortcuts use: the Windows key's
// combinations belong to the system, and Ctrl+Alt alone is AltGr on many
// keyboards, which types characters such as € and @.
const ShortcutMods = "ctrl+shift+alt"

// OldShortcutMods are the modifiers earlier versions' defaults used.
const OldShortcutMods = "ctrl+alt"
