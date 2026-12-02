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
