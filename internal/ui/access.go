package ui

import (
	"slices"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/Sanickson/vpn2port/internal/access"
)

// AccessBackend это доступ других программ; у фона он есть, у app.Manager в тестах нет.
type AccessBackend interface {
	Programs() []access.Program
	Requests() []access.Request
	Decide(request string, allow bool, vpns []string) error
	Imports() []access.Import
	DecideImport(request string, refs []string) error
	SetAllowed(program string, vpns []string) error
	Revoke(program string) error
}

// refreshAccess открывает окна новых запросов, закрывает устаревшие и обновляет список программ.
func (u *UI) refreshAccess() {
	b, ok := u.m.(AccessBackend)
	if !ok {
		return
	}
	requests, imports := b.Requests(), b.Imports()
	for id, w := range u.asks {
		if !slices.ContainsFunc(requests, func(r access.Request) bool { return r.ID == id }) &&
			!slices.ContainsFunc(imports, func(r access.Import) bool { return r.ID == id }) {
			delete(u.asks, id)
			w.SetOnClosed(nil)
			w.Close()
			u.closed()
		}
	}
	for _, r := range requests {
		if u.asks[r.ID] == nil {
			u.ask(b, r)
		}
	}
	for _, r := range imports {
		if u.asks[r.ID] == nil {
			u.offer(b, r)
		}
	}
	programs := b.Programs()
	if len(programs) > 0 {
		u.allowed.Show()
	} else {
		u.allowed.Hide()
	}
	u.allowed.Refresh()
	u.tools.Refresh()
	if u.access != nil {
		u.fillPrograms(b)
	}
}

// chipWidth это ширина плашки VPN: в окне запроса их помещается две в ряд.
const chipWidth = 190

// chips это плашки: щелчок выбирает и снимает; selected возвращает ID выбранных.
func chips(ids, names []string, on func(string) bool, changed func()) (box *fyne.Container, selected func() []string) {
	box = container.NewGridWrap(fyne.NewSize(chipWidth, 34))
	chosen := make([]bool, len(ids))
	for i, id := range ids {
		chosen[i] = on(id)
		chip := widget.NewButton(shorten(names[i], 20), nil)
		paint := func() {
			if chosen[i] {
				chip.Importance = widget.HighImportance
				chip.SetIcon(theme.ConfirmIcon())
			} else {
				chip.Importance = widget.MediumImportance
				chip.SetIcon(nil)
			}
			chip.Refresh()
		}
		chip.OnTapped = func() {
			chosen[i] = !chosen[i]
			paint()
			changed()
		}
		paint()
		box.Add(chip)
	}
	return box, func() (list []string) {
		for i, id := range ids {
			if chosen[i] {
				list = append(list, id)
			}
		}
		return list
	}
}

// vpnChips это плашки всех VPN.
func (u *UI) vpnChips(on func(string) bool, changed func()) (*fyne.Container, func() []string) {
	var ids, names []string
	for _, p := range u.m.Profiles() {
		ids, names = append(ids, p.ID), append(names, p.Name)
	}
	return chips(ids, names, on, changed)
}

// programChips это плашки программ с доступом, ни одна не выбрана.
func (u *UI) programChips(programs []access.Program) (*fyne.Container, func() []string) {
	var ids, names []string
	for _, p := range programs {
		ids, names = append(ids, p.ID), append(names, p.Name)
	}
	return chips(ids, names, func(string) bool { return false }, func() {})
}

