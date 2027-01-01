package ui

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"github.com/Sanickson/vpn2port/internal/app"
)

func itoa(n int) string { return strconv.Itoa(n) }

// editor это открытое окно настроек.
type editor struct {
	fyne.Window
	f            *form
	note         *widget.Label
	save, remove *widget.Button // remove нет у нового VPN
	cancel       *widget.Button
	locked       bool
}

// lock включает режим «только смотреть», пока VPN включён.
func (e *editor) lock(on bool) {
	if e.locked == on {
		return
	}
	e.locked = on
	f := e.f
	widgets := []fyne.Disableable{f.name, f.server, f.user, f.password, f.psk, f.socks, f.forwards, f.rekey, f.auto, e.save}
	if e.remove != nil {
		widgets = append(widgets, e.remove)
	}
	for _, w := range widgets {
		if on {
			w.Disable()
		} else {
			w.Enable()
		}
	}
	if on {
		e.note.Show()
		e.cancel.SetText("Закрыть")
		// предупреждению нужно своё место, иначе оно ляжет на первое поле
		e.Resize(fyne.NewSize(520, max(e.Canvas().Size().Height, e.Content().MinSize().Height)))
	} else {
		e.note.Hide()
		e.cancel.SetText("Отмена")
	}
}

// form это поля настроек одного VPN.
type form struct {
	name, server, user, password, psk, socks, forwards, rekey *widget.Entry
	auto                                                      *widget.Check
}

func (u *UI) buildForm(id string) (*form, fyne.CanvasObject) {
	p := app.Profile{Rekey: 45}
	for _, x := range u.m.Profiles() {
		if x.ID == id {
			p = x
		}
	}
	if id == "" {
		p.Socks = u.m.FreeSocksPort()
	}
	f := &form{
		name: widget.NewEntry(), server: widget.NewEntry(), user: widget.NewEntry(),
		password: widget.NewPasswordEntry(), psk: widget.NewPasswordEntry(),
		socks: widget.NewEntry(), forwards: widget.NewMultiLineEntry(), rekey: widget.NewEntry(),
		auto: widget.NewCheck("подключать при запуске программы", nil),
	}
	f.name.SetText(p.Name)
	f.server.SetText(p.Server)
	f.user.SetText(p.User)
	f.socks.SetText(itoa(p.Socks))
	f.forwards.SetText(strings.Join(p.Forwards, "\n"))
	f.forwards.SetPlaceHolder("3050:db.local:3050")
	f.forwards.SetMinRowsVisible(3)
	f.rekey.SetText(itoa(p.Rekey))
	f.auto.SetChecked(p.Auto)
	if id != "" && u.m.HasSecrets(id) {
		f.password.SetPlaceHolder("сохранён; пусто — не менять")
		f.psk.SetPlaceHolder("сохранён; пусто — не менять")
	}
	forwards := widget.NewFormItem("Проброс портов", f.forwards)
	forwards.HintText = "по строке: порт здесь:хост:порт внутри VPN"
	socks := widget.NewFormItem("Порт SOCKS5", f.socks)
	socks.HintText = "0 — не открывать"
	rekey := widget.NewFormItem("Ключи менять, мин", f.rekey)
	rekey.HintText = "0 — не менять"
	return f, widget.NewForm(
		widget.NewFormItem("Название", f.name),
		widget.NewFormItem("Сервер", f.server),
		widget.NewFormItem("Пользователь", f.user),
		widget.NewFormItem("Пароль", f.password),
		widget.NewFormItem("Общий ключ", f.psk),
		socks, forwards, rekey,
		widget.NewFormItem("", f.auto),
	)
}

func (f *form) profile(id string) (app.Profile, error) {
	p := app.Profile{
		ID: id, Name: strings.TrimSpace(f.name.Text), Server: strings.TrimSpace(f.server.Text),
		User: strings.TrimSpace(f.user.Text), Auto: f.auto.Checked,
	}
	var err error
	if p.Socks, err = number(f.socks.Text, "порт SOCKS5"); err != nil {
		return p, err
	}
	if p.Rekey, err = number(f.rekey.Text, "период смены ключей"); err != nil {
		return p, err
	}
	for _, line := range strings.Split(f.forwards.Text, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			p.Forwards = append(p.Forwards, line)
		}
	}
	return p, nil
}

type numberError string

func (e numberError) Error() string { return string(e) + ": нужно число" }

func number(s, what string) (int, error) {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0, numberError(what)
	}
	return n, nil
}

