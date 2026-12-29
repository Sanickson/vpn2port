package ui

import (
	"context"
	"net/url"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
)

// checkUpdates спрашивает о новой версии, если с прошлой проверки прошло больше суток.
func (u *UI) checkUpdates() {
	if u.Updates == nil || !u.Updates.Stale(time.Now()) {
		return
	}
	go func() {
		err := u.Updates.Check(context.Background())
		if err != nil {
			u.m.Trace("проверка обновлений: %v", err)
		}
		fyne.Do(u.showUpdate)
	}()
}

// showUpdate показывает или прячет значок новой версии.
func (u *UI) showUpdate() {
	if u.Updates == nil {
		return
	}
	if v, _, ok := u.Updates.Available(); ok {
		u.fresh.SetText(v)
		u.fresh.SetToolTip("Вышла версия " + v + ": открыть страницу загрузки")
		u.fresh.Show()
	} else {
		u.fresh.Hide()
	}
	u.tools.Refresh()
	u.main.Content().Refresh()
}

func (u *UI) openRelease() {
	if _, page, ok := u.Updates.Available(); ok {
		if link, err := url.Parse(page); err == nil {
			_ = u.app.OpenURL(link)
		}
	}
}

// updateBox это строка о версии и кнопка проверки в «О программе».
func (u *UI) updateBox() fyne.CanvasObject {
	if u.Updates == nil {
		return container.NewVBox()
	}
	status := widget.NewLabel("")
	status.Alignment = fyne.TextAlignCenter
	open := widget.NewButton("Открыть страницу загрузки", u.openRelease)
	open.Importance = widget.WarningImportance
	show := func(failed bool) {
		open.Hide()
		switch v, _, ok := u.Updates.Available(); {
		case failed:
			status.SetText("Не удалось проверить")
		case ok:
			status.SetText("Вышла версия " + v)
			open.Show()
		case u.Updates.Latest() == "":
			status.SetText("О новых версиях ещё не спрашивали")
		default:
			status.SetText("Последний выпуск: " + u.Updates.Latest())
		}
	}
	var check *widget.Button
	check = widget.NewButton("Проверить обновления", func() {
		check.Disable()
		status.SetText("Проверяем…")
		go func() {
			err := u.Updates.Check(context.Background())
			fyne.Do(func() {
				check.Enable()
				show(err != nil)
				u.showUpdate()
			})
		}()
	})
	show(false)
	return container.NewVBox(status, container.NewCenter(container.NewHBox(open, check)))
}