// shorten обрезает длинное название, чтобы оно не вылезло за плашку.
func shorten(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

func (u *UI) ask(b AccessBackend, r access.Request) {
	w := u.app.NewWindow("Запрос доступа")
	u.asks[r.ID] = w
	decide := func(allow bool, vpns []string) {
		go func() {
			err := b.Decide(r.ID, allow, vpns)
			if err != nil {
				u.m.Trace("решение о доступе: %v", err)
			}
		}()
	}
	// закрыть окно значит отказать
	w.SetOnClosed(func() {
		delete(u.asks, r.ID)
		decide(false, nil)
		u.closed()
	})
	title := widget.NewLabelWithStyle("Программа «"+r.Name+"» просит доступ к VPN", fyne.TextAlignCenter, fyne.TextStyle{Bold: true})
	title.Wrapping = fyne.TextWrapWord
	code := widget.NewLabelWithStyle(r.Code, fyne.TextAlignCenter, fyne.TextStyle{Bold: true, Monospace: true})
	code.SizeName = "headingText"
	hint := widget.NewLabel("Разрешайте, только если запрос начали вы и программа показывает тот же код. " +
		"Пароли и настройки она не получит.")
	hint.Wrapping = fyne.TextWrapWord
	var allow *widget.Button
	box, selected := u.vpnChips(func(string) bool { return false }, func() {})
	allow = widget.NewButton("Разрешить", func() {
		decide(true, selected())
		allow.Disable()
	})
	allow.Importance = widget.HighImportance
	deny := widget.NewButton("Отклонить", w.Close)
	w.SetContent(container.NewPadded(container.NewBorder(
		container.NewVBox(title, code, hint, widget.NewLabel("Какие VPN ей доступны (можно выбрать и позже):")),
		container.NewCenter(container.NewHBox(allow, deny)), nil, nil, container.NewVScroll(box))))
	w.Resize(fyne.NewSize(420, 420)) // пять рядов плашек
	w.Show()
	activate()
	w.RequestFocus()
}

// offer это окно переноса: программа предлагает добавить свои VPN.
func (u *UI) offer(b AccessBackend, r access.Import) {
	w := u.app.NewWindow("Добавить VPN")
	u.asks[r.ID] = w
	decide := func(refs []string) {
		go func() {
			if err := b.DecideImport(r.ID, refs); err != nil {
				u.m.Trace("перенос VPN: %v", err)
				fyne.Do(func() { dialog.ShowError(err, u.main); u.main.Show() })
			}
		}()
	}
	// закрыть окно значит отказать
	w.SetOnClosed(func() {
		delete(u.asks, r.ID)
		decide(nil)
		u.closed()
	})
	title := widget.NewLabelWithStyle("Программа «"+r.Program+"» предлагает добавить VPN", fyne.TextAlignCenter, fyne.TextStyle{Bold: true})
	title.Wrapping = fyne.TextWrapWord
	hint := widget.NewLabel("Выбранные сохранятся в vpn2port с паролями и будут ей доступны. " +
		"Уже имеющиеся не меняются.")
	hint.Wrapping = fyne.TextWrapWord
	var add *widget.Button
	var picks []func() []string
	selected := func() (refs []string) {
		for _, pick := range picks {
			refs = append(refs, pick()...)
		}
		return refs
	}
	rows := container.NewVBox()
	for _, item := range r.Items {
		box, pick := chips([]string{item.Ref}, []string{item.Name}, func(string) bool { return true }, func() {
			if len(selected()) > 0 {
				add.Enable()
			} else {
				add.Disable()
			}
		})
		picks = append(picks, pick)
		text := shorten(item.Server, 34) + " · " + shorten(item.User, 20)
		if item.Exists {
			text += "\nуже есть, только доступ"
		}
		where := widget.NewLabel(text)
		where.Importance = widget.LowImportance
		rows.Add(container.NewBorder(nil, nil, container.NewCenter(box), nil, where))
	}
	add = widget.NewButton("Добавить", func() {
		decide(selected())
		add.Disable()
	})
	add.Importance = widget.HighImportance
	deny := widget.NewButton("Отклонить", w.Close)
	w.SetContent(container.NewPadded(container.NewBorder(container.NewVBox(title, hint),
		container.NewCenter(container.NewHBox(add, deny)), nil, nil, container.NewVScroll(rows))))
	w.Resize(fyne.NewSize(520, 420))
	w.Show()
	activate()
	w.RequestFocus()
}

func (u *UI) showPrograms() {
	b, ok := u.m.(AccessBackend)
	if !ok {
		return
	}
	if u.access != nil {
		u.access.Show()
		u.access.RequestFocus()
		return
	}
	w := u.app.NewWindow("Программы с доступом")
	u.access, u.listed, u.opened = w, "-", ""
	w.SetOnClosed(func() {
		u.access = nil
		u.closed()
	})
	w.Resize(fyne.NewSize(420, 320))
	u.fillPrograms(b)
	w.Show()
}

func (u *UI) fillPrograms(b AccessBackend) {
	programs := b.Programs()
	var signature strings.Builder
	for _, p := range programs {
		signature.WriteString(p.ID + p.Name + strings.Join(p.VPNs, ",") + ";")
	}
	signature.WriteString(u.opened + ";")
	for _, p := range u.m.Profiles() {
		signature.WriteString(p.ID + p.Name + ";")
	}
	if signature.String() == u.listed {
		return
	}
	u.listed = signature.String()
	list := container.NewVBox()
	for _, p := range programs {
		// раскрыта одна программа; единственная раскрыта сразу
		open := u.opened == p.ID || (u.opened == "" && len(programs) == 1)
		list.Add(u.programCard(b, p, open))
	}
	if len(programs) == 0 {
		list.Add(widget.NewLabel("Ни одной программе доступ не выдан."))
	}
	u.access.SetContent(container.NewPadded(container.NewVScroll(list)))
}

// tapArea это часть окна, по которой можно щёлкнуть.
type tapArea struct {
	widget.BaseWidget
	content fyne.CanvasObject
	tap     func()
}

func newTapArea(content fyne.CanvasObject, tap func()) *tapArea {
	a := &tapArea{content: content, tap: tap}
	a.ExtendBaseWidget(a)
	return a
}

func (a *tapArea) CreateRenderer() fyne.WidgetRenderer { return widget.NewSimpleRenderer(a.content) }
func (a *tapArea) Tapped(*fyne.PointEvent)             { a.tap() }
func (a *tapArea) Cursor() desktop.Cursor              { return desktop.PointerCursor }

// programCard это карточка программы: название, сколько VPN ей доступно, и отзыв доступа; список
// VPN виден только в раскрытой.
func (u *UI) programCard(b AccessBackend, p access.Program, open bool) fyne.CanvasObject {
	var box *fyne.Container
	var selected func() []string
	box, selected = u.vpnChips(p.Allowed, func() {
		vpns := selected()
		go func() {
			if err := b.SetAllowed(p.ID, vpns); err != nil {
				u.m.Trace("права программы: %v", err)
			}
		}()
	})
	allowed := 0
	for _, v := range u.m.Profiles() {
		if p.Allowed(v.ID) {
			allowed++
		}
	}
	count := "VPN: " + itoa(allowed) + " из " + itoa(len(box.Objects))

	name := widget.NewLabelWithStyle(p.Name, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	name.SizeName = theme.SizeNameSubHeadingText
	name.Truncation = fyne.TextTruncateEllipsis
	arrow := theme.MenuExpandIcon()
	if open {
		arrow = theme.MenuDropDownIcon()
	}
	title := newTapArea(container.NewBorder(nil, nil, widget.NewIcon(arrow), container.NewCenter(low(count, widget.LowImportance)), name), func() {
		u.opened = p.ID
		if open {
			u.opened = "-"
		}
		u.fillPrograms(b)
	})
	revoke := widget.NewButton("Отозвать доступ", func() {
		confirm("Отозвать доступ?", "«"+p.Name+"» больше не сможет пользоваться VPN.", "Отозвать", u.access, func() {
			go func() {
				if err := b.Revoke(p.ID); err != nil {
					u.m.Trace("отзыв доступа: %v", err)
				}
			}()
		})
	})
	// отзыв стоит в строке с датой выдачи: это про один и тот же доступ
	since := container.NewBorder(nil, nil, low("доступ с "+p.Created.Format("02.01.2006"), widget.LowImportance), revoke)
	rows := container.NewVBox(container.New(layout.NewCustomPaddedVBoxLayout(0), title, since))
	if open {
		// две колонки во всю ширину карточки: края плашек совпадают с краями шапки
		rows.Add(container.NewGridWithColumns(2, box.Objects...))
	}
	th, v := u.app.Settings().Theme(), u.app.Settings().ThemeVariant()
	back := canvas.NewRectangle(th.Color(theme.ColorNameOverlayBackground, v))
	back.CornerRadius = 10
	return container.NewStack(back, container.New(layout.NewCustomPaddedLayout(6, 10, 10, 10), rows))
}
