// Package ui это окна программы. Они живут в отдельном процессе; подключения, трей и уведомления
// в фоне (internal/agent).
package ui

import (
	"fmt"
	"image/color"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	fynetooltip "github.com/dweymouth/fyne-tooltip"
	ttwidget "github.com/dweymouth/fyne-tooltip/widget"

	"github.com/Sanickson/vpn2port/internal/app"
	"github.com/Sanickson/vpn2port/internal/icon"
	"github.com/Sanickson/vpn2port/internal/update"
)

// Backend это то, что окнам нужно от фона (в тестах сам app.Manager).
type Backend interface {
	Profiles() []app.Profile
	State(id string) app.State
	Log(id string) string
	FreeSocksPort() int
	HasSecrets(id string) bool
	Save(p app.Profile, password, psk string) (string, error)
	Delete(id string) error
	Connect(id string)
	Disconnect(id string)
	Unpin(id string)
	Trace(format string, args ...any)
}

type UI struct {
	app     fyne.App
	m       Backend
	main    fyne.Window
	list    *fyne.Container
	summary *widget.Label

	editors map[string]*editor // открытые формы по ID ("" это новый)
	logs    map[string]*logWindow

	about fyne.Window
	login *ttwidget.Button // переключатель автозапуска
	tools *fyne.Container  // кнопки над списком

	allowed *ttwidget.Button       // программы с доступом
	asks    map[string]fyne.Window // открытые запросы доступа по ID
	access  fyne.Window            // список программ
	listed  string                 // что в нём нарисовано
	opened  string                 // раскрытая программа в нём; пусто: как решит окно, "-": ни одна
	fresh   *ttwidget.Button       // значок новой версии

	// Updates проверяет новую версию при открытии окна; nil: не проверять.
	Updates *update.Checker

	// Autostart это пункт «Запускать при входе»; nil: пункта нет.
	Autostart *app.Autostart
	autostart bool
	hidden    bool // главное окно закрыто, пока открыты другие

	shown string // что уже нарисовано, чтобы не перестраивать список и меню зря

	countdowns []countdown // идущие обратные отсчёты в карточках
	changes    chan struct{}
}

func New(a fyne.App, m Backend) *UI {
	u := &UI{app: a, m: m, editors: map[string]*editor{}, asks: map[string]fyne.Window{}, logs: map[string]*logWindow{}, changes: make(chan struct{}, 1)}
	a.Settings().SetTheme(compact{theme.DefaultTheme()})
	a.SetIcon(resource("app", icon.Green))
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
	u.allowed = ttwidget.NewButtonWithIcon("", theme.GridIcon(), u.showPrograms)
	u.allowed.SetToolTip("Программы с доступом к VPN")
	u.allowed.Importance = widget.LowImportance
	u.allowed.Hide()
	u.tools = container.NewHBox(u.fresh, u.login, u.allowed, info, add)
	top := container.NewBorder(nil, nil, u.summary, u.tools)
	content := container.NewPadded(container.NewBorder(top, nil, nil, nil, container.NewVScroll(u.list)))
	u.main.SetContent(fynetooltip.AddWindowToolTipLayer(content, u.main.Canvas()))
	u.main.Resize(fyne.NewSize(560, 340))
	u.refresh()
	return u
}

// Changed сообщает, что список или состояния изменились; из любой горутины.
func (u *UI) Changed() {
	select {
	case u.changes <- struct{}{}:
	default:
	}
}

// Quit завершает процесс окна; из любой горутины.
func (u *UI) Quit() { fyne.Do(u.app.Quit) }

// Run показывает окно и работает, пока открыто хоть одно из окон; shown вызывается после показа.
func (u *UI) Run(shown func()) {
	u.main.SetCloseIntercept(u.closeMain)
	if u.Autostart != nil {
		u.showAutostart(u.Autostart.Enabled())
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
	go func() {
		for range time.Tick(time.Second) {
			fyne.Do(u.tick)
		}
	}()
	u.app.Lifecycle().SetOnStarted(func() {
		u.raise()
		shown()
	})
	u.showUpdate()
	// окно открыто ради запроса доступа: показываем только его, после решения процесс выходит
	if len(u.asks) > 0 {
		u.hidden = true
	} else {
		u.main.Show()
	}
	u.checkUpdates()
	// окно могли не закрывать неделями: проверяем и при возвращении к программе
	u.app.Lifecycle().SetOnEnteredForeground(u.checkUpdates)
	u.app.Run()
}

// others сообщает, открыты ли окна, кроме главного.
func (u *UI) others() bool {
	return len(u.editors) > 0 || len(u.logs) > 0 || len(u.asks) > 0 || u.access != nil || u.about != nil
}

func (u *UI) closeMain() {
	if u.others() {
		u.hidden = true
		u.main.Hide()
		return
	}
	u.app.Quit()
}

// closed вызывается после закрытия второстепенного окна.
func (u *UI) closed() {
	if u.hidden && !u.others() {
		u.app.Quit()
	}
}

func describe(s app.State) (string, color.NRGBA) {
	switch s.Status {
	case app.Connecting:
		return "подключение…", icon.Orange
	case app.Connected:
		return "подключено, адрес " + s.Address, icon.Green
	case app.Waiting:
		return "связь потеряна, повторяем: " + s.Error, icon.Orange
	case app.Failed:
		return "ошибка: " + s.Error, icon.Red
	}
	return "отключено", icon.Gray
}

// toggle это кнопка «Подключить/Отключить»: отключает полностью, но сначала спрашивает, если VPN
// пользуются программы.
func (u *UI) toggle(id string) {
	s := u.m.State(id)
	if !s.Active() {
		u.m.Connect(id)
		return
	}
	off := func() { go u.m.Disconnect(id) } // ждёт прощания с сервером: не в потоке окна
	if len(s.Programs) == 0 {
		off()
		return
	}
	confirm("Отключить VPN?", "Им пользуются: "+strings.Join(s.Programs, ", "), "Отключить", u.main, off)
}

func (u *UI) refresh() {
	for id, e := range u.editors {
		e.lock(id != "" && u.m.State(id).Active())
	}
	for id, w := range u.logs {
		w.update(u.m.Log(id))
	}
	u.refreshAccess()
	signature := ""
	for _, p := range u.m.Profiles() {
		s := u.m.State(p.ID)
		s.Since = time.Time{}
		signature += fmt.Sprintln(p.ID, p.Name, p.Server, p.Socks, s)
	}
	if signature == u.shown && len(u.list.Objects) > 0 {
		return
	}
	u.shown = signature
	start := time.Now()
	u.rebuildList()
	u.m.Trace("перерисовка окна: %v", time.Since(start))
}

func (u *UI) rebuildList() {
	u.list.RemoveAll()
	u.countdowns = nil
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

// raise выносит программу вперёд; запрос доступа, если он есть, остаётся поверх главного окна.
func (u *UI) raise() {
	activate()
	if len(u.asks) == 0 {
		u.main.RequestFocus()
		return
	}
	for _, w := range u.asks {
		w.Show()
		w.RequestFocus()
	}
}

// Show выносит главное окно вперёд.
func (u *UI) Show() {
	u.hidden = false
	u.main.Show()
	u.raise()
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

// Front выносит окно вперёд по просьбе фона; из любой горутины.
func (u *UI) Front() { fyne.Do(u.Show) }
