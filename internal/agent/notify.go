package agent

import "github.com/Sanickson/vpn2port/internal/app"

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

func (a *Agent) notify() {
	for _, p := range a.m.Profiles() {
		s := a.m.State(p.ID)
		seen := a.seen[p.ID]
		text, broken := lostNotice(seen.status, s.Status, seen.broken)
		a.seen[p.ID] = seenState{s.Status, broken}
		if text != "" {
			a.m.Trace("уведомление: %s", text)
			send("vpn2port: "+p.Name, text)
		}
	}
}

type seenState struct {
	status app.Status
	broken bool
}
