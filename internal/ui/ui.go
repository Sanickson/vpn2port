// Package ui это окна и значок в трее.
package ui

import (
	"image/color"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	fynetooltip "github.com/dweymouth/fyne-tooltip"
	ttwidget "github.com/dweymouth/fyne-tooltip/widget"

	"github.com/Sanickson/vpn2port/internal/app"
	"github.com/Sanickson/vpn2port/internal/update"
)

type UI struct {
	app     fyne.App
	m       *app.Manager
	main    fyne.Window
	list    *fyne.Container
	summary *widget.Label

	editors map[string]*editor // открытые формы по ID ("" это новый)
	logs    map[string]*logWindow

	about fyne.Window
	login *ttwidget.Button // переключатель автозапуска
	tools *fyne.Container  // кнопки над списком
	fresh *ttwidget.Button // значок новой версии

	// Updates проверяет новую версию при открытии окна; nil: не проверять.
	Updates *update.Checker
	seen    map[string]seenState // прежние состояния: для уведомлений

	// Autostart это пункт «Запускать при входе»; nil: пункта нет.
	Autostart *app.Autostart
	autostart bool
	// Hidden: при запуске не показывать окно (только значок).
	Hidden bool

	shown   string // что уже нарисовано, чтобы не перестраивать список и меню зря
	changes chan struct{}
}

func New(a fyne.App, m *app.Manager) *UI {
	u := &UI{app: a, m: m, editors: map[string]*editor{}, logs: map[string]*logWindow{}, seen: map[string]seenState{}, changes: make(chan struct{}, 1)}
	a.Settings().SetTheme(compact{theme.DefaultTheme()})
	a.SetIcon(icon("app", green))
	u.main = a.NewWindow("vpn2port")
	u.list = container.NewVBox()
	add := widget.NewButtonWithIcon("Добавить VPN", theme.ContentAddIcon(), func() { u.edit("") })
	u.summary = widget.NewLabel("")
	u.summary.Importance = widget.LowImportance
	info := ttwidget.NewButtonWithIcon("", theme.InfoIcon(), u.showAbout)
	info.SetToolTip("О программе")
	info.Importance = widget.LowImportance
	// виден, только когда есть чем управлять (Autostart задаётся перед Run)
	u.login = ttwidget.NewButtonWithIcon("", theme.LoginIcon(), u.toggleAutostart)
	u.login.Hide()
	u.fresh = ttwidget.NewButtonWithIcon("", theme.DownloadIcon(), u.openRelease)
	u.fresh.Importance = widget.WarningImportance
	u.fresh.Hide()
	u.tools = container.NewHBox(u.fresh, u.login, info, add)
	top := container.NewBorder(nil, nil, u.summary, u.tools)
	content := container.NewPadded(container.NewBorder(top, nil, nil, nil, container.NewVScroll(u.list)))
	u.main.SetContent(fynetooltip.AddWindowToolTipLayer(content, u.main.Canvas()))
	u.main.Resize(fyne.NewSize(560, 340))
	u.refresh()
	return u
}

// Run показывает окно и значок и работает до выхода; подключения к этому моменту отключены.
func (u *UI) Run() {
	u.main.SetCloseIntercept(u.main.Hide)
	_, tray := u.app.(desktop.App)
	if !tray {
		u.main.SetCloseIntercept(u.app.Quit) // без трея спрятанное окно было бы не вернуть
	}
	if u.Autostart != nil {
		u.showAutostart(u.Autostart.Enabled())
	}
	u.m.OnChange = func() {
		select {
		case u.changes <- struct{}{}:
		default:
		}
	}
	// при смене светлой и тёмной темы карточки надо нарисовать заново
	u.app.Settings().AddListener(func(fyne.Settings) {
		u.shown = ""
		u.refresh()
	})
	// изменения приходят из других горутин и пачками (журнал): перерисовываем не чаще 5 раз в секунду
	go func() {
		for range u.changes {
			fyne.Do(u.refresh)
			time.Sleep(200 * time.Millisecond)
		}
	}()
	u.app.Lifecycle().SetOnStarted(func() {
		showBanners()
		if _, tray := u.app.(desktop.App); tray {
			hideDock()
		}
		u.m.ConnectAuto()
	})
	u.app.Lifecycle().SetOnStopped(u.m.Close)
	u.showUpdate()
	if !u.Hidden || !tray {
		u.main.Show()
		u.checkUpdates()
	}
	// окно могли не закрывать неделями: проверяем и при возвращении к программе
	u.app.Lifecycle().SetOnEnteredForeground(u.checkUpdates)
	u.app.Run()
}

func describe(s app.State) (string, color.NRGBA) {
	switch s.Status {
	case app.Connecting:
		return "подключение…", orange
	case app.Connected:
		return "подключено, адрес " + s.Address, green
	case app.Waiting:
		return "связь потеряна, повторяем: " + s.Error, orange
	case app.Failed:
		return "ошибка: " + s.Error, red
	}
	return "отключено", gray
}

func (u *UI) toggle(id string) {
	if u.m.State(id).Active() {
		go u.m.Disconnect(id) // ждёт прощания с сервером: не в потоке окна
	} else {
		u.m.Disconnect(id) // сбросить прежнюю ошибку
		u.m.Connect(id)
	}
}

func (u *UI) refresh() {
	for id, e := range u.editors {
		e.lock(id != "" && u.m.State(id).Active())
	}
	for id, w := range u.logs {
		w.update(u.m.Log(id))
	}
	u.notify()
	signature := ""
	for _, p := range u.m.Profiles() {
		text, _ := describe(u.m.State(p.ID))
		signature += p.ID + "|" + p.Name + "|" + address(p) + "|" + text + "\n"
	}
	if signature == u.shown && len(u.list.Objects) > 0 {
		return
	}
	u.shown = signature
	start := time.Now()
	u.rebuildList()
	list := time.Since(start)
	u.rebuildTray()
	u.m.Trace("перерисовка: список %v, трей %v", list, time.Since(start)-list)
}

