package ui

// Снимки окон для просмотра: V2P_SHOT=<папка> go test ./internal/ui

import (
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/Sanickson/vpn2port/internal/access"
	"github.com/Sanickson/vpn2port/internal/app"
	"github.com/Sanickson/vpn2port/internal/update"
)

type secrets map[string]string

func (s secrets) Get(k string) (string, error) { return s[k], nil }
func (s secrets) Set(k, v string) error        { s[k] = v; return nil }
func (s secrets) Delete(k string) error        { delete(s, k); return nil }

// forced задаёт светлый или тёмный вариант для снимка.
type forced struct {
	fyne.Theme
	v fyne.ThemeVariant
}

func (f forced) Color(n fyne.ThemeColorName, _ fyne.ThemeVariant) color.Color {
	return f.Theme.Color(n, f.v)
}

func TestShots(t *testing.T) {
	a := test.NewTempApp(t)
	m, err := app.NewManager(filepath.Join(t.TempDir(), "c.json"), secrets{})
	if err != nil {
		t.Fatal(err)
	}
	dir := os.Getenv("V2P_SHOT")
	shot := func(w fyne.Window, name string) {
		if dir == "" {
			return
		}
		f, err := os.Create(filepath.Join(dir, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		_ = png.Encode(f, w.Canvas().Capture())
	}
	u := New(a, m)
	if os.Getenv("V2P_LIGHT") != "" {
		a.Settings().SetTheme(forced{compact{theme.DefaultTheme()}, theme.VariantLight})
	} else {
		a.Settings().SetTheme(forced{compact{theme.DefaultTheme()}, theme.VariantDark})
	}
	u.Autostart = &app.Autostart{Exe: "/x", OS: "linux", Home: t.TempDir()}
	u.showAutostart(true)
	cache := filepath.Join(t.TempDir(), "u.json")
	_ = os.WriteFile(cache, []byte(`{"latest":"v0.1.5","page":"`+update.PagePrefix+`releases/tag/v0.1.5"}`), 0o600)
	u.Updates = update.New(cache, "0.1.4")
	u.showUpdate()
	shot(u.main, "empty")
	id, err := m.Save(app.Profile{Name: "Склад", Server: "vpn.example.com", User: "user", Socks: 10901,
		Forwards: []string{"13050:db.local:3050"}, Rekey: 45}, "p", "k")
	if err != nil {
		t.Fatal(err)
	}
	// порт 9 (discard) закрыт: состояние «ошибка» или «подключение» без настоящего сервера
	if _, err := m.Save(app.Profile{Name: "Офис", Server: "203.0.113.7", User: "user", Socks: 10902, Rekey: 45}, "p", "k"); err != nil {
		t.Fatal(err)
	}
	u.shown = ""
	u.refresh()
	shot(u.main, "list")
	u.edit(id)
	shot(u.editors[id], "form")
	u.editors[id].lock(true)
	shot(u.editors[id], "locked")
	u.editors[id].lock(false)
	u.edit("")
	shot(u.editors[""], "new")
	m.Connect(id) // имя vpn.example.com не разрешится в адрес: видны повтор и журнал
	for i := 0; i < 200 && m.State(id).Status == app.Connecting; i++ {
		time.Sleep(50 * time.Millisecond)
	}
	u.refresh()
	shot(u.main, "waiting")
	u.showAbout()
	shot(u.about, "about")
	u.showLog(id)
	u.logs[id].update(u.m.Log(id))
	shot(u.logs[id].w, "log")
	f, _ := u.buildForm(id)
	p, err := f.profile(id)
	if err != nil || p.Name != "Склад" || len(p.Forwards) != 1 {
		t.Fatal(err, p)
	}
	m.Close()
}

// withAccess добавляет к менеджеру доступ программ для снимков его окон.
type withAccess struct{ *app.Manager }

func (w withAccess) Programs() []access.Program {
	var ids []string
	for _, p := range w.Profiles()[:1] {
		ids = append(ids, p.ID)
	}
	return []access.Program{{ID: "1", Name: "AvianFire", VPNs: ids, Created: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)}}
}
func (w withAccess) Requests() []access.Request {
	return []access.Request{{ID: "r", Name: "AvianFire", Code: "4821"}}
}
func (w withAccess) Decide(string, bool, []string) error { return nil }
func (w withAccess) DecideImport(string, []string) error { return nil }
func (w withAccess) Imports() []access.Import {
	return []access.Import{{ID: "i", Program: "AvianFire", Items: []access.ImportItem{
		{Ref: "1", Name: "Склад", Server: "vpn.example.com", User: "l2tp-user", Exists: true},
		{Ref: "2", Name: "Филиал на севере, резервный", Server: "vpn2.office.example.com", User: "manager"},
		{Ref: "3", Name: "Офис", Server: "203.0.113.7", User: "user"},
	}}}
}
func (w withAccess) SetAllowed(string, []string) error { return nil }
func (w withAccess) Revoke(string) error               { return nil }

func TestAccessShots(t *testing.T) {
	a := test.NewTempApp(t)
	m, err := app.NewManager(filepath.Join(t.TempDir(), "c.json"), secrets{})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Склад", "Офис", "Филиал на севере, резервный", "Тест 1", "Тест 2", "Тест 3", "Тест 4", "Тест 5", "Тест 6", "Тест 7", "Тест 8", "Тест 9", "Тест 10", "Тест 11", "Тест 12"} {
		if _, err := m.Save(app.Profile{Name: name, Server: "vpn.example.com", User: "user"}, "p", "k"); err != nil {
			t.Fatal(err)
		}
	}
	u := New(a, withAccess{m})
	variant := theme.VariantDark
	if os.Getenv("V2P_LIGHT") != "" {
		variant = theme.VariantLight
	}
	a.Settings().SetTheme(forced{compact{theme.DefaultTheme()}, variant})
	u.shown = ""
	u.refresh()
	u.showPrograms()
	if u.asks["r"] == nil || u.access == nil || !u.allowed.Visible() {
		t.Fatal("окна доступа не открылись")
	}
	// выбор двух плашек для снимка
	var chips []*widget.Button
	var walk func(o fyne.CanvasObject)
	walk = func(o fyne.CanvasObject) {
		switch x := o.(type) {
		case *widget.Button:
			chips = append(chips, x)
		case *fyne.Container:
			for _, c := range x.Objects {
				walk(c)
			}
		case *container.Scroll:
			walk(x.Content)
		}
	}
	walk(u.asks["r"].Content())
	if len(chips) < 15 {
		t.Fatal("плашки не найдены", len(chips))
	}
	test.Tap(chips[0])
	test.Tap(chips[2])
	dir := os.Getenv("V2P_SHOT")
	// несколько программ свёрнуты, щелчок по названию раскрывает одну
	one := u.access
	many := New(a, manyPrograms{withAccess{m}})
	many.showPrograms()
	var areas []*tapArea
	find := func() {
		areas = nil
		var walk func(o fyne.CanvasObject)
		walk = func(o fyne.CanvasObject) {
			switch x := o.(type) {
			case *tapArea:
				areas = append(areas, x)
			case *fyne.Container:
				for _, c := range x.Objects {
					walk(c)
				}
			case *container.Scroll:
				walk(x.Content)
			}
		}
		walk(many.access.Content())
	}
	find()
	if len(areas) != 3 || many.opened != "" {
		t.Fatal("программы", len(areas))
	}
	shot := func(name string, w fyne.Window) {
		if dir == "" {
			return
		}
		f, err := os.Create(filepath.Join(dir, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		_ = png.Encode(f, w.Canvas().Capture())
		f.Close()
	}
	shot("collapsed", many.access)
	test.Tap(areas[1])
	if many.opened != "2" {
		t.Fatal("не раскрылась", many.opened)
	}
	shot("opened", many.access)
	find()
	test.Tap(areas[1])
	if many.opened != "-" {
		t.Fatal("не свернулась", many.opened)
	}
	u.access = one
	if dir == "" {
		return
	}
	for name, w := range map[string]fyne.Window{"ask": u.asks["r"], "import": u.asks["i"], "programs": u.access, "toolbar": u.main} {
		f, err := os.Create(filepath.Join(dir, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		_ = png.Encode(f, w.Canvas().Capture())
		f.Close()
	}
}

type manyPrograms struct{ withAccess }

func (w manyPrograms) Programs() []access.Program {
	list := w.withAccess.Programs()
	var ids []string
	for _, p := range w.Profiles()[:4] {
		ids = append(ids, p.ID)
	}
	since := list[0].Created
	return append(list, access.Program{ID: "2", Name: "Сборщик отчётов", VPNs: ids, Created: since},
		access.Program{ID: "3", Name: "Бэкап", Created: since})
}
func (w manyPrograms) Requests() []access.Request { return nil }
func (w manyPrograms) Imports() []access.Import   { return nil }

// held показывает карточки во всех состояниях «кто держит».
type held struct {
	withAccess
	states map[string]app.State
}

func (h held) State(id string) app.State  { return h.states[id] }
func (h held) Requests() []access.Request { return nil }
func (h held) Imports() []access.Import   { return nil }

func TestHolderShots(t *testing.T) {
	a := test.NewTempApp(t)
	m, err := app.NewManager(filepath.Join(t.TempDir(), "c.json"), secrets{})
	if err != nil {
		t.Fatal(err)
	}
	states := map[string]app.State{}
	for i, x := range []struct {
		name  string
		state app.State
	}{
		{"Только вручную", app.State{Status: app.Connected, Address: "192.168.201.74", User: true}},
		{"Вручную и две программы", app.State{Status: app.Connected, Address: "10.0.0.5", User: true, Programs: []string{"AvianFire", "SSH Manager"}}},
		{"Только программа, название очень длинное, чтобы проверить обрезку строки", app.State{Status: app.Connected, Address: "10.0.1.7", Programs: []string{"AvianFire"}}},
		{"Никому не нужен", app.State{Status: app.Connected, Address: "10.0.2.9", LeavingAt: time.Now().Add(45 * time.Second)}},
		{"Подключается", app.State{Status: app.Connecting, User: true}},
		{"Ошибка", app.State{Status: app.Failed, Error: "неверный пароль или общий ключ"}},
	} {
		id, err := m.Save(app.Profile{Name: x.name, Server: "vpn.example.com", User: "u", Socks: 10901 + i}, "p", "k")
		if err != nil {
			t.Fatal(err)
		}
		states[id] = x.state
	}
	u := New(a, held{withAccess{m}, states})
	variant := theme.VariantDark
	if os.Getenv("V2P_LIGHT") != "" {
		variant = theme.VariantLight
	}
	a.Settings().SetTheme(forced{compact{theme.DefaultTheme()}, variant})
	u.shown = ""
	u.refresh()
	u.main.Resize(fyne.NewSize(560, 620))
	u.edit("")
	// меню адресов: пробросы, SOCKS5 и полученный адрес
	p := app.Profile{Socks: 10901, Forwards: []string{"22001:10.0.0.21:22", "13050:db.local:3050"}}
	held := app.State{Status: app.Connected, Programs: []string{"AvianFire", "Сборщик отчётов"}}
	if items := u.holderMenu("id", held).Items; len(items) != 5 || items[4].Label != "Оставить включённым и для меня" {
		t.Fatal(items)
	}
	menu := u.addressMenu(p, app.State{Address: "192.168.201.74"})
	if len(menu.Items) != 5 {
		t.Fatal(len(menu.Items))
	}
	menu.Items[2].Action()
	if got := a.Clipboard().Content(); got != "127.0.0.1:22001" {
		t.Fatal(got)
	}
	dir := os.Getenv("V2P_SHOT")
	if dir == "" {
		return
	}
	shot := func(name string, w fyne.Window) {
		f, err := os.Create(filepath.Join(dir, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		_ = png.Encode(f, w.Canvas().Capture())
		f.Close()
	}
	shot("newform", u.editors[""])
	shot("cards", u.main)
	confirm("Отключить VPN?", "Им пользуются: AvianFire", "Отключить", u.main, func() {})
	shot("confirm", u.main)
	u.main.Canvas().Overlays().Top().Hide()
	widget.ShowPopUpMenuAtPosition(menu, u.main.Canvas(), fyne.NewPos(240, 55))
	shot("menu", u.main)
	u.main.Canvas().Overlays().Top().Hide()
	widget.ShowPopUpMenuAtPosition(u.holderMenu("id", held), u.main.Canvas(), fyne.NewPos(10, 120))
	for name, w := range map[string]fyne.Window{"holders": u.main} {
		f, err := os.Create(filepath.Join(dir, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		_ = png.Encode(f, w.Canvas().Capture())
		f.Close()
	}
}

// Значок слева кликабелен, только когда включённый VPN держит программа.
func TestHolderIcon(t *testing.T) {
	m, err := app.NewManager(filepath.Join(t.TempDir(), "c.json"), secrets{})
	if err != nil {
		t.Fatal(err)
	}
	u := New(test.NewTempApp(t), m)
	for _, c := range []struct {
		state     app.State
		clickable bool
	}{
		{app.State{}, false},
		{app.State{Status: app.Connected, User: true}, false},
		{app.State{Status: app.Connected, Programs: []string{"X"}}, true},
		{app.State{Status: app.Connected, User: true, Programs: []string{"X"}}, true},
		{app.State{Status: app.Failed, Programs: []string{"X"}}, false},
	} {
		cell := u.holder("id", c.state).(*fyne.Container)
		if _, ok := cell.Objects[0].(*markButton); ok != c.clickable {
			t.Error(c.state, ok)
		}
	}
}