func (u *UI) edit(id string) {
	if w := u.editors[id]; w != nil {
		w.Show()
		w.RequestFocus()
		return
	}
	title := "Новый VPN"
	if id != "" {
		title = "Настройки VPN"
	}
	w := u.app.NewWindow(title)
	f, body := u.buildForm(id)
	e := &editor{Window: w, f: f}
	u.editors[id] = e
	w.SetOnClosed(func() {
		delete(u.editors, id)
		u.closed()
	})

	var save *widget.Button
	var grant func(vpn string)
	save = widget.NewButton("Сохранить", func() {
		p, err := f.profile(id)
		if err != nil {
			dialog.ShowError(err, w)
			return
		}
		password, psk := f.password.Text, f.psk.Text
		save.Disable()
		start := time.Now()
		// связка ключей это внешний вызов: не держим им поток окна
		go func() {
			saved, err := u.m.Save(p, password, psk)
			if err == nil && grant != nil {
				grant(saved)
			}
			u.m.Trace("сохранение: %v", time.Since(start))
			fyne.Do(func() {
				if !e.locked {
					save.Enable()
				}
				if err != nil {
					dialog.ShowError(err, w)
					return
				}
				u.shown = ""
				u.refresh()
				u.main.Content().Refresh()
				u.m.Trace("окно обновлено: %v после нажатия", time.Since(start))
				u.hidden = false
				u.main.Show()
				w.Close()
				u.main.RequestFocus()
			})
		}()
	})
	save.Importance = widget.HighImportance
	e.save, e.cancel = save, widget.NewButton("Отмена", w.Close)
	buttons := container.NewHBox(save, e.cancel)
	// новому VPN можно сразу дать доступ программам
	if b, ok := u.m.(AccessBackend); ok && id == "" {
		if programs := b.Programs(); len(programs) > 0 {
			box, selected := u.programChips(programs)
			grant = func(vpn string) {
				chosen := selected()
				for _, p := range programs {
					if slices.Contains(chosen, p.ID) {
						if err := b.SetAllowed(p.ID, append(slices.Clone(p.VPNs), vpn)); err != nil {
							u.m.Trace("права программы: %v", err)
						}
					}
				}
			}
			// пустая строка снизу: плашки не должны касаться кнопок
			body = container.NewVBox(body, widget.NewLabel("Разрешить программам:"), box, widget.NewLabel(""))
		}
	}
	if id != "" {
		e.remove = widget.NewButton("Удалить", func() {
			confirm("Удалить VPN?", "Настройки и сохранённые пароли «"+f.name.Text+"» будут удалены.", "Удалить", w, func() {
				go func() {
					err := u.m.Delete(id)
					fyne.Do(func() {
						if err != nil {
							dialog.ShowError(err, w)
							return
						}
						u.shown = ""
						u.refresh()
						w.Close()
					})
				}()
			})
		})
		buttons.Add(e.remove)
	}
	e.note = widget.NewLabel("VPN включён: настройки можно только смотреть.")
	e.note.Importance = widget.WarningImportance
	e.note.Hide()
	w.SetContent(container.NewBorder(e.note, container.NewCenter(buttons), nil, nil, body))
	e.lock(id != "" && u.m.State(id).Active())
	w.Resize(fyne.NewSize(520, w.Content().MinSize().Height))
	w.Show()
}

type logWindow struct {
	w      fyne.Window
	text   *widget.Label
	scroll *container.Scroll
}

func (l *logWindow) update(s string) {
	if l.text.Text == s {
		return
	}
	l.text.SetText(s)
	l.scroll.ScrollToBottom()
}

func (u *UI) showLog(id string) {
	if l := u.logs[id]; l != nil {
		l.w.Show()
		l.w.RequestFocus()
		return
	}
	name := ""
	for _, p := range u.m.Profiles() {
		if p.ID == id {
			name = p.Name
		}
	}
	l := &logWindow{w: u.app.NewWindow("Журнал: " + name), text: widget.NewLabel("")}
	l.text.TextStyle = fyne.TextStyle{Monospace: true}
	l.text.Selectable = true
	l.text.Wrapping = fyne.TextWrapBreak
	l.scroll = container.NewVScroll(l.text)
	copyAll := widget.NewButton("Скопировать всё", func() { u.app.Clipboard().SetContent(l.text.Text) })
	l.w.SetContent(container.NewBorder(nil, container.NewCenter(copyAll), nil, nil, l.scroll))
	l.w.Resize(fyne.NewSize(760, 420))
	u.logs[id] = l
	l.w.SetOnClosed(func() {
		delete(u.logs, id)
		u.closed()
	})
	l.update(u.m.Log(id))
	l.w.Show()
}
