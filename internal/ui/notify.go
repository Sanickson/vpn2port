package ui

import (
	"fyne.io/fyne/v2"

	"github.com/Sanickson/vpn2port/internal/app"
)

// lostNotice решает, о чём сообщить уведомлением при смене состояния; пусто: ни о чём. broken
// помнит, что о потере уже сказано. Отключение по просьбе пользователя не уведомление.
func lostNotice(was, now app.Status, broken bool) (text string, stillBroken bool) {
	switch {
	case now == app.Failed && was != app.Failed:
		return "отключён из-за ошибки", false
	case was == app.Connected && now == app.Waiting:
		return "связь потеряна, восстанавливаем", true
	case now == app.Connected && broken:
		return "связь восстановлена", false
	case now == app.Off:
		return "", false
	}
	return "", broken
}

func (u *UI) notify() {
	for _, p := range u.m.Profiles() {
		s := u.m.State(p.ID)
		seen := u.seen[p.ID]
		text, broken := lostNotice(seen.status, s.Status, seen.broken)
		u.seen[p.ID] = seenState{s.Status, broken}
		if text != "" {
			u.m.Trace("уведомление: %s", text)
			u.app.SendNotification(fyne.NewNotification("vpn2port: "+p.Name, text))
		}
	}
}

type seenState struct {
	status app.Status
	broken bool
}
