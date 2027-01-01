package ui

import (
	"fmt"
	"net"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	ttwidget "github.com/dweymouth/fyne-tooltip/widget"

	"github.com/Sanickson/vpn2port/internal/app"
	"github.com/Sanickson/vpn2port/internal/icon"
	"github.com/Sanickson/vpn2port/internal/proxy"
)

// linkText это надпись, по которой можно щёлкнуть.
type linkText struct {
	ttwidget.Label
	tap func(at fyne.Position)
}

func (l *linkText) Tapped(e *fyne.PointEvent) {
	l.MouseOut() // подсказка, ждущая своей задержки, не должна всплыть поверх меню
	l.tap(e.AbsolutePosition)
}
func (l *linkText) Cursor() desktop.Cursor { return desktop.PointerCursor }

// addresses это надпись, открывающая меню адресов этого VPN.
func (u *UI) addresses(text string, p app.Profile, s app.State, importance widget.Importance) *linkText {
	l := &linkText{}
	l.ExtendBaseWidget(l)
	l.SetText(text)
	l.Importance = importance
	l.SetToolTip("Адреса и порты: посмотреть и скопировать")
	l.tap = func(at fyne.Position) {
		widget.ShowPopUpMenuAtPosition(u.addressMenu(p, s), u.main.Canvas(), at)
	}
	return l
}

// addressMenu перечисляет, куда подключаться: выбор пункта копирует адрес на этом компьютере (или
// полученный в VPN).
func (u *UI) addressMenu(p app.Profile, s app.State) *fyne.Menu {
	var items []*fyne.MenuItem
	add := func(label, value string) {
		items = append(items, fyne.NewMenuItem(label, func() { u.app.Clipboard().SetContent(value) }))
	}
	if p.Socks != 0 {
		local := "127.0.0.1:" + itoa(p.Socks)
		add("SOCKS5   "+local, local)
	}
	for _, f := range p.Forwards {
		if port, host, remote, err := proxy.ParseForward(f); err == nil {
			add("127.0.0.1:"+port+" → "+net.JoinHostPort(host, itoa(int(remote))), "127.0.0.1:"+port)
		}
	}
	if s.Address != "" {
		add("Адрес в VPN   "+s.Address, s.Address)
	}
	title := fyne.NewMenuItem("Скопировать:", nil)
	title.Disabled = true
	return fyne.NewMenu("", append([]*fyne.MenuItem{title}, items...)...)
}

func low(text string, importance widget.Importance) *widget.Label {
	l := widget.NewLabel(text)
	l.Importance = importance
	return l
}

// route это вторая строка: сервер → порт SOCKS5 и что сейчас с подключением.
func (u *UI) route(p app.Profile, s app.State) fyne.CanvasObject {
	parts := []fyne.CanvasObject{}
	switch {
	case p.Socks != 0:
		parts = append(parts, low(shorten(p.Server, 40)+" →", widget.LowImportance),
			u.addresses(itoa(p.Socks), p, s, widget.LowImportance))
	case len(p.Forwards) > 0:
		parts = append(parts, low(shorten(p.Server, 40)+" →", widget.LowImportance),
			u.addresses("порты", p, s, widget.LowImportance))
	default:
		parts = append(parts, low(shorten(p.Server, 40), widget.LowImportance))
	}
	if !s.LeavingAt.IsZero() { // никому не нужен: вместо адреса обратный отсчёт
		l := low(leaving(s.LeavingAt), widget.WarningImportance)
		u.countdowns = append(u.countdowns, countdown{l, s.LeavingAt})
		if s.Status == app.Connected {
			parts = append(parts, linked()) // VPN ещё работает
		}
		parts = append(parts, l)
		return container.New(layout.NewCustomPaddedHBoxLayout(-8), parts...)
	}
	switch s.Status {
	case app.Connected:
		parts = append(parts, linked(), u.addresses(s.Address, p, s, widget.SuccessImportance))
	case app.Connecting:
		// после обрыва прежняя ошибка ещё видна: это повтор
		text := "подключается"
		if s.Error != "" {
			text = "переподключается"
		}
		parts = append(parts, low(text, widget.WarningImportance))
	case app.Waiting:
		parts = append(parts, low("переподключается", widget.WarningImportance))
	case app.Failed:
		parts = append(parts, low("ошибка", widget.DangerImportance))
	}
	return container.New(layout.NewCustomPaddedHBoxLayout(-8), parts...)
}

