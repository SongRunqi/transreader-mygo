package main

import "github.com/egoist/mygo"

// notify shows a system notification when the settings allow it.
func (a *app) notify(kind, title, body string) {
	if !a.cfg.NotificationsEnabled {
		return
	}
	enabled := map[string]bool{
		"error": a.cfg.NotifyOnError,
		"done":  a.cfg.NotifyOnTranslationDone,
	}[kind]
	if !enabled || body == "" {
		return
	}
	mygo.NewNotification(mygo.NotificationOptions{
		Title: title,
		Body:  truncate(body, 120),
	}).Show()
}

// announce tells the reader what a shortcut or a menu item just did: in the
// main window's status line, and in a notification when that window is not
// showing, so that a global shortcut never changes something silently.
func (a *app) announce(msg string) {
	a.setStatus(msg)
	if a.win == nil || (a.win.IsVisible() && !a.win.IsMinimized()) {
		return
	}
	mygo.NewNotification(mygo.NotificationOptions{
		Title: "TransReader",
		Body:  truncate(msg, 120),
	}).Show()
}