func address(p app.Profile) string {
	s := p.Server
	if p.Socks != 0 {
		s += " · SOCKS5 127.0.0.1:" + itoa(p.Socks)
	}
	return s
}

func (u *UI) rebuildList() {
	u.list.RemoveAll()
	profiles := u.m.Profiles()
	connected := 0
	for _, p := range profiles {
		if u.m.State(p.ID).Status == app.Connected {
			connected++
		}
		u.list.Add(u.card(p))
	}
	if len(profiles) == 0 {
		u.summary.SetText("Пока нет ни одного VPN")
	} else {
		u.summary.SetText("Подключено: " + itoa(connected) + " из " + itoa(len(profiles)))
	}
	u.list.Refresh()
}

// card это строка одного VPN: состояние, название, адреса и кнопки.
func (u *UI) card(p app.Profile) fyne.CanvasObject {
	id := p.ID
	state := u.m.State(id)
	text, c := describe(state)
	th, v := u.app.Settings().Theme(), u.app.Settings().ThemeVariant()

	dot := container.NewGridWrap(fyne.NewSize(10, 10), canvas.NewCircle(c))
	name := widget.NewLabelWithStyle(p.Name, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	where := widget.NewLabel(address(p))
	where.Importance = widget.LowImportance
	where.Truncation = fyne.TextTruncateEllipsis
	lines := []fyne.CanvasObject{name, where}
	status := widget.NewLabel(text)
	if state.Status == app.Failed || state.Status == app.Waiting {
		status.Wrapping = fyne.TextWrapWord
		status.Importance = widget.DangerImportance
		if state.Status == app.Waiting {
			status.Importance = widget.WarningImportance
		}
		lines = append(lines, status)
	} else {
		status.Importance = widget.LowImportance
		if state.Status == app.Connected {
			status.Importance = widget.SuccessImportance
		}
	}

	main := widget.NewButton("Подключить", func() { u.toggle(id) })
	main.Importance = widget.HighImportance
	if state.Active() {
		main.SetText("Отключить")
		main.Importance = widget.MediumImportance
	}
	edit := widget.NewButtonWithIcon("", theme.DocumentCreateIcon(), func() { u.edit(id) })
	if state.Active() {
		edit.SetIcon(theme.VisibilityIcon()) // включённый VPN только смотрят
	}
	journal := widget.NewButtonWithIcon("", theme.DocumentIcon(), func() { u.showLog(id) })
	edit.Importance, journal.Importance = widget.LowImportance, widget.LowImportance
	// одинаковая ширина главной кнопки во всех строках
	wide := container.NewGridWrap(fyne.NewSize(110, main.MinSize().Height), main)
	buttons := container.NewCenter(container.NewHBox(wide, edit, journal))

	info := container.New(layout.NewCustomPaddedVBoxLayout(-8), lines...)
	if len(lines) == 2 { // короткое состояние стоит рядом с названием
		info = container.New(layout.NewCustomPaddedVBoxLayout(-8),
			container.New(layout.NewCustomPaddedHBoxLayout(0), name, status), where)
	}
	row := container.NewBorder(nil, nil, container.NewCenter(dot), buttons, info)

	back := canvas.NewRectangle(th.Color(theme.ColorNameOverlayBackground, v))
	back.CornerRadius = 10
	return container.NewStack(back, container.New(layout.NewCustomPaddedLayout(4, 4, 12, 8), row))
}

// Show выносит главное окно вперёд.
func (u *UI) Show() {
	u.main.Show()
	activate()
	u.main.RequestFocus()
	u.checkUpdates()
}

func (u *UI) toggleAutostart() {
	if err := u.Autostart.Set(!u.autostart); err != nil {
		u.Show()
		dialog.ShowError(err, u.main)
	}
	u.showAutostart(u.Autostart.Enabled())
}

// showAutostart рисует переключатель автозапуска: включённый выделен цветом.
func (u *UI) showAutostart(on bool) {
	u.autostart = on
	u.login.Importance = widget.LowImportance
	hint := "Запуск при входе в систему: выключен"
	if on {
		u.login.Importance = widget.HighImportance
		hint = "Запуск при входе в систему: включён"
	}
	u.login.SetToolTip(hint)
	u.login.Show()
	u.login.Refresh()
	// кнопка появилась после раскладки: пересчитать строку и отдать ей место
	u.tools.Refresh()
	u.main.Content().Refresh()
}

func (u *UI) rebuildTray() {
	desk, ok := u.app.(desktop.App)
	if !ok {
		return
	}
	var items []*fyne.MenuItem
	overall := gray
	for _, p := range u.m.Profiles() {
		id := p.ID
		state := u.m.State(id)
		item := fyne.NewMenuItem(p.Name, func() { u.toggle(id) })
		item.Checked = state.Active()
		switch state.Status {
		case app.Connected:
			if overall == gray {
				overall = green
			}
		case app.Connecting, app.Waiting:
			item.Label += " …"
			overall = orange
		case app.Failed:
			item.Label += " (ошибка)"
		}
		items = append(items, item)
	}
	items = append(items, fyne.NewMenuItemSeparator(),
		fyne.NewMenuItem("Открыть vpn2port", u.Show))
	quit := fyne.NewMenuItem("Выход", u.app.Quit)
	quit.IsQuit = true
	items = append(items, quit)
	desk.SetSystemTrayMenu(fyne.NewMenu("vpn2port", items...))
	desk.SetSystemTrayIcon(icon("tray", overall))
}