// exchange это две встречные стрелки; в шрифте окна такой знак стоит не по центру строки.
var exchange = fyne.NewStaticResource("exchange.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24"><path d="M16 3l5 5-5 5v-3.5H4v-3h12V3zM8 11v3.5h12v3H8V21l-5-5z"/></svg>`))

// linked это значок «связь есть» по центру строки.
func linked() fyne.CanvasObject {
	icon := widget.NewIcon(theme.NewSuccessThemedResource(exchange))
	return container.NewCenter(container.NewGridWrap(fyne.NewSize(30, 14), icon))
}

// markButton это значок слева, по которому можно щёлкнуть.
type markButton struct{ ttwidget.Button }

func (b *markButton) Cursor() desktop.Cursor { return desktop.PointerCursor }

// countdown это надпись с остатком времени: раз в секунду меняется только она, не вся карточка.
type countdown struct {
	label *widget.Label
	at    time.Time
}

func leaving(at time.Time) string {
	left := max(0, int(time.Until(at).Round(time.Second)/time.Second))
	return "отключение через " + itoa(left) + " с"
}

func (u *UI) tick() {
	for _, c := range u.countdowns {
		c.label.SetText(leaving(c.at))
	}
}

// holder это значок слева. Щелчок работает, только когда VPN держит программа: показывает, кто им
// пользуется, и меняет участие пользователя; включают и выключают кнопки справа.
func (u *UI) holder(id string, s app.State) fyne.CanvasObject {
	_, c := describe(s)
	shape := icon.Dot
	if s.Active() && !s.User && len(s.Programs) > 0 {
		shape = icon.Arrows
	}
	image := fyne.NewStaticResource(fmt.Sprintf("mark-%d-%02x%02x%02x.png", shape, c.R, c.G, c.B), icon.Mark(shape, c))
	cell := fyne.NewSize(24, 28)
	if !s.Active() || len(s.Programs) == 0 {
		return container.NewGridWrap(cell, container.NewCenter(container.NewGridWrap(fyne.NewSize(16, 16), widget.NewIcon(image))))
	}
	b := &markButton{}
	b.ExtendBaseWidget(b)
	b.SetIcon(image)
	b.Importance = widget.LowImportance
	b.SetToolTip("Пользуются: " + strings.Join(s.Programs, ", "))
	b.OnTapped = func() {
		b.MouseOut()
		at := u.app.Driver().AbsolutePositionForObject(b).AddXY(0, b.Size().Height)
		widget.ShowPopUpMenuAtPosition(u.holderMenu(id, s), u.main.Canvas(), at)
	}
	return container.NewGridWrap(cell, b)
}

// holderMenu это кто пользуется VPN и что сделать со своим участием.
func (u *UI) holderMenu(id string, s app.State) *fyne.Menu {
	title := fyne.NewMenuItem("Пользуются программы:", nil)
	title.Disabled = true
	items := []*fyne.MenuItem{title}
	for _, name := range s.Programs {
		item := fyne.NewMenuItem(name, func() {}) // не выключенный: название должно читаться
		item.Icon = theme.GridIcon()
		items = append(items, item)
	}
	own := fyne.NewMenuItem("Оставить включённым и для меня", func() { u.m.Connect(id) })
	if s.User {
		own = fyne.NewMenuItem("Мне больше не нужен", func() { u.m.Unpin(id) })
	}
	return fyne.NewMenu("", append(items, fyne.NewMenuItemSeparator(), own)...)
}

// card это строка одного VPN: состояние, название, адреса и кнопки.
func (u *UI) card(p app.Profile) fyne.CanvasObject {
	id := p.ID
	state := u.m.State(id)
	th, v := u.app.Settings().Theme(), u.app.Settings().ThemeVariant()

	name := widget.NewLabelWithStyle(p.Name, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	name.Truncation = fyne.TextTruncateEllipsis
	lines := []fyne.CanvasObject{name, u.route(p, state)}
	if state.Error != "" && (state.Status == app.Failed || state.Status == app.Waiting) {
		text := low(state.Error, widget.DangerImportance)
		if state.Status == app.Waiting {
			text.Importance = widget.WarningImportance
		}
		text.Wrapping = fyne.TextWrapWord
		lines = append(lines, text)
	}
	info := fyne.CanvasObject(container.New(layout.NewCustomPaddedVBoxLayout(-8), lines...))
	var main *ttwidget.Button
	// обе кнопки серые, зелёная только стрелка: на тёмном фоне яркая заливка кажется крупнее
	main = ttwidget.NewButtonWithIcon("", theme.NewSuccessThemedResource(theme.MediaPlayIcon()), func() {
		main.MouseOut() // то же: подсказке не место поверх вопроса об отключении
		u.toggle(id)
	})
	main.SetToolTip("Подключить")
	if state.Active() {
		main.SetIcon(theme.MediaStopIcon())
		main.SetToolTip("Отключить")
	}
	edit := widget.NewButtonWithIcon("", theme.DocumentCreateIcon(), func() { u.edit(id) })
	if state.Active() {
		edit.SetIcon(theme.VisibilityIcon()) // включённый VPN только смотрят
	}
	journal := widget.NewButtonWithIcon("", theme.DocumentIcon(), func() { u.showLog(id) })
	edit.Importance, journal.Importance = widget.LowImportance, widget.LowImportance
	buttons := container.NewCenter(container.NewHBox(main, edit, journal))

	// у надписей свои поля: убираем часть, чтобы текст не отходил далеко от значка
	text := container.New(layout.NewCustomPaddedLayout(0, 0, -6, 0), info)
	row := container.NewBorder(nil, nil, container.NewCenter(u.holder(id, state)), buttons, text)
	back := canvas.NewRectangle(th.Color(theme.ColorNameOverlayBackground, v))
	back.CornerRadius = 10
	return container.NewStack(back, container.New(layout.NewCustomPaddedLayout(4, 4, 2, 8), row))
}
